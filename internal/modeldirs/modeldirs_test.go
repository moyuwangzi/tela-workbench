package modeldirs

import (
	"os"
	"path/filepath"
	"reflect"
	"testing"
)

func touch(t *testing.T, p string) {
	t.Helper()
	os.MkdirAll(filepath.Dir(p), 0o755)
	if err := os.WriteFile(p, []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestDirs(t *testing.T) {
	main, comfy := t.TempDir(), filepath.Join(t.TempDir(), "ComfyUI", "models")
	touch(t, filepath.Join(main, "loras", "a.safetensors"))
	touch(t, filepath.Join(main, "loras", "both.safetensors"))
	touch(t, filepath.Join(comfy, "loras", "both.safetensors"))
	touch(t, filepath.Join(comfy, "loras", "sub", "c.safetensors"))
	touch(t, filepath.Join(comfy, "latent_upscale_models", "z_latent_upscaler.safetensors"))
	d := Dirs{Main: main, Extra: func() string { return comfy }}

	var got []string
	d.Walk("loras", func(rel, _ string) { got = append(got, rel) })
	if want := []string{"a.safetensors", "both.safetensors", "sub/c.safetensors"}; !reflect.DeepEqual(got, want) {
		t.Errorf("Walk = %v, want %v", got, want)
	}
	if p := d.Find("loras", "both.safetensors"); p != filepath.Join(main, "loras", "both.safetensors") {
		t.Errorf("Find prefers the main folder: %s", p)
	}
	if r := d.Ref("loras", "a.safetensors"); r != "a.safetensors" {
		t.Errorf("Ref in the main folder stays a name: %s", r)
	}
	if r := d.Ref("loras", "sub/c.safetensors"); r != filepath.Join(comfy, "loras", "sub", "c.safetensors") {
		t.Errorf("Ref only in ComfyUI is a full path: %s", r)
	}
	if r := d.Ref("loras", "gone.safetensors"); r != "gone.safetensors" {
		t.Errorf("Ref of a missing file: %s", r)
	}
	if g := d.Glob("latent_upscale_models", "*latent_upscaler*.safetensors"); len(g) != 1 {
		t.Errorf("Glob = %v", g)
	}
	if !reflect.DeepEqual(Only(main).Roots(), []string{main}) || len((Dirs{Main: main, Extra: func() string { return main }}).Roots()) != 1 {
		t.Error("a single root, or the ComfyUI folder being the main one, is one root")
	}
}

func TestNormalizeResolve(t *testing.T) {
	base := t.TempDir()
	models := filepath.Join(base, "ComfyUI", "models")
	os.MkdirAll(filepath.Join(models, "diffusion_models"), 0o755)
	for _, in := range []string{models, filepath.Join(base, "ComfyUI"), base} { // models, ComfyUI, portable root
		if p, ok := Normalize(in); !ok || p != models {
			t.Errorf("Normalize(%s) = %s %v", in, p, ok)
		}
	}
	if _, ok := Normalize(filepath.Join(base, "nothing")); ok {
		t.Error("a folder without ComfyUI's layout")
	}
	if c := Resolve("off", models); c.Source != "off" || c.Path != "" {
		t.Errorf("off in the page wins: %+v", c)
	}
	if c := Resolve("", models); c.Source != "env" || c.Path != models {
		t.Errorf("COMFYUI_MODELS: %+v", c)
	}
	if c := Resolve(filepath.Join(base, "ComfyUI"), "off"); c.Source != "setting" || c.Path != models {
		t.Errorf("the page's folder: %+v", c)
	}
}
