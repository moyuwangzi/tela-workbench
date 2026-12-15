package web

import (
	"errors"
	"fmt"
	"io"
	"mime"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/moyuwangzi/tela-workbench/internal/apperr"
	"github.com/moyuwangzi/tela-workbench/internal/refs"
	"github.com/moyuwangzi/tela-workbench/internal/store"
	"github.com/moyuwangzi/tela-workbench/internal/zipstream"
)

// Large files come in pieces: a proxy in front (e.g. a JupyterHub site's gateway) may refuse any single
// request above a few MB with 413, before it reaches this server. The browser PUTs each piece to
// /api/chunks/<id>?offset=<n> in order, then calls the real endpoint with chunks=<id> instead of a file.
var chunkID = regexp.MustCompile(`^[0-9a-f]{16,32}$`)

const (
	chunkMaxTotal = 40 << 30
	chunkMaxPiece = 16 << 20
)

func (s *Server) chunkPath(cid string) (string, error) {
	if !chunkID.MatchString(cid) {
		return "", apperr.User("上传编号无效")
	}
	return filepath.Join(s.Cfg.Tmp, "chunk-"+cid+".part"), nil
}

func (s *Server) uploadChunk(r *http.Request) (any, error) {
	path, err := s.chunkPath(r.PathValue("cid"))
	if err != nil {
		return nil, err
	}
	offset, err := strconv.ParseInt(r.URL.Query().Get("offset"), 10, 64)
	if err != nil {
		return nil, invalid("offset 必须是整数")
	}
	if offset == 0 { // a new upload: drop pieces of uploads abandoned more than a day ago
		old, _ := filepath.Glob(filepath.Join(s.Cfg.Tmp, "chunk-*.part"))
		for _, p := range old {
			if st, err := os.Stat(p); err == nil && time.Since(st.ModTime()) > 24*time.Hour {
				os.Remove(p)
			}
		}
	}
	var have int64
	if st, err := os.Stat(path); err == nil {
		have = st.Size()
	}
	if offset > have || offset < 0 {
		return nil, apperr.Conflict("上传顺序乱了（服务器已有 %d 字节）", have)
	}
	body, err := io.ReadAll(io.LimitReader(r.Body, chunkMaxPiece+1))
	if err != nil {
		return nil, err
	}
	if len(body) > chunkMaxPiece || offset+int64(len(body)) > chunkMaxTotal {
		return nil, apperr.User("文件太大")
	}
	f, err := os.OpenFile(path, os.O_RDWR|os.O_CREATE, 0o644)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	if err := f.Truncate(offset); err != nil { // a piece sent again (its answer got lost) replaces what came before
		return nil, err
	}
	if _, err := f.WriteAt(body, offset); err != nil {
		return nil, err
	}
	return map[string]int64{"size": offset + int64(len(body))}, f.Close()
}

// multipartUpload reads a form with a file (streamed to handle as it arrives) or chunks=<id> and its
// other fields. handle gets the file's reader and the name it came with.
func (s *Server) multipartUpload(r *http.Request, handle func(io.Reader, string) (any, error)) (any, error) {
	fields := map[string]string{}
	var result any
	got := false
	mr, err := r.MultipartReader()
	if err != nil { // an urlencoded form: fields only, never a file
		r.Body = http.MaxBytesReader(nil, r.Body, 1<<20)
		if err := r.ParseForm(); err != nil {
			return nil, invalid("请求内容格式不对")
		}
		for k := range r.PostForm {
			fields[k] = r.PostForm.Get(k)
		}
	}
	for mr != nil {
		part, err := mr.NextPart()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return nil, err
		}
		if part.FormName() == "file" && !got && isFilePart(part.Header.Get("Content-Disposition")) {
			name := part.FileName()
			if name == "" {
				name = fields["filename"]
			}
			result, err = handle(part, name)
			part.Close()
			if err != nil {
				return nil, err
			}
			got = true
			continue
		}
		b, _ := io.ReadAll(io.LimitReader(part, 64<<10))
		fields[part.FormName()] = string(b)
		part.Close()
	}
	if cid := fields["chunks"]; cid != "" {
		path, err := s.chunkPath(cid)
		if err != nil {
			return nil, err
		}
		f, err := os.Open(path)
		if err != nil {
			return nil, apperr.User("上传没有完成，请重新选择文件")
		}
		defer os.Remove(path)
		defer f.Close()
		return handle(f, fields["filename"])
	}
	if !got {
		return nil, apperr.User("没有收到文件")
	}
	return result, nil
}

func isFilePart(disposition string) bool {
	_, params, err := mime.ParseMediaType(disposition)
	if err != nil {
		return false
	}
	_, ok := params["filename"]
	return ok
}

func (s *Server) upload(r *http.Request) (any, error) {
	return s.multipartUpload(r, func(rd io.Reader, name string) (any, error) {
		return s.Uploads.Store(rd, name)
	})
}

func (s *Server) uploadsList(*http.Request) (any, error) { return s.Uploads.Listing() }

func (s *Server) uploadsDelete(r *http.Request) (any, error) {
	return s.Uploads.Delete(r.PathValue("name"))
}

func (s *Server) uploadsDeleteMany(r *http.Request) (any, error) {
	var req struct {
		Names      []string `json:"names"`
		OnlyUnused bool     `json:"only_unused"`
	}
	if err := decode(r, &req); err != nil {
		return nil, err
	}
	if req.Names == nil {
		return nil, invalid("names 必填")
	}
	if len(req.Names) > 5000 {
		return nil, invalid("一次最多 5000 个")
	}
	return s.Uploads.DeleteMany(req.Names, req.OnlyUnused)
}

func splitList(s string) []string {
	var out []string
	for _, x := range strings.Split(s, ",") {
		if x != "" {
			out = append(out, x)
		}
	}
	return out
}

func (s *Server) uploadsZip(w http.ResponseWriter, r *http.Request) {
	if !r.URL.Query().Has("names") {
		s.fail(w, r, invalid("names 必填"))
		return
	}
	entries, err := s.Uploads.ZipEntries(splitList(r.URL.Query().Get("names")))
	if err != nil {
		s.fail(w, r, err)
		return
	}
	s.streamZip(w, r, entries, fmt.Sprintf("素材_%d个.zip", len(entries)))
}

// streamZip sends a zip as it is built. Once bytes are out an error can only cut the download short.
func (s *Server) streamZip(w http.ResponseWriter, r *http.Request, entries []zipstream.Entry, filename string) {
	w.Header().Set("Content-Type", "application/zip")
	w.Header().Set("Content-Disposition", zipstream.Disposition(filename))
	if err := zipstream.Stream(w, entries); err != nil {
		s.Log.Printf("zip %s: %v", filename, err)
	}
}

func (s *Server) mediaInfo(r *http.Request) (any, error) {
	ref := r.URL.Query().Get("ref")
	if !r.URL.Query().Has("ref") {
		return nil, invalid("ref 必填")
	}
	path, err := s.Planner.Refs.Resolve(ref)
	if err != nil {
		return nil, err
	}
	var info map[string]any
	if filepath.Dir(path) == filepath.Clean(s.Cfg.Uploads) {
		info, err = s.DB.GetUpload(filepath.Base(path))
		if err != nil && !errors.Is(err, store.ErrNotFound) {
			return nil, err
		}
	}
	if info == nil {
		probed, err := s.Media.Probe(path)
		if err != nil {
			return nil, err
		}
		info = probed.Map()
	}
	out := map[string]any{"ref": ref, "url": refs.URL(ref)}
	for k, v := range info {
		out[k] = v
	}
	return out, nil
}
