package web

import (
	"os"
	"path/filepath"
	"slices"
	"testing"
)

func TestModelDirs(t *testing.T) {
	c := newTestServer(t)
	var got map[string]any
	if c.do("GET", "/api/settings/models", nil, &got) != 200 || got["source"] != "off" || got["comfy"] != nil {
		t.Fatalf("COMFYUI_MODELS=off: %v", got)
	}
	main := got["main"].(map[string]any)
	if main["exists"] != true || main["checkpoints"].(float64) == 0 {
		t.Errorf("main folder: %v", main)
	}

	comfy := filepath.Join(t.TempDir(), "ComfyUI")
	ck := filepath.Join(comfy, "models", "diffusion_models", "comfy_only_minimax_h3_fl2va.safetensors")
	os.MkdirAll(filepath.Dir(ck), 0o755)
	os.WriteFile(ck, []byte("x"), 0o644)
	if code := c.do("POST", "/api/settings/models", map[string]any{"comfy": comfy}, &got); code != 200 {
		t.Fatalf("save: %d %v", code, got)
	}
	cf := got["comfy"].(map[string]any)
	if got["source"] != "setting" || cf["path"] != filepath.Join(comfy, "models") || cf["checkpoints"].(float64) != 1 {
		t.Errorf("after choosing the ComfyUI folder: %v", got)
	}
	var eng struct {
		Available struct {
			Checkpoints []string `json:"checkpoints"`
			ComfyDir    string   `json:"comfy_dir"`
		} `json:"available"`
	}
	c.do("GET", "/api/engine", nil, &eng)
	if !slices.Contains(eng.Available.Checkpoints, "comfy_only_minimax_h3_fl2va.safetensors") {
		t.Errorf("the engine menu does not list the ComfyUI checkpoint: %v", eng.Available.Checkpoints)
	}

	var dl map[string]any
	if code := c.do("POST", "/api/downloads/target", map[string]any{"to": "comfy"}, &dl); code != 200 || dl["root"] != filepath.Join(comfy, "models") {
		t.Errorf("downloads to ComfyUI: %d %v", code, dl)
	}
	var rep struct {
		ModelsDir string `json:"models_dir"`
	}
	if c.do("GET", "/api/checkup", nil, &rep); rep.ModelsDir != filepath.Join(comfy, "models") {
		t.Errorf("the check-up's download folder: %s", rep.ModelsDir)
	}

	for _, bad := range []string{t.TempDir(), "relative/models", main["path"].(string)} {
		if code := c.do("POST", "/api/settings/models", map[string]any{"comfy": bad}, nil); code != 422 {
			t.Errorf("%s: %d, want 422", bad, code)
		}
	}
	c.do("POST", "/api/settings/models", map[string]any{"comfy": ""}, &got)
	if got["source"] != "off" {
		t.Errorf("back to COMFYUI_MODELS: %v", got)
	}
	if c.do("GET", "/api/downloads", nil, &dl); dl["root"] != main["path"] {
		t.Errorf("no ComfyUI folder any more: downloads go to the main one: %v", dl["root"])
	}
	if code := c.do("POST", "/api/downloads/target", map[string]any{"to": "comfy"}, nil); code != 422 {
		t.Errorf("to ComfyUI without one: %d", code)
	}
}
