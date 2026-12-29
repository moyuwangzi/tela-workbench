package web

import (
	"io"
	"net/http"
	"os"
	"regexp"
	"strconv"
	"strings"

	"github.com/moyuwangzi/tela-workbench/internal/apperr"
	"github.com/moyuwangzi/tela-workbench/internal/library"
	"github.com/moyuwangzi/tela-workbench/internal/llm"
	"github.com/moyuwangzi/tela-workbench/internal/settings"
)

// ------------------------------------------------------------------ films

func (s *Server) projects(*http.Request) (any, error) { return s.Director.Listing() }

func (s *Server) projectNew(r *http.Request) (any, error) {
	var req struct {
		Title string `json:"title"`
	}
	if err := decode(r, &req); err != nil {
		return nil, err
	}
	return s.Director.New(req.Title)
}

func (s *Server) projectGet(r *http.Request) (any, error) { return s.Director.Load(r.PathValue("pid")) }

func (s *Server) projectPut(r *http.Request) (any, error) {
	var doc map[string]any
	if err := decode(r, &doc); err != nil {
		return nil, err
	}
	return s.Director.Save(r.PathValue("pid"), doc)
}

func (s *Server) projectDelete(r *http.Request) (any, error) {
	pid := r.PathValue("pid")
	if err := s.Director.Delete(pid); err != nil {
		return nil, err
	}
	return map[string]string{"deleted": pid}, nil
}

// ------------------------------------------------------------------ 资料库

func (s *Server) libraryAll(*http.Request) (any, error) { return s.Library.Listing() }

func (s *Server) libraryCreate(r *http.Request) (any, error) {
	var req library.EntryIn
	if err := decode(r, &req); err != nil {
		return nil, err
	}
	return s.Library.Create(r.PathValue("kind"), req)
}

func (s *Server) librarySave(r *http.Request) (any, error) {
	var req library.EntryIn
	if err := decode(r, &req); err != nil {
		return nil, err
	}
	return s.Library.Save(r.PathValue("kind"), r.PathValue("eid"), req)
}

func (s *Server) libraryOrder(r *http.Request) (any, error) {
	var req struct {
		IDs []string `json:"ids"`
	}
	if err := decode(r, &req); err != nil {
		return nil, err
	}
	if req.IDs == nil {
		return nil, invalid("ids 必填")
	}
	return map[string]bool{"ok": true}, s.Library.Reorder(r.PathValue("kind"), req.IDs)
}

func (s *Server) libraryDelete(r *http.Request) (any, error) {
	return map[string]bool{"ok": true}, s.Library.Delete(r.PathValue("kind"), r.PathValue("eid"))
}

// libraryExport: GET /api/library/{kind}/export?ids=a,b, a zip of those cards (all of the kind without ids).
func (s *Server) libraryExport(w http.ResponseWriter, r *http.Request) {
	entries, name, err := s.Library.Export(r.PathValue("kind"), splitList(r.URL.Query().Get("ids")))
	if err != nil {
		s.fail(w, r, err)
		return
	}
	s.streamZip(w, r, entries, name)
}

// libraryImport: POST /api/library/import with an exported zip (a file, or chunks=<id> for a large one).
func (s *Server) libraryImport(r *http.Request) (any, error) {
	return s.multipartUpload(r, func(rd io.Reader, _ string) (any, error) {
		tmp, err := os.CreateTemp(s.Cfg.Tmp, "library-import-*.zip")
		if err != nil {
			return nil, err
		}
		defer os.Remove(tmp.Name())
		n, err := io.Copy(tmp, io.LimitReader(rd, library.MaxImportZipBytes+1))
		if cerr := tmp.Close(); err == nil {
			err = cerr
		}
		if err != nil {
			return nil, err
		}
		if n > library.MaxImportZipBytes {
			return nil, apperr.User("文件太大")
		}
		return s.Library.Import(tmp.Name(), func(f io.Reader, name string) (string, error) {
			st, err := s.Uploads.Store(f, name)
			if err != nil {
				return "", err
			}
			ref, _ := st["ref"].(string)
			return ref, nil
		})
	})
}

// ------------------------------------------------------------------ settings

func (s *Server) getSettings(*http.Request) (any, error) { return s.Settings.Public() }

// access is where the page can be opened, and where the "local model" provider points.
func (s *Server) access(*http.Request) (any, error) {
	llama, _, err := llm.LocalEndpoint(s.Cfg)
	if err != nil {
		llama = s.Cfg.LlamaEndpointFile
	}
	return map[string]any{"local": "http://127.0.0.1:" + strconv.Itoa(s.Cfg.Port) + "/", "public": s.Cfg.PublicURL,
		"llama": llama}, nil
}

var httpURL = regexp.MustCompile(`^https?://`)

func (s *Server) saveLLM(r *http.Request) (any, error) {
	var req settings.ProfileChange
	if err := decode(r, &req); err != nil {
		return nil, err
	}
	if req.Provider == "" {
		req.Provider = "custom"
	}
	if req.Provider != "custom" && req.Provider != "local_llama" {
		return nil, invalid("provider 只能是 local_llama 或 custom")
	}
	if req.Temperature != nil && (*req.Temperature < 0 || *req.Temperature > 2) {
		return nil, invalid("temperature 要在 0 到 2 之间")
	}
	if req.MaxTokens != nil && (*req.MaxTokens < 256 || *req.MaxTokens > 131072) {
		return nil, invalid("max_tokens 要在 256 到 131072 之间")
	}
	if req.Provider == "custom" && req.BaseURL != nil && !httpURL.MatchString(strings.TrimSpace(*req.BaseURL)) {
		return nil, apperr.User("接口地址要以 http:// 或 https:// 开头")
	}
	activate := req.Activate == nil || *req.Activate
	id, err := s.Settings.SaveProfile(req, activate)
	if err != nil {
		return nil, err
	}
	out, err := s.Settings.Public()
	if err != nil {
		return nil, err
	}
	out["saved"] = id
	return out, nil
}

func (s *Server) activateLLM(r *http.Request) (any, error) {
	if err := s.Settings.ActivateProfile(r.PathValue("pid")); err != nil {
		return nil, err
	}
	return s.Settings.Public()
}

func (s *Server) deleteLLM(r *http.Request) (any, error) {
	if err := s.Settings.DeleteProfile(r.PathValue("pid")); err != nil {
		return nil, err
	}
	return s.Settings.Public()
}
