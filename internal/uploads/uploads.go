// Package uploads keeps the materials people upload, and tracks where each is used (素材页).
//
// Uploads are content-addressed (var/uploads/<sha256[:16]><ext>, their info in the database), so a file is
// shared by every draft, take and film that picked it. A file a queued or running job reads is never
// removed, since the render would fail halfway. Anything else can go: finished takes keep their outputs,
// only 复用参数 / 对比原版 lose that material, and film cards show it missing.
package uploads

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"

	"github.com/moyuwangzi/tela-workbench/internal/apperr"
	"github.com/moyuwangzi/tela-workbench/internal/library"
	"github.com/moyuwangzi/tela-workbench/internal/media"
	"github.com/moyuwangzi/tela-workbench/internal/model"
	"github.com/moyuwangzi/tela-workbench/internal/store"
	"github.com/moyuwangzi/tela-workbench/internal/textutil"
	"github.com/moyuwangzi/tela-workbench/internal/zipstream"
)

// LimitsMB is the largest upload of each kind.
var LimitsMB = map[string]int64{"image": 30, "video": 500, "audio": 100}

var (
	nameRE  = regexp.MustCompile(`^[0-9a-f]{16}\.[a-z0-9]{2,5}$`)
	foundRE = regexp.MustCompile(`u:([0-9a-f]{16}\.[a-z0-9]{2,5})`)
)

// Service stores and lists uploads.
type Service struct {
	Dir   string
	DB    *store.DB
	Media *media.Tools
}

// Stored is what an upload's endpoints answer: its ref, URL and info.
type Stored map[string]any

func (s Service) result(name string, info map[string]any) Stored {
	out := Stored{"ref": "u:" + name, "url": "files/uploads/" + name}
	for k, v := range info {
		out[k] = v
	}
	return out
}

func extOf(original string) string {
	ext := strings.ToLower(filepath.Ext(original))
	if ext == ".jpeg" {
		ext = ".jpg"
	}
	return ext
}

// Store saves an upload read from r (at most the kind's limit) under its content hash.
func (s Service) Store(r io.Reader, original string) (Stored, error) {
	ext := extOf(original)
	kind := media.KindOf("x" + ext)
	if kind == "" {
		return nil, apperr.User("支持图片（png/jpg/webp）、视频（mp4/mov/webm）和音频（wav/mp3/flac/m4a）")
	}
	tmp, err := os.CreateTemp(s.Dir, ".up-*"+ext)
	if err != nil {
		return nil, err
	}
	defer os.Remove(tmp.Name())
	h := sha256.New()
	limit := LimitsMB[kind] << 20
	n, err := io.Copy(io.MultiWriter(tmp, h), io.LimitReader(r, limit+1))
	if cerr := tmp.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		return nil, err
	}
	if n > limit {
		return nil, apperr.User("文件超过 %d MB", LimitsMB[kind])
	}
	name := hex.EncodeToString(h.Sum(nil))[:16] + ext
	dest := filepath.Join(s.Dir, name)
	if _, err := os.Stat(dest); err != nil { // content-addressed: the same file is stored once
		if err := os.Rename(tmp.Name(), dest); err != nil {
			return nil, err
		}
	}
	info, err := s.Info(name)
	if err == nil {
		return s.result(name, info), nil
	}
	if !errors.Is(err, store.ErrNotFound) {
		return nil, err
	}
	probed, err := s.Media.Probe(dest)
	if err != nil {
		os.Remove(dest)
		return nil, apperr.User("读不了这个文件：%s", apperr.Message(err))
	}
	info = probed.Map()
	info["original"] = textutil.Trunc(original, 120)
	info["tela"] = nil
	if meta := s.Media.TelaMeta(dest); meta != nil { // rendered by tela: its settings ride along
		info["tela"] = media.TelaParamsOf(meta)
	}
	if kind == "video" {
		cuts, err := s.Media.SceneCuts(dest, 60, 0.4)
		if err != nil || cuts == nil { // a hint only, never block the upload
			cuts = []float64{}
		}
		info["cuts"] = cuts
	}
	info = roundTrip(info)
	if err := s.DB.PutUpload(name, info); err != nil {
		return nil, err
	}
	return s.result(name, info), nil
}

// roundTrip gives info the shape it has when read back from the database.
func roundTrip(m map[string]any) map[string]any {
	b, _ := json.Marshal(m)
	var out map[string]any
	json.Unmarshal(b, &out)
	return out
}

// Info is what the database knows of an upload. Photos uploaded before the workbench read how they are turned
// have width and height swapped there: put right here.
func (s Service) Info(name string) (map[string]any, error) {
	info, err := s.DB.GetUpload(name)
	if err != nil || filepath.Ext(name) != ".jpg" {
		return info, err
	}
	w, h, err := media.ImageSize(filepath.Join(s.Dir, name))
	if err == nil && w != h && info["width"] == float64(h) && info["height"] == float64(w) {
		info["width"], info["height"] = float64(w), float64(h)
		s.DB.PutUpload(name, info)
	}
	return info, nil
}

// StoreFile keeps a file the app made (e.g. an exported frame) as an upload, content-addressed like Store.
func (s Service) StoreFile(src, original string) (Stored, error) {
	f, err := os.Open(src)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return nil, err
	}
	name := hex.EncodeToString(h.Sum(nil))[:16] + strings.ToLower(filepath.Ext(src))
	dest := filepath.Join(s.Dir, name)
	if _, err := os.Stat(dest); err != nil {
		if err := copyFile(src, dest); err != nil {
			return nil, err
		}
	}
	info, err := s.DB.GetUpload(name)
	if errors.Is(err, store.ErrNotFound) {
		probed, err := s.Media.Probe(dest)
		if err != nil {
			return nil, err
		}
		info = probed.Map()
		info["original"] = textutil.Trunc(original, 120)
		info = roundTrip(info)
		if err := s.DB.PutUpload(name, info); err != nil {
			return nil, err
		}
	} else if err != nil {
		return nil, err
	}
	out := s.result(name, info)
	out["name"] = name
	return out, nil
}

func copyFile(src, dest string) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	tmp, err := os.CreateTemp(filepath.Dir(dest), ".up-*")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	if _, err := io.Copy(tmp, in); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	return os.Rename(tmp.Name(), dest)
}

// Use is where an upload is used.
type Use struct {
	Jobs     int      `json:"jobs"`
	Active   int      `json:"active"`
	Projects []string `json:"projects"`
}

// Usage maps upload names to the jobs, films and library entries that use them.
func (s Service) Usage() (map[string]*Use, error) {
	use := map[string]*Use{}
	slot := func(name string) *Use {
		if use[name] == nil {
			use[name] = &Use{Projects: []string{}}
		}
		return use[name]
	}
	found := func(v any) map[string]bool {
		b, _ := json.Marshal(v)
		out := map[string]bool{}
		for _, m := range foundRE.FindAllStringSubmatch(string(b), -1) {
			out[m[1]] = true
		}
		return out
	}
	jobs, err := s.DB.AllJobs()
	if err != nil {
		return nil, err
	}
	for _, j := range jobs {
		names := found(j.Params)
		for n := range found(j.TelaRequest) {
			names[n] = true
		}
		for n := range names {
			u := slot(n)
			u.Jobs++
			if j.Active() {
				u.Active++
			}
		}
	}
	projects, err := s.DB.ListProjects()
	if err != nil {
		return nil, err
	}
	for _, p := range projects {
		title := p.Title
		if title == "" {
			title = p.ID
		}
		names := found(p.Cards)
		for n := range found(p.Board) {
			names[n] = true
		}
		for _, sh := range p.Shots { // keyframes and sketches
			for n := range found(sh.Keys) {
				names[n] = true
			}
			for n := range found(sh.Board) {
				names[n] = true
			}
		}
		for n := range names {
			slot(n).Projects = append(slot(n).Projects, title)
		}
	}
	lib, err := s.DB.GetLibrary()
	if err != nil {
		return nil, err
	}
	for _, k := range model.LibraryKinds {
		for _, e := range lib[k] {
			for n := range found(e.Items) {
				slot(n).Projects = append(slot(n).Projects, library.KindName[k]+"「"+e.Name+"」")
			}
		}
	}
	return use, nil
}

// files lists the uploads on disk.
func (s Service) files() ([]os.DirEntry, error) {
	entries, err := os.ReadDir(s.Dir)
	if err != nil {
		return nil, err
	}
	var out []os.DirEntry
	for _, e := range entries {
		if e.Type().IsRegular() && nameRE.MatchString(e.Name()) && media.KindOf(e.Name()) != "" {
			out = append(out, e)
		}
	}
	return out, nil
}

// Listing is every upload, newest first, with its use and total size.
func (s Service) Listing() (map[string]any, error) {
	use, err := s.Usage()
	if err != nil {
		return nil, err
	}
	files, err := s.files()
	if err != nil {
		return nil, err
	}
	all, err := s.DB.AllUploads()
	if err != nil {
		return nil, err
	}
	items := []map[string]any{}
	var total int64
	for _, f := range files {
		name := f.Name()
		st, err := f.Info()
		if err != nil {
			continue
		}
		info := all[name]
		if info == nil {
			info = map[string]any{}
		}
		if _, ok := info["tela"]; !ok { // uploaded before the workbench read tela's settings: look once
			info["tela"] = nil
			if meta := s.Media.TelaMeta(filepath.Join(s.Dir, name)); meta != nil {
				info["tela"] = media.TelaParamsOf(meta)
			}
			info = roundTrip(info)
			s.DB.PutUpload(name, info)
		}
		u := use[name]
		if u == nil {
			u = &Use{Projects: []string{}}
		}
		original, _ := info["original"].(string)
		total += st.Size()
		items = append(items, map[string]any{"name": name, "ref": "u:" + name, "url": "files/uploads/" + name,
			"kind": media.KindOf(name), "bytes": st.Size(), "uploaded": float64(st.ModTime().UnixNano()) / 1e9,
			"width": info["width"], "height": info["height"], "duration": info["duration"],
			"original": original, "tela": info["tela"], "jobs": u.Jobs, "active": u.Active, "projects": u.Projects})
	}
	sort.SliceStable(items, func(i, j int) bool { return items[i]["uploaded"].(float64) > items[j]["uploaded"].(float64) })
	return map[string]any{"items": items, "bytes": total}, nil
}

func (s Service) remove(name string) (int64, error) {
	p := filepath.Join(s.Dir, name)
	st, err := os.Stat(p)
	if err != nil {
		return 0, err
	}
	os.Remove(p)
	return st.Size(), s.DB.DeleteUpload(name)
}

// Removed is what a delete answers.
type Removed struct {
	Deleted []string `json:"deleted"`
	Bytes   int64    `json:"bytes"`
	Kept    []string `json:"kept"`
}

func (s Service) isFile(name string) bool {
	st, err := os.Stat(filepath.Join(s.Dir, name))
	return err == nil && st.Mode().IsRegular()
}

// Delete removes one upload, unless a queued or running job reads it.
func (s Service) Delete(name string) (Removed, error) {
	if !nameRE.MatchString(name) {
		return Removed{}, apperr.User("文件名无效")
	}
	if !s.isFile(name) {
		return Removed{}, apperr.User("这个素材已经不在了")
	}
	use, err := s.Usage()
	if err != nil {
		return Removed{}, err
	}
	if u := use[name]; u != nil && u.Active > 0 {
		return Removed{}, apperr.User("有排队中或正在渲染的任务在用这个素材，等它完成后再删")
	}
	n, err := s.remove(name)
	return Removed{Deleted: []string{name}, Bytes: n, Kept: []string{}}, err
}

// DeleteMany removes the chosen uploads. Kept: files a queued/running job reads, and (onlyUnused) files in use.
func (s Service) DeleteMany(names []string, onlyUnused bool) (Removed, error) {
	use, err := s.Usage()
	if err != nil {
		return Removed{}, err
	}
	out := Removed{Deleted: []string{}, Kept: []string{}}
	seen := map[string]bool{}
	for _, name := range names {
		if seen[name] {
			continue
		}
		seen[name] = true
		if !nameRE.MatchString(name) || !s.isFile(name) {
			continue
		}
		if u := use[name]; u != nil && (u.Active > 0 || onlyUnused && (u.Jobs > 0 || len(u.Projects) > 0)) {
			out.Kept = append(out.Kept, name)
			continue
		}
		n, err := s.remove(name)
		if err != nil {
			return out, err
		}
		out.Bytes += n
		out.Deleted = append(out.Deleted, name)
	}
	return out, nil
}

// ZipEntries names the chosen uploads for a zip: the name each was uploaded with, when known.
func (s Service) ZipEntries(names []string) ([]zipstream.Entry, error) {
	var paths, zipNames []string
	seen := map[string]bool{}
	for _, name := range names {
		if seen[name] || !nameRE.MatchString(name) || !s.isFile(name) {
			continue
		}
		seen[name] = true
		ext := filepath.Ext(name)
		stem := strings.TrimSuffix(name, ext)
		original := ""
		if info, err := s.DB.GetUpload(name); err == nil {
			original, _ = info["original"].(string)
		}
		ostem := ""
		if original != "" {
			ostem = strings.TrimSuffix(filepath.Base(original), filepath.Ext(original))
		}
		paths = append(paths, filepath.Join(s.Dir, name))
		zipNames = append(zipNames, zipstream.SafeName(ostem, stem)+ext)
	}
	if len(paths) == 0 {
		return nil, apperr.User("选中的素材都不在了")
	}
	out := []zipstream.Entry{}
	for i, n := range zipstream.Unique(zipNames) {
		out = append(out, zipstream.Entry{Path: paths[i], Name: n})
	}
	return out, nil
}
