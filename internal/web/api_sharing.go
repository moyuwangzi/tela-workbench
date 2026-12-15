package web

import (
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strconv"

	"github.com/moyuwangzi/tela-workbench/internal/apperr"
	"github.com/moyuwangzi/tela-workbench/internal/sharing"
	"github.com/moyuwangzi/tela-workbench/internal/textutil"
)

// projectExport is 导出短片: the film, its actors / scenes / props, their files and its takes as one zip, streamed.
func (s *Server) projectExport(w http.ResponseWriter, r *http.Request) {
	everything := true
	if q := r.URL.Query(); q.Has("all") {
		n, err := strconv.Atoi(q.Get("all"))
		if err != nil {
			s.fail(w, r, invalid("all 要是整数"))
			return
		}
		everything = n != 0
	}
	entries, filename, err := s.Sharing.Export(r.PathValue("pid"), everything)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	s.streamZip(w, r, entries, filename)
}

// projectImport is 导入短片: a zip made by 导出 becomes a new film (nothing here is overwritten). Big ones
// arrive in pieces.
func (s *Server) projectImport(r *http.Request) (any, error) {
	return s.multipartUpload(r, func(rd io.Reader, _ string) (any, error) {
		if f, ok := rd.(*os.File); ok { // assembled pieces: already a file
			return s.Sharing.Import(f.Name())
		}
		tmp := filepath.Join(s.Cfg.Tmp, "film-"+textutil.HexID(8)+".zip")
		out, err := os.Create(tmp)
		if err != nil {
			return nil, err
		}
		defer os.Remove(tmp)
		n, err := io.Copy(out, io.LimitReader(rd, sharing.MaxTotal+1))
		out.Close()
		if err != nil {
			return nil, err
		}
		if n > sharing.MaxTotal {
			return nil, apperr.User("文件太大")
		}
		return s.Sharing.Import(tmp)
	})
}
