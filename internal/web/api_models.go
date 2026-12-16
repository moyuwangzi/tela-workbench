package web

import (
	"net/http"
	"os"
	"path/filepath"
	"strings"

	"github.com/moyuwangzi/tela-workbench/internal/engine"
	"github.com/moyuwangzi/tela-workbench/internal/modeldirs"
)

// folderInfo is what one model folder holds.
type folderInfo struct {
	Path        string `json:"path"`
	Exists      bool   `json:"exists"`
	Checkpoints int    `json:"checkpoints"`
	Loras       int    `json:"loras"`
}

func (s *Server) folderInfo(dir string) *folderInfo {
	if dir == "" {
		return nil
	}
	f := &folderInfo{Path: dir}
	if st, err := os.Stat(dir); err == nil && st.IsDir() {
		f.Exists = true
		a := engine.Rules{Models: modeldirs.Only(dir), Settings: s.Rules.Settings}.Available()
		f.Checkpoints, f.Loras = len(a.Checkpoints), len(a.Loras)
	}
	return f
}

// modelDirs: GET /api/settings/models — the main folder, the ComfyUI folder in use and where that choice
// came from (the page, COMFYUI_MODELS, found by itself), and what each holds.
func (s *Server) modelDirs(r *http.Request) (any, error) {
	ch := s.Cfg.Comfy()
	if ch.Path != "" && s.Cfg.ModelDirs().Comfy() == "" {
		ch = modeldirs.Choice{Source: "same"} // the ComfyUI folder is the main one
	}
	_, err := s.Tela.Health(r.Context())
	running := err == nil
	return map[string]any{
		"main": s.folderInfo(s.Cfg.Models), "comfy": s.folderInfo(ch.Path), "source": ch.Source,
		"setting": s.Rules.Settings.ComfyDir(), "env": s.Cfg.ComfyEnv, "discovered": modeldirs.Discover(),
		"engine_running": running,
	}, nil
}

// saveModelDirs: POST /api/settings/models {"comfy": "<folder>" | "off" | ""} — "" goes back to
// COMFYUI_MODELS or the folder tela finds by itself.
func (s *Server) saveModelDirs(r *http.Request) (any, error) {
	var req struct {
		Comfy *string `json:"comfy"`
	}
	if err := decode(r, &req); err != nil {
		return nil, err
	}
	if req.Comfy == nil {
		return nil, invalid("comfy 必填")
	}
	v := strings.TrimSpace(*req.Comfy)
	if v != "" && v != "off" {
		p, ok := modeldirs.Normalize(v)
		switch {
		case !filepath.IsAbs(p):
			return nil, invalid("请填完整的路径，比如 /home/me/ComfyUI/models 或 D:\\ComfyUI\\models")
		case !ok:
			return nil, invalid("%s 不像 ComfyUI 的模型文件夹：里面应该有 diffusion_models、loras 这样的子文件夹", p)
		}
		if st, err := os.Stat(s.Cfg.Models); err == nil {
			if sp, err := os.Stat(p); err == nil && os.SameFile(st, sp) {
				return nil, invalid("这就是主模型目录，不用再加")
			}
		}
		v = p
	}
	if err := s.Rules.Settings.SetComfyDir(v); err != nil {
		return nil, err
	}
	s.forgetCheckup()
	return s.modelDirs(r)
}
