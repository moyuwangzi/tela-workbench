// Package engine knows the model families tela runs and which checkpoint + LoRA each recipe needs.
//
// tela takes LoRAs only at startup (per-request LoRA is refused over HTTP), but a request may name another
// checkpoint. So a job whose pair has the same LoRAs as the running engine just sends its checkpoint (tela
// swaps the weights, ≈1 min); different LoRAs restart the engine. Starting and stopping tela serve is the
// runner's job (internal/runner); this package is the rules.
package engine

import (
	"encoding/binary"
	"encoding/json"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"

	"github.com/moyuwangzi/tela-workbench/internal/modeldirs"
	"github.com/moyuwangzi/tela-workbench/internal/settings"
)

var (
	reH3   = regexp.MustCompile(`(?i)(h3|minimax|eros)`)
	reIdeo = regexp.MustCompile(`(?i)ideogram`)
	// a Qwen3-VL text-encoder LoRA for Ideogram's prompt rewriting: not something tela stacks on the DiT
	reTextLora = regexp.MustCompile(`(?i)magic_prompt|qwen3vl`)
	// speed LoRAs made for the video models (step distillation): H3-Image is already distilled to 6 steps
	reAccel = regexp.MustCompile(`(?i)pika|turbo|lightx2v|distill|\d+[-_]?steps?\b`)
	// LightX2V's H3 turbo LoRAs under their published names (minimax_h3_fl2v_turbo_8step_v1.0_768p…)
	reH3Turbo = regexp.MustCompile(`(?i)h3.*turbo.*8[-_]?step`)
)

// IsIdeogram: Ideogram 4.6 dev is a separate image model (CFG-free, 12-step Euler, Flux.2 VAE, Qwen3-VL-8B).
func IsIdeogram(checkpoint string) bool { return checkpoint != "" && reIdeo.MatchString(checkpoint) }

// The pruned MiniMax checkpoints are specialists: Ref2VA reads reference pictures / videos, FL2VA reads first
// and last frames. The 10Eros hybrid does both. H3-Image only makes stills.
const pika6StepKnots = "1.0,0.972973,0.923077,0.8,0.571429,0.333333,0.0"

// Viggle Remake's own 6-step curves (what tela's --preset viggle-remake uses; presets are CLI-only)
var viggleKnots = map[string]string{
	"swap": "1.0,0.990476,0.965243,0.923077,0.8,0.631579,0.0",
	"edit": "1.0,0.983607,0.96,0.923077,0.857143,0.705882,0.0",
}

// RoleName is how a checkpoint role is shown.
var RoleName = map[string]string{"fl2va": "FL2VA", "ref2va": "Ref2VA", "image": "出图", "viggle": "Viggle Remake"}

// RoleOf says what a checkpoint is for: viggle, image, ref2va, fl2va, or all (the hybrid).
func RoleOf(checkpoint string) string {
	low := strings.ToLower(checkpoint)
	switch {
	case strings.Contains(low, "viggle"):
		return "viggle"
	case strings.Contains(low, "h3_image") || strings.Contains(low, "h3-image") || reIdeo.MatchString(low):
		return "image"
	case strings.Contains(low, "ref2v"):
		return "ref2va"
	case strings.Contains(low, "fl2v"):
		return "fl2va"
	}
	return "all"
}

// Sampling is how a model family wants to be sampled.
type Sampling struct {
	Sampler string // "" = let tela choose
	Steps   int    // 0 = tela's own schedule
	Knots   string // a sigma curve; "" = none
	CFG     float64
	Auto    bool   // tela picks everything (H3-Image)
	Shift   string // timestep shift, picture/sound; "" = tela's own 12/3
	Still   string // the shift for a still made with a video model, "" = Shift
	Label   string
}

// SamplingFor matches sampling to the model family; mismatched sampling is the commonest cause of mush.
func SamplingFor(checkpoint, lora string) Sampling {
	ck := strings.ToLower(checkpoint)
	lo := strings.ToLower(lora)
	if lo == "" {
		lo = "none"
	}
	role := RoleOf(checkpoint)
	switch {
	case IsIdeogram(checkpoint): // CFG-free flow matching; only Euler is supported
		return Sampling{Sampler: "euler", Steps: 12, CFG: 1, Label: "Ideogram 12 步 Euler（不用 CFG）"}
	case role == "image": // tela picks its own 6-step schedule for H3-Image: send nothing
		return Sampling{CFG: 1, Auto: true, Label: "模型内置 6 步（自动）"}
	case role == "viggle":
		kind := "swap"
		if strings.Contains(ck, "edit") {
			kind = "edit"
		}
		return Sampling{Sampler: "euler", Steps: 6, Knots: viggleKnots[kind], CFG: 1, Label: "Viggle 官方 6 步"}
	case strings.Contains(lo, "pika"):
		return Sampling{Sampler: "lcm", Steps: 6, Knots: pika6StepKnots, CFG: 1, Label: "Pika 加速 6 步（LCM）"}
	case strings.Contains(lo, "anyflow"): // NVIDIA AnyFlow 2.0: 4 steps, 6 and 8 work too
		return Sampling{Sampler: "euler", Steps: 4, CFG: 1, Shift: "12/3", Label: "AnyFlow 加速 4 步"}
	case strings.Contains(lo, "lightx2v") || reH3Turbo.MatchString(lo): // its own sigma curve is 8 steps at 6/3
		return Sampling{Sampler: "euler", Steps: 8, CFG: 1, Shift: "6/3", Label: "LightX2V 加速 8 步"}
	case strings.Contains(ck, "fasth3"):
		return Sampling{Sampler: "euler", Steps: 8, CFG: 1, Shift: "6/3", Label: "模型内置加速 8 步"}
	case strings.Contains(ck, "8step") || strings.Contains(ck, "turbo"):
		return Sampling{Sampler: "euler", Steps: 8, CFG: 1, Label: "模型内置加速 8 步"}
	}
	return Sampling{Sampler: "euler", Steps: 25, CFG: 1, Shift: "6/3", Still: "3/3", Label: "原生 25 步（慢，约 3 倍时间）"}
}

// CheckPair says why a LoRA does not suit a checkpoint ("" = it does).
func CheckPair(checkpoint, lora string) string {
	lo := strings.ToLower(lora)
	if lo == "" {
		lo = "none"
	}
	role := RoleOf(checkpoint)
	switch {
	case lo != "none" && reTextLora.MatchString(lo):
		return "这是 Ideogram 文本编码器的 magic prompt LoRA，不能叠在画图模型上"
	case IsIdeogram(checkpoint) && lo != "none" && !reIdeo.MatchString(lo):
		return "这是 MiniMax-H3 的 LoRA，Ideogram 4.6 用不了"
	case lo != "none" && reIdeo.MatchString(lo) && !IsIdeogram(checkpoint):
		return "这是 Ideogram 4.6 的 LoRA，MiniMax-H3 用不了"
	case role == "image" && lo != "none" && reAccel.MatchString(lo):
		return "这是视频模型的加速 LoRA，MiniMax-H3-Image 自带 6 步，不能叠"
	case role == "ref2va" && strings.Contains(lo, "fl2v"):
		return "这个 LoRA 是给 FL2VA 模型用的，和 Ref2VA 模型不配套"
	case role == "fl2va" && strings.Contains(lo, "ref2v"):
		return "这个 LoRA 是给 Ref2VA 模型用的，和 FL2VA 模型不配套"
	}
	return ""
}

// SlotText says what each slot is used for.
var SlotText = map[string]string{
	"fl2va":  "文生视频、图生视频、首尾帧、续拍、配音、不带参考图的出图",
	"ref2va": "全能参考、分镜草稿、动作迁移、导演台、带参考图的出图",
	"image":  "出图（不选就跟着上面两栏走）",
	"swap":   "视频换人", "vedit": "视频编辑",
}

var slotRecipes = []struct {
	slot    string
	recipes []string
}{
	{"fl2va", []string{"t2v", "i2v", "fl2v", "extend", "dub"}},
	{"ref2va", []string{"ref", "board", "motion"}},
	{"swap", []string{"swap"}},
	{"vedit", []string{"vedit"}},
	{"image", []string{"imgedit", "inpaint"}}, // 改图 / 局部重绘 need the image model (出图 can fall back to the video ones)
}

// FixedSlots are Viggle Remake: fixed checkpoints, no LoRA.
var FixedSlots = []string{"swap", "vedit"}

func isFixed(slot string) bool { return slot == "swap" || slot == "vedit" }

// Rules answers questions about the models installed and the slots set up.
type Rules struct {
	Models   modeldirs.Dirs
	Settings settings.Store
}

// ViggleFile is the Viggle Remake checkpoint for "swap" or "edit" (INT8 preferred over INT4), "" if none.
func (r Rules) ViggleFile(kind string) string {
	var found []string
	r.Models.Walk("diffusion_models", func(rel, _ string) {
		if base := filepath.Base(rel); strings.HasSuffix(base, ".safetensors") && matchViggle(base, kind) {
			found = append(found, rel)
		}
	})
	sort.Strings(found)
	for _, f := range found {
		if strings.Contains(strings.ToLower(f), "int8") {
			return f
		}
	}
	if len(found) > 0 {
		return found[0]
	}
	return ""
}

// matchViggle is the glob *viggle*<kind>*.safetensors (case-sensitive, like Path.rglob on Linux).
func matchViggle(name, kind string) bool {
	i := strings.Index(name, "viggle")
	return i >= 0 && strings.Contains(name[i+len("viggle"):], kind)
}

// Engine reads the slot settings (defaults when the database cannot be read).
func (r Rules) Engine() settings.Engine {
	e, err := r.Settings.Engine()
	if err != nil {
		return settings.EngineFromRaw(nil)
	}
	return e
}

// SlotFor is the slot a recipe renders on.
func (r Rules) SlotFor(recipe string, inputs map[string][]string) string {
	if recipe == "control" { // ControlNet runs on either video model: reference pictures need Ref2VA
		for _, ref := range inputs["refs"] {
			if ref != "" {
				return "ref2va"
			}
		}
		return "fl2va"
	}
	for _, sr := range slotRecipes {
		for _, id := range sr.recipes {
			if id == recipe {
				return sr.slot
			}
		}
	}
	if r.Engine()["image"].Checkpoint != "" {
		return "image"
	}
	for _, v := range inputs { // pictures: references need Ref2VA
		if len(v) > 0 {
			return "ref2va"
		}
	}
	return "fl2va"
}

// Pair is a checkpoint with its LoRAs.
type Pair struct {
	Checkpoint string           `json:"checkpoint"`
	Lora       string           `json:"lora"`
	Styles     []settings.Style `json:"styles"`
	Steps      *int             `json:"steps,omitempty"`
}

// PairOf is a slot's model pair; eng nil = the saved settings.
func (r Rules) PairOf(slot string, eng settings.Engine) Pair {
	if isFixed(slot) {
		kind := "edit"
		if slot == "swap" {
			kind = "swap"
		}
		return Pair{Checkpoint: r.ViggleFile(kind), Lora: "none", Styles: []settings.Style{}}
	}
	if eng == nil {
		eng = r.Engine()
	}
	s := eng[slot]
	styles := s.Styles
	if styles == nil {
		styles = []settings.Style{}
	}
	return Pair{Checkpoint: s.Checkpoint, Lora: s.Lora, Styles: styles, Steps: s.Steps}
}

// LoraKey is what has to match for the running engine to serve a pair without a restart.
func LoraKey(lora string, styles []settings.Style) string {
	if lora == "" {
		lora = "none"
	}
	if styles == nil {
		styles = []settings.Style{}
	}
	b, _ := json.Marshal(struct {
		L string
		S []settings.Style
	}{lora, styles})
	return string(b)
}

// LoraMode reads what a LoRA was trained on (fl2va / ref2va / image …) from its safetensors header, or "".
func (r Rules) LoraMode(name string) string {
	f, err := os.Open(r.Models.Find("loras", name))
	if err != nil {
		return ""
	}
	defer f.Close()
	var n uint64
	if err := binary.Read(f, binary.LittleEndian, &n); err != nil || n > 64<<20 {
		return ""
	}
	buf := make([]byte, n)
	if _, err := f.Read(buf); err != nil {
		return ""
	}
	var hdr map[string]json.RawMessage
	if json.Unmarshal(buf, &hdr) != nil {
		return ""
	}
	var meta map[string]any
	json.Unmarshal(hdr["__metadata__"], &meta)
	s := func(k string) string { v, _ := meta[k].(string); return v }
	arch := strings.ToLower(s("ss_architecture") + " " + s("modelspec.architecture"))
	if strings.Contains(strings.NewReplacer("-", "", "_", "").Replace(arch), "h3image") {
		return "image" // trained on MiniMax-H3-Image
	}
	switch v := meta["ss_h3_training_mode"].(type) {
	case string:
		return strings.ToLower(v)
	case nil:
		return ""
	default:
		b, _ := json.Marshal(v)
		return strings.ToLower(string(b))
	}
}

// SlotProblem says why a pair cannot go in a slot ("" = it can).
func SlotProblem(slot, checkpoint, lora string) string {
	role := ""
	if checkpoint != "" {
		role = RoleOf(checkpoint)
	}
	switch {
	case isFixed(slot):
		if checkpoint == "" {
			return "模型目录里没有 Viggle Remake 模型"
		}
		return ""
	case slot == "image":
		if checkpoint == "" || role == "image" {
			return ""
		}
		return checkpoint + " 不是出图模型"
	case role != slot && role != "all":
		return checkpoint + " 是 " + RoleName[role] + " 专用模型，不能放在这一栏"
	}
	return CheckPair(checkpoint, lora)
}

// RecommendedSteps is the step count the model family calls for (H3-Image: tela's own 6).
func RecommendedSteps(checkpoint, lora string) int {
	if s := SamplingFor(checkpoint, lora).Steps; s != 0 {
		return s
	}
	return 6
}

// WithSteps applies a slot's own step count (设置 › 采样步数) on top of the recommended sampling.
func WithSteps(rec Sampling, steps *int, checkpoint, lora string) Sampling {
	if steps == nil || *steps == 0 {
		return rec
	}
	def := RecommendedSteps(checkpoint, lora)
	if *steps == def && !rec.Auto {
		return rec // same count as recommended: keep the model's own curve too
	}
	// tela rebuilds the schedule from steps, so a distilled model's own curve (knots) no longer applies
	rec.Steps, rec.Knots, rec.Auto = *steps, "", false
	rec.Label = "自定义 " + strconv.Itoa(*steps) + " 步（推荐 " + strconv.Itoa(def) + " 步）"
	return rec
}

// Profile is a slot's pair with the sampling it renders with.
type Profile struct {
	Pair
	Sampling
	Slot string
}

// ProfileOf is what a job on a slot renders with.
func (r Rules) ProfileOf(slot string, eng settings.Engine) Profile {
	pair := r.PairOf(slot, eng)
	rec := SamplingFor(pair.Checkpoint, pair.Lora)
	if !isFixed(slot) {
		rec = WithSteps(rec, pair.Steps, pair.Checkpoint, pair.Lora)
	}
	return Profile{Pair: pair, Sampling: rec, Slot: slot}
}

// Supports reports whether the slot a recipe needs is set up with a pair that works.
func (r Rules) Supports(recipe string, inputs map[string][]string) bool {
	slot := r.SlotFor(recipe, inputs)
	pair := r.PairOf(slot, nil)
	return SlotProblem(slot, pair.Checkpoint, pair.Lora) == ""
}

// ControlNetFile is the MiniMax-H3 ControlNet-Union in model_patches/ (v2 INT8 preferred), "" if none.
func (r Rules) ControlNetFile() string {
	var found []string
	r.Models.Walk("model_patches", func(rel, _ string) {
		name := filepath.Base(rel)
		if strings.HasSuffix(name, ".safetensors") {
			if i := strings.Index(name, "controlnet"); i >= 0 && strings.Contains(name[i:], "union") {
				found = append(found, rel)
			}
		}
	})
	sort.Strings(found)
	var pruned []string
	for _, f := range found {
		if strings.Contains(strings.ToLower(f), "pruned") {
			pruned = append(pruned, f)
		}
	}
	if len(pruned) > 0 {
		found = pruned
	}
	best, bestRank := "", -1
	for _, f := range found { // max() keeps the first of equal ranks
		rank := 0
		if strings.Contains(f, "2.0") {
			rank += 2
		}
		if strings.Contains(strings.ToLower(f), "int8") {
			rank++
		}
		if rank > bestRank {
			best, bestRank = f, rank
		}
	}
	return best
}
