package teleserve

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/moyuwangzi/tela-workbench/internal/config"
	"github.com/moyuwangzi/tela-workbench/internal/settings"
)

func TestArgsComfyFolder(t *testing.T) {
	main, comfy := t.TempDir(), t.TempDir()
	for _, f := range []string{
		filepath.Join(main, "diffusion_models", "main_ck.safetensors"),
		filepath.Join(comfy, "diffusion_models", "comfy_ck.safetensors"),
		filepath.Join(comfy, "loras", "style", "comfy_lora.safetensors"),
	} {
		os.MkdirAll(filepath.Dir(f), 0o755)
		os.WriteFile(f, []byte("x"), 0o644)
	}
	m := &Manager{Cfg: &config.Config{Models: main, ComfyEnv: comfy, TelaPort: 8765, TelaKeyFile: "/k"}}
	args := strings.Join(m.Args(Pair{Checkpoint: "main_ck.safetensors", Lora: "none"}), " ")
	if !strings.Contains(args, "--checkpoint main_ck.safetensors ") {
		t.Errorf("a checkpoint in the main folder goes by name: %s", args)
	}
	args = strings.Join(m.Args(Pair{Checkpoint: "comfy_ck.safetensors", Lora: "style/comfy_lora.safetensors",
		Styles: []settings.Style{}}), " ")
	for _, want := range []string{"--checkpoint " + filepath.Join(comfy, "diffusion_models", "comfy_ck.safetensors"),
		"--lora " + filepath.Join(comfy, "loras", "style", "comfy_lora.safetensors") + ":1.0"} {
		if !strings.Contains(args, want) {
			t.Errorf("only in the ComfyUI folder: by full path (%s): %s", want, args)
		}
	}
}
