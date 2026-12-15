package media

import (
	"encoding/json"
	"io/fs"
	"math"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

// Scales are the factors the upscale menu offers.
var Scales = []float64{1.5, 2.0, 3.0, 4.0}

// MaxSide is how big a result may get (long side, pixels): past 4K many players refuse a video.
var MaxSide = map[string]int{"video": 4096, "image": 8192}

type telaUpscaler struct {
	id    string
	files map[float64]string // factor -> weights prefix in diffusion_models/; 0 = any factor
	label string
	text  string
	spec  string // how a factor becomes the tela spec; %s = the factor
}

// tela's own upscalers (`tela render -i … --upscaler <spec>`), best first. SeedVR2 restores at any size;
// RelayVSR has one set of weights per factor.
var telaUpscalers = []telaUpscaler{
	{"tela:seedvr2-7b", map[float64]string{0: "seedvr2_7b"}, "SeedVR2 7B", "细节和皮肤纹理最好，也最慢", "seedvr2-7b:x%s"},
	{"tela:seedvr2", map[float64]string{0: "seedvr2_3b"}, "SeedVR2 3B", "补出真实细节，效果好，4 秒视频约 2 分钟", "seedvr2:x%s"},
	{"tela:relayvsr", map[float64]string{2: "relayvsr_x2", 4: "relayvsr_x4"}, "RelayVSR", "快，4 秒视频不到 1 分钟，细节一般", "relayvsr-x%s"},
}

// Upscalers lists what can upscale, best first.
type Upscalers struct{ Models string }

func (u Upscalers) telaScales(files map[float64]string) []float64 {
	dm := filepath.Join(u.Models, "diffusion_models")
	have := map[float64]bool{}
	for k, prefix := range files {
		if m, _ := filepath.Glob(filepath.Join(dm, globEscape(prefix)+"*.safetensors")); len(m) > 0 {
			have[k] = true
		}
	}
	out := []float64{}
	for _, s := range Scales {
		if have[0] || have[s] {
			out = append(out, s)
		}
	}
	return out
}

func globEscape(s string) string {
	r := strings.NewReplacer("*", `\*`, "?", `\?`, "[", `\[`)
	return r.Replace(s)
}

// NativeScale reads an ESRGAN-style model's own factor from its file name (2x-…, …_x4, 4xNomos…); 0 = unknown.
func NativeScale(name string) int {
	s := strings.ToLower(filepath.Base(name))
	alnum := func(c byte) bool { return c >= '0' && c <= '9' || c >= 'a' && c <= 'z' }
	digit := func(c byte) bool { return c >= '0' && c <= '9' }
	d18 := func(c byte) bool { return c >= '1' && c <= '8' }
	for i := 0; i < len(s); i++ {
		if i > 0 && alnum(s[i-1]) {
			continue
		}
		if d18(s[i]) && i+1 < len(s) && s[i+1] == 'x' && (i+2 >= len(s) || !digit(s[i+2])) {
			return int(s[i] - '0')
		}
		if s[i] == 'x' && i+1 < len(s) && d18(s[i+1]) && (i+2 >= len(s) || !digit(s[i+2])) {
			return int(s[i+1] - '0')
		}
	}
	return 0
}

// List gives the available upscalers: tela's SeedVR2 / RelayVSR, then ComfyUI upscale_models (spandrel).
func (u Upscalers) List() []string {
	out := []string{}
	for _, t := range telaUpscalers {
		if len(u.telaScales(t.files)) > 0 {
			out = append(out, t.id)
		}
	}
	root := filepath.Join(u.Models, "upscale_models")
	var found []string
	filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		ext := filepath.Ext(p)
		if ext != ".safetensors" && ext != ".pth" && ext != ".pt" {
			return nil
		}
		st, err := os.Stat(p) // follows links, like Path.stat
		if err != nil || st.IsDir() || st.Size() == 0 {
			return nil
		}
		rel, _ := filepath.Rel(root, p)
		found = append(found, rel)
		return nil
	})
	sort.Strings(found)
	return append(out, found...)
}

// UpscalerInfo describes one upscaler for the menu.
type UpscalerInfo struct {
	ID     string    `json:"id"`
	Label  string    `json:"label"`
	Text   string    `json:"text"`
	Scales []float64 `json:"scales"`
	Native *int      `json:"native,omitempty"`
	native bool
}

// Info describes an upscaler. A model of its own factor can also stop short of it (the result is scaled
// down), never go past.
func (u Upscalers) Info(name string) UpscalerInfo {
	for _, t := range telaUpscalers {
		if t.id == name {
			return UpscalerInfo{ID: name, Label: t.label, Text: t.text, Scales: u.telaScales(t.files)}
		}
	}
	native := NativeScale(name)
	limit := 4.0
	if native > 0 {
		limit = float64(native)
	}
	scales := []float64{}
	for _, s := range Scales {
		if s <= limit {
			scales = append(scales, s)
		}
	}
	label := name
	if i := strings.LastIndexByte(name, '.'); i >= 0 {
		label = name[:i]
	}
	info := UpscalerInfo{ID: name, Label: label, Text: "放大模型逐帧放大，画面不变，约 1 分钟", Scales: scales, native: true}
	if native > 0 {
		info.Native = &native
	}
	return info
}

// MarshalJSON writes "native": null for a model of unknown factor, as the API always has.
func (i UpscalerInfo) MarshalJSON() ([]byte, error) {
	type plain UpscalerInfo
	if !i.native {
		return json.Marshal(plain(i))
	}
	return json.Marshal(struct {
		plain
		Native *int `json:"native"`
	}{plain(i), i.Native})
}

// IsTela says whether an upscaler id is one of tela's own.
func IsTela(name string) bool { return strings.HasPrefix(name, "tela:") }

// TelaSpec is the --upscaler argument for one of tela's upscalers at a factor.
func TelaSpec(name string, scale float64) string {
	for _, t := range telaUpscalers {
		if t.id == name {
			return strings.Replace(t.spec, "%s", G(scale), 1)
		}
	}
	return ""
}

// UpscaleTarget is the size an upscale gives (even edges, as the encoders want).
func UpscaleTarget(width, height int, scale float64) (int, int) {
	w, h := int(math.RoundToEven(float64(width)*scale)), int(math.RoundToEven(float64(height)*scale))
	return w - w%2, h - h%2
}
