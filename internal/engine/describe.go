package engine

import (
	"reflect"
	"sort"
	"strings"

	"github.com/moyuwangzi/tela-workbench/internal/settings"
)

// SlotInfo is one slot as the settings page shows it.
type SlotInfo struct {
	Checkpoint      string           `json:"checkpoint"`
	Lora            string           `json:"lora"`
	Styles          []settings.Style `json:"styles"`
	Steps           *int             `json:"steps"`
	Text            string           `json:"text"`
	Sampling        string           `json:"sampling"`
	DefaultSteps    *int             `json:"default_steps"`
	DefaultSampling string           `json:"default_sampling"`
	Curve           bool             `json:"curve"` // the recommended sampling uses its own sigma curve
	Family          string           `json:"family"`
	Problem         *string          `json:"problem"`
}

// About is what the slots, as set up, can do.
type About struct {
	Slots   map[string]SlotInfo `json:"slots"`
	Same    bool                `json:"same"`
	Recipes []string            `json:"recipes"`
	Viggle  map[string]*string  `json:"viggle"`
}

func optStr(s string) *string {
	if s == "" {
		return nil
	}
	return &s
}

// Describe explains a slot setup: sampling, problems, and which recipes it makes available.
func (r Rules) Describe(eng settings.Engine) About {
	slots := map[string]SlotInfo{}
	ok := map[string]bool{}
	for _, s := range settings.Slots {
		p := eng[s]
		styles := p.Styles
		if styles == nil {
			styles = []settings.Style{}
		}
		info := SlotInfo{Checkpoint: p.Checkpoint, Lora: p.Lora, Styles: styles, Steps: p.Steps, Text: SlotText[s], Family: "h3"}
		if IsIdeogram(p.Checkpoint) {
			info.Family = "ideogram"
		}
		if p.Checkpoint != "" {
			rec := SamplingFor(p.Checkpoint, p.Lora)
			info.Sampling = WithSteps(rec, p.Steps, p.Checkpoint, p.Lora).Label
			def := RecommendedSteps(p.Checkpoint, p.Lora)
			info.DefaultSteps = &def
			info.DefaultSampling = rec.Label
			info.Curve = rec.Knots != ""
		}
		info.Problem = optStr(SlotProblem(s, p.Checkpoint, p.Lora))
		ok[s] = info.Problem == nil
		slots[s] = info
	}
	recipes := map[string]bool{}
	for _, sr := range slotRecipes {
		if (sr.slot == "fl2va" || sr.slot == "ref2va") && ok[sr.slot] {
			for _, id := range sr.recipes {
				recipes[id] = true
			}
		}
	}
	video := ok["fl2va"] || ok["ref2va"]
	img := eng["image"].Checkpoint != ""
	if (img && ok["image"]) || (!img && video) {
		recipes["image"] = true
	}
	if img && ok["image"] {
		recipes["imgedit"], recipes["inpaint"] = true, true
	}
	if video && r.ControlNetFile() != "" {
		recipes["control"] = true
	}
	viggle := map[string]*string{"swap": optStr(r.ViggleFile("swap")), "edit": optStr(r.ViggleFile("edit"))}
	if viggle["swap"] != nil {
		recipes["swap"] = true
	}
	if viggle["edit"] != nil {
		recipes["vedit"] = true
	}
	list := make([]string, 0, len(recipes))
	for id := range recipes {
		list = append(list, id)
	}
	sort.Strings(list)
	fl, ref := eng["fl2va"], eng["ref2va"]
	same := fl.Checkpoint == ref.Checkpoint && fl.Lora == ref.Lora && reflect.DeepEqual(normStyles(fl.Styles), normStyles(ref.Styles))
	return About{Slots: slots, Same: same, Recipes: list, Viggle: viggle}
}

func normStyles(s []settings.Style) []settings.Style {
	if s == nil {
		return []settings.Style{}
	}
	return s
}

// Available lists the MiniMax-H3 / Ideogram checkpoints and LoRAs in the model folder.
type Available struct {
	Checkpoints []string          `json:"checkpoints"`
	Loras       []string          `json:"loras"`
	Roles       map[string]string `json:"roles"`
	LoraModes   map[string]string `json:"lora_modes"`
	ModelsDir   string            `json:"models_dir"`
	ComfyDir    string            `json:"comfy_dir"` // the ComfyUI models folder read too, "" if none
}

// Available scans diffusion_models/ and loras/.
func (r Rules) Available() Available {
	scan := func(sub string) []string {
		out := []string{}
		r.Models.Walk(sub, func(rel, _ string) {
			if strings.HasSuffix(rel, ".safetensors") && (reH3.MatchString(rel) || reIdeo.MatchString(rel)) && !reTextLora.MatchString(rel) {
				out = append(out, rel)
			}
		})
		sort.Strings(out)
		return out
	}
	a := Available{Checkpoints: scan("diffusion_models"), Loras: scan("loras"), Roles: map[string]string{},
		LoraModes: map[string]string{}, ModelsDir: r.Models.Main, ComfyDir: r.Models.Comfy()}
	for _, c := range a.Checkpoints {
		a.Roles[c] = RoleOf(c)
	}
	for _, l := range a.Loras {
		a.LoraModes[l] = r.LoraMode(l)
	}
	return a
}
