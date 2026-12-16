// Package modeldirs is where the models are: the main folder (TELA_MODELS: downloads go there, the only
// one written) and, read-only, a ComfyUI models folder, as tela itself resolves them (TELA_MODELS first,
// then COMFYUI_MODELS). Both use ComfyUI's layout: diffusion_models/, loras/, text_encoders/, vae/ …
package modeldirs

import (
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
)

// Dirs are the model roots.
type Dirs struct {
	Main  string        // TELA_MODELS
	Extra func() string // the ComfyUI models folder now ("" for none); nil = none
}

// Only is a single root.
func Only(main string) Dirs { return Dirs{Main: main} }

// Comfy is the ComfyUI models folder in use, "" when there is none.
func (d Dirs) Comfy() string {
	if d.Extra == nil {
		return ""
	}
	x := d.Extra()
	if x == "" || same(x, d.Main) {
		return ""
	}
	return x
}

// Roots are the folders to look in, main first.
func (d Dirs) Roots() []string {
	out := []string{d.Main}
	if c := d.Comfy(); c != "" {
		out = append(out, c)
	}
	return out
}

// Find is the full path of rel under sub/ in the first root that has it, "" if none does.
func (d Dirs) Find(sub, rel string) string {
	for _, root := range d.Roots() {
		p := filepath.Join(root, sub, rel)
		if st, err := os.Stat(p); err == nil && !st.IsDir() {
			return p
		}
	}
	return ""
}

// Ref is how to name rel (under sub/) to tela: as it is when the main folder has it (tela finds it there),
// by full path when only the ComfyUI folder has it, so it loads whatever tela's own search would pick.
func (d Dirs) Ref(sub, rel string) string {
	if rel == "" || filepath.IsAbs(rel) {
		return rel
	}
	if st, err := os.Stat(filepath.Join(d.Main, sub, rel)); err == nil && !st.IsDir() {
		return rel
	}
	if p := d.Find(sub, rel); p != "" {
		return p
	}
	return rel
}

// Walk calls fn with every file under sub/ in each root, relative to sub/, each name once (the main folder's
// wins). Symlinked folders are not entered.
func (d Dirs) Walk(sub string, fn func(rel, full string)) {
	seen := map[string]bool{}
	for _, root := range d.Roots() {
		base := filepath.Join(root, sub)
		var rels []string
		full := map[string]string{}
		filepath.WalkDir(base, func(p string, e fs.DirEntry, err error) error {
			if err != nil || e.IsDir() {
				return nil
			}
			rel, _ := filepath.Rel(base, p)
			rel = filepath.ToSlash(rel)
			if !seen[rel] {
				seen[rel] = true
				rels = append(rels, rel)
				full[rel] = p
			}
			return nil
		})
		for _, r := range rels {
			fn(r, full[r])
		}
	}
}

// Glob is the files matching pattern directly in sub/ of every root (full paths, sorted by name, a name
// once).
func (d Dirs) Glob(sub, pattern string) []string {
	seen := map[string]bool{}
	var out []string
	for _, root := range d.Roots() {
		m, _ := filepath.Glob(filepath.Join(root, sub, pattern))
		for _, f := range m {
			if b := filepath.Base(f); !seen[b] {
				seen[b] = true
				out = append(out, f)
			}
		}
	}
	sort.Slice(out, func(i, j int) bool { return filepath.Base(out[i]) < filepath.Base(out[j]) })
	return out
}

// Layout folders: one of them makes a folder look like a ComfyUI models folder.
var Layout = []string{"diffusion_models", "checkpoints", "loras", "text_encoders", "vae", "unet", "upscale_models"}

// Normalize turns what a person points at into the models folder: the models folder itself, a ComfyUI
// folder (…/ComfyUI) or a Windows portable one (…/ComfyUI_windows_portable). ok is false when no
// models folder of ComfyUI's layout is there.
func Normalize(p string) (string, bool) {
	p = filepath.Clean(expandHome(strings.TrimSpace(p)))
	for _, c := range []string{p, filepath.Join(p, "models"), filepath.Join(p, "ComfyUI", "models")} {
		if looksLikeModels(c) {
			return c, true
		}
	}
	return p, false
}

func looksLikeModels(dir string) bool {
	for _, sub := range Layout {
		if st, err := os.Stat(filepath.Join(dir, sub)); err == nil && st.IsDir() {
			return true
		}
	}
	return false
}

// Discover is the ComfyUI models folder tela finds by itself: ~/ComfyUI/models (and, on Windows,
// Documents\ComfyUI\models), "" if neither is there.
func Discover() string {
	home, err := os.UserHomeDir()
	if err != nil {
		return ""
	}
	cands := []string{filepath.Join(home, "ComfyUI", "models")}
	if runtime.GOOS == "windows" {
		cands = append(cands, filepath.Join(home, "Documents", "ComfyUI", "models"))
	}
	for _, c := range cands {
		if looksLikeModels(c) {
			return c
		}
	}
	return ""
}

// Choice is the ComfyUI folder decided from the setting and the environment.
type Choice struct {
	Path   string `json:"path"`   // "" = none
	Source string `json:"source"` // setting | env | auto | off | none
}

// Resolve applies the order: the setting in the page (a folder, or "off"), else COMFYUI_MODELS (a folder or
// "off"), else the folder tela discovers.
func Resolve(setting, env string) Choice {
	for _, v := range []struct{ val, src string }{{setting, "setting"}, {env, "env"}} {
		switch v.val {
		case "":
			continue
		case "off":
			return Choice{Source: "off"}
		default:
			p, _ := Normalize(v.val)
			return Choice{Path: p, Source: v.src}
		}
	}
	if p := Discover(); p != "" {
		return Choice{Path: p, Source: "auto"}
	}
	return Choice{Source: "none"}
}

func same(a, b string) bool {
	a, b = filepath.Clean(a), filepath.Clean(b)
	if runtime.GOOS == "windows" {
		return strings.EqualFold(a, b)
	}
	if a == b {
		return true
	}
	sa, err1 := os.Stat(a)
	sb, err2 := os.Stat(b)
	return err1 == nil && err2 == nil && os.SameFile(sa, sb)
}

func expandHome(p string) string {
	if p == "~" || strings.HasPrefix(p, "~/") || strings.HasPrefix(p, `~\`) {
		if home, err := os.UserHomeDir(); err == nil {
			return filepath.Join(home, p[1:])
		}
	}
	return p
}
