package media

import (
	"encoding/json"
	"math"
	"strconv"
	"strings"
	"time"
)

// TelaMeta returns the render settings tela embeds in what it writes (--metadata embed): a PNG text chunk
// "tela", or the MP4 "comment" tag. nil when the file carries none.
func (t *Tools) TelaMeta(path string) map[string]any {
	var raw string
	switch KindOf(path) {
	case "image":
		text, ok := pngText(path, "tela")
		if !ok {
			return nil
		}
		raw = text
	case "video":
		data, err := t.probeJSON(path, 30*time.Second, "-show_entries", "format_tags=comment")
		if err != nil {
			return nil
		}
		f, _ := data["format"].(map[string]any)
		tags, _ := f["tags"].(map[string]any)
		raw, _ = tags["comment"].(string)
	default:
		return nil
	}
	if raw == "" {
		return nil
	}
	var meta map[string]any
	if err := json.Unmarshal([]byte(raw), &meta); err != nil {
		return nil
	}
	if _, ok := meta["tela_version"]; !ok {
		return nil
	}
	return meta
}

// TelaParams is what the create page can take from a tela RenderSpec.
type TelaParams struct {
	Recipe   *string  `json:"recipe"`
	Prompt   string   `json:"prompt"`
	Negative string   `json:"negative"`
	Seed     *int64   `json:"seed"`
	Steps    *int64   `json:"steps"`
	CFG      *float64 `json:"cfg"`
	Seconds  *float64 `json:"seconds"`
	Width    *int     `json:"width"`
	Height   *int     `json:"height"`
	Model    string   `json:"model"`
	Loras    []string `json:"loras"`
	Inputs   []string `json:"inputs"`
	Options  []string `json:"options"`
	Version  string   `json:"version"`
}

func str(v any) string {
	switch x := v.(type) {
	case nil:
		return ""
	case string:
		return x
	case float64:
		return strconv.FormatFloat(x, 'f', -1, 64)
	case bool:
		if x {
			return "True"
		}
		return "False"
	}
	b, _ := json.Marshal(v)
	return string(b)
}

func truthy(v any) bool {
	switch x := v.(type) {
	case nil:
		return false
	case string:
		return x != ""
	case float64:
		return x != 0
	case bool:
		return x
	case []any:
		return len(x) > 0
	case map[string]any:
		return len(x) > 0
	}
	return true
}

func toInt(v any) (int64, bool) {
	switch x := v.(type) {
	case float64:
		return int64(x), true // Python int() truncates
	case string:
		n, err := strconv.ParseInt(strings.TrimSpace(x), 10, 64)
		return n, err == nil
	}
	return 0, false
}

func toFloat(v any) (float64, bool) {
	switch x := v.(type) {
	case float64:
		return x, true
	case string:
		f, err := strconv.ParseFloat(strings.TrimSpace(x), 64)
		return f, err == nil
	}
	return 0, false
}

// TelaParamsOf reads a tela RenderSpec: the prompt, seed and sampling, the clip length, the frame shape and a
// best guess at the recipe. CLI flags ride in "options" as key=value. Input files lived on the machine that
// rendered it, so they are listed, not carried over.
func TelaParamsOf(meta map[string]any) TelaParams {
	var opts []string
	if list, ok := meta["options"].([]any); ok {
		for _, o := range list {
			if s, ok := o.(string); ok {
				opts = append(opts, s)
			}
		}
	}
	kv := map[string][]string{}
	for _, o := range opts {
		k, v, _ := strings.Cut(o, "=")
		kv[k] = append(kv[k], v)
	}
	first := func(k string) string {
		if len(kv[k]) > 0 {
			return kv[k][0]
		}
		return ""
	}
	frames, _ := toInt(meta["frames"])
	w64, _ := toInt(meta["width"])
	h64, _ := toInt(meta["height"])
	w, h := int(w64), int(h64)
	if (w == 0 || h == 0) && strings.Contains(str(meta["size"]), "x") {
		parts := strings.Split(str(meta["size"]), "x")
		if len(parts) >= 2 {
			w, _ = strconv.Atoi(parts[0])
			h, _ = strconv.Atoi(parts[1])
		}
	}
	var refs []string
	if list, ok := meta["refs"].([]any); ok {
		for _, r := range list {
			refs = append(refs, str(r))
		}
	}
	inputs := append([]string{}, refs...)
	for _, k := range []string{"input", "first-frame", "last-frame", "extend", "dub", "control"} {
		inputs = append(inputs, kv[k]...)
	}
	var recipe *string
	set := func(s string) { recipe = &s }
	switch {
	case len(kv["upscaler"]) > 0 && !truthy(meta["prompt"]):
		// an upscale-only file: nothing to re-render
	case frames <= 1:
		if len(refs) > 0 || len(kv["input"]) > 0 {
			set("imgedit")
		} else {
			set("image")
		}
	case len(kv["extend"]) > 0:
		set("extend")
	case len(kv["last-frame"]) > 0:
		set("fl2v")
	case len(refs) > 0:
		set("ref")
	case len(kv["input"]) > 0 || len(kv["first-frame"]) > 0:
		set("i2v")
	default:
		set("t2v")
	}
	hidden := map[string]bool{"checkpoint": true, "steps": true, "preview": true, "prompt-neg": true, "lora": true, "seed": true, "cfg": true}
	shown := []string{}
	for _, o := range opts {
		k, _, _ := strings.Cut(o, "=")
		if !hidden[k] {
			shown = append(shown, o)
		}
	}
	if len(shown) > 20 {
		shown = shown[:20]
	}
	p := TelaParams{Recipe: recipe, Prompt: str(meta["prompt"]), Model: str(meta["model"]), Version: str(meta["tela_version"]),
		Inputs: inputs, Options: shown, Loras: []string{}}
	if p.Inputs == nil {
		p.Inputs = []string{}
	}
	p.Negative = str(meta["prompt_neg"])
	if p.Negative == "" {
		p.Negative = first("prompt-neg")
	}
	if seed, ok := meta["seed"].(float64); ok && seed >= 0 && seed == math.Trunc(seed) {
		s := int64(seed)
		p.Seed = &s
	}
	stepsRaw := meta["steps"]
	if !truthy(stepsRaw) {
		stepsRaw = first("steps")
	}
	if truthy(stepsRaw) {
		if n, ok := toInt(stepsRaw); ok {
			p.Steps = &n
		}
	}
	if truthy(meta["cfg"]) || meta["cfg"] == 0.0 {
		if f, ok := toFloat(meta["cfg"]); ok {
			p.CFG = &f
		}
	}
	if frames > 1 {
		s := math.Round(float64(frames)/FPS*100) / 100
		p.Seconds = &s
	}
	if w != 0 {
		p.Width = &w
	}
	if h != 0 {
		p.Height = &h
	}
	if p.Model == "" {
		p.Model = first("checkpoint")
	}
	for _, v := range kv["lora"] {
		if i := strings.LastIndexByte(v, '/'); i >= 0 {
			v = v[i+1:]
		}
		p.Loras = append(p.Loras, v)
		if len(p.Loras) == 8 {
			break
		}
	}
	return p
}
