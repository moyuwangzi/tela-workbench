package recipes

import (
	"math"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/moyuwangzi/tela-workbench/internal/apperr"
	"github.com/moyuwangzi/tela-workbench/internal/engine"
	"github.com/moyuwangzi/tela-workbench/internal/media"
	"github.com/moyuwangzi/tela-workbench/internal/model"
	"github.com/moyuwangzi/tela-workbench/internal/refs"
)

// Planner validates requests and builds tela payloads.
type Planner struct {
	Rules engine.Rules
	Media *media.Tools
	Refs  refs.Roots
	// Speed: the running engine's version and 「设置 › 加速」 (nil: no speed-ups, as in planning previews)
	Speed func() Speed
}

// LiftFile is the native latent upscaler (SelfLift) for 超清, "" if none is installed.
func (pl Planner) LiftFile() string {
	m := pl.Rules.Models.Glob("latent_upscale_models", "*latent_upscaler*.safetensors")
	if len(m) == 0 {
		return ""
	}
	return pl.Rules.Models.Ref("latent_upscale_models", filepath.Base(m[0]))
}

// Dials lists the steering vectors tela can load (dials/ or loras/dials/ under the model folder).
func (pl Planner) Dials() []string {
	seen := map[string]bool{}
	for _, sub := range []string{"dials", "loras/dials"} {
		for _, f := range pl.Rules.Models.Glob(sub, "*.safetensors") {
			if st, err := os.Stat(f); err == nil && !st.IsDir() {
				seen[strings.TrimSuffix(filepath.Base(f), ".safetensors")] = true
			}
		}
	}
	out := []string{}
	for k := range seen {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

// Ideogram reports whether the 出图 slot holds Ideogram 4.6 rather than MiniMax-H3-Image.
func (pl Planner) Ideogram() bool {
	return engine.IsIdeogram(pl.Rules.PairOf("image", nil).Checkpoint)
}

// mpTable gives the pixel budgets of 草稿 / 标准 / 精细, which depend on the model that will render, and the
// long-side limit that goes with them (0 = none).
func (pl Planner) mpTable(r *Recipe) (map[string]float64, int) {
	switch {
	case r.Remake != "":
		return mp.Remake, 0
	case r.Kind == "video":
		return mp.Video, 0
	case pl.Rules.SlotFor(r.ID, nil) != "image":
		return mp.Image, 0
	case pl.Ideogram():
		return mp.Ideogram, IdeogramMaxSide
	}
	return mp.H3Image, H3ImageMaxSide
}

// Material is one input file with its reference label.
type Material struct {
	Slot  string `json:"slot"`
	Label string `json:"label"`
	Ref   string `json:"ref"`
	Path  string `json:"path"`
	Kind  string `json:"kind"`
	Tag   string `json:"tag"`
}

var kindWord = map[string]string{"image": "图片", "video": "视频", "audio": "音频"}

// Materials orders the inputs with their reference labels, checked against the slot spec.
func (pl Planner) Materials(r *Recipe, inputs map[string][]string) ([]Material, error) {
	var out []Material
	counters := map[string]int{}
	for _, slot := range r.Slots {
		var list []string
		for _, ref := range inputs[slot.Key] {
			if ref != "" {
				list = append(list, ref)
			}
		}
		if len(list) < slot.Min {
			return nil, apperr.User("「%s」需要%s", r.Name, slot.Label)
		}
		if len(list) > slot.Max {
			return nil, apperr.User("%s最多 %d 个", slot.Label, slot.Max)
		}
		for _, ref := range list {
			path, err := pl.Refs.Resolve(ref)
			if err != nil {
				return nil, err
			}
			kind := media.KindOf(path)
			if kind != slot.Type {
				return nil, apperr.User("%s需要%s", slot.Label, kindWord[slot.Type])
			}
			counters[slot.Tag]++
			out = append(out, Material{Slot: slot.Key, Label: slot.Label, Ref: ref, Path: path, Kind: kind,
				Tag: "<" + slot.Tag + " " + itoa(counters[slot.Tag]) + ">"})
		}
	}
	return out, nil
}

// aspectOf: a fixed 画幅, or "auto" = follow the slot the recipe names, else the first picture, else 9:16.
func (pl Planner) aspectOf(r *Recipe, mats []Material, aspect string) (float64, float64, error) {
	if a, ok := Aspects[aspect]; ok {
		return a[0], a[1], nil
	}
	var pick *Material
	for i := range mats {
		if mats[i].Slot == r.AspectFrom {
			pick = &mats[i]
			break
		}
	}
	if pick == nil {
		for i := range mats {
			if mats[i].Kind == "image" || mats[i].Kind == "video" {
				pick = &mats[i]
				break
			}
		}
	}
	if pick == nil {
		a := Aspects["9:16"]
		return a[0], a[1], nil
	}
	info, err := pl.Media.Probe(pick.Path)
	if err != nil {
		return 0, 0, err
	}
	return float64(info.Width), float64(info.Height), nil
}

// Plan is a checked request: sizes, frames and labels.
type Plan struct {
	Recipe         *Recipe
	Materials      []Material
	Width, Height  int
	Lift           bool // 超清: lifted to 2× before the last steps
	Frames         int
	TotalFrames    int // 续拍: the locked part plus the new part
	Seconds        float64
	VideoStart     float64
	ClipSeconds    float64 // 配音: the part that gets sound
	SourceDuration float64
	GuideHasAudio  bool
}

func (p *Plan) video(r *Recipe) *Material {
	for i := range p.Materials {
		if p.Materials[i].Kind == "video" {
			return &p.Materials[i]
		}
	}
	return nil
}

// Plan validates a request and works out size, frames and labels (no rendering).
func (pl Planner) Plan(recipeID string, p model.Params) (*Plan, error) {
	r := ByID(recipeID)
	if r == nil {
		return nil, apperr.User("未知配方 %s", recipeID)
	}
	inputs := p.Inputs()
	if !pl.Rules.Supports(recipeID, inputs) {
		return nil, apperr.User("「设置」里给「%s」选的模型和 LoRA 不配套，去「设置」改一下", r.Name)
	}
	mats, err := pl.Materials(r, inputs)
	if err != nil {
		return nil, err
	}
	if r.ID == "inpaint" { // 局部重绘: the painted mask (white = redraw) comes with the job
		ref := p.Str("mask_ref")
		if ref == "" {
			return nil, apperr.User("先在原图上涂出要重画的地方")
		}
		if path, err := pl.Refs.Resolve(ref); err != nil || media.KindOf(path) != "image" {
			return nil, apperr.User("涂的遮罩找不到了，重新涂一次")
		}
	}
	aspect := p.Str("aspect")
	if aspect == "" || r.AspectLock {
		aspect = "auto"
	}
	aw, ah, err := pl.aspectOf(r, mats, aspect)
	if err != nil {
		return nil, err
	}
	quality := p.Str("quality")
	if quality == "" {
		quality = "standard"
	}
	table, maxSide := pl.mpTable(r)
	out := &Plan{Recipe: r, Materials: mats}
	if quality == "ultra" { // 超清: sample at 标准, lift the latents 2× before the last steps
		if !r.Lift {
			return nil, apperr.User("「%s」不支持超清", r.Name)
		}
		if pl.LiftFile() == "" {
			return nil, apperr.User("latent_upscale_models 里没有潜空间放大模型（minimax_h3_latent_upscaler）")
		}
		quality, out.Lift = "standard", true
	}
	budget, ok := table[quality]
	if !ok {
		return nil, apperr.User("未知画质 %s", quality)
	}
	if short, ok := videoShort[quality]; ok && r.Kind == "video" {
		out.Width, out.Height = media.SizeShort(aw, ah, short)
	} else {
		out.Width, out.Height = media.SizeFor(aw, ah, budget, maxSide)
	}
	if r.Kind != "video" {
		return out, nil
	}

	seconds := p.Num("seconds", 0)
	if seconds == 0 {
		seconds = 5
	}
	var frames int
	switch {
	case r.WholeVideo: // 配音: the whole video from its start point, up to 22 s
		vid := out.video(r)
		info, err := pl.Media.Probe(vid.Path)
		if err != nil {
			return nil, err
		}
		start := math.Max(0, p.Num("video_start", 0))
		avail := info.Duration - start
		if avail < 0.5 {
			return nil, apperr.User("%s的起点已经超过视频长度", vid.Label)
		}
		seconds = math.Min(avail, MaxSeconds)
		out.VideoStart, out.ClipSeconds, out.SourceDuration = start, seconds, info.Duration
		frames = media.FramesFor(seconds)
	case r.GuideVideo:
		vid := out.video(r)
		info, err := pl.Media.Probe(vid.Path)
		if err != nil {
			return nil, err
		}
		start := math.Max(0, p.Num("video_start", 0))
		avail := info.Duration - start
		if avail < 0.5 {
			return nil, apperr.User("%s的起点已经超过视频长度", vid.Label)
		}
		seconds = math.Min(seconds, math.Min(avail, MaxSeconds))
		out.VideoStart, out.GuideHasAudio = start, info.HasAudio
		if seconds*24 >= 22 {
			frames = media.FramesWithin(seconds)
		} else {
			frames = 22
		}
	default:
		frames = media.FramesFor(seconds)
	}
	if r.Extend || p.Bool("extend_ref") {
		// 续拍: tela locks the last 1.6 s of the clip at the start and renders on from there; frames is the
		// new part, the request asks for both together
		if r.Extend {
			info, err := pl.Media.Probe(out.video(r).Path)
			if err != nil {
				return nil, err
			}
			if info.Duration < float64(ExtendAnchor)/media.FPS+0.3 {
				return nil, apperr.User("原视频至少要 2 秒，才能接着往下拍")
			}
		}
		total := media.FramesFor(float64(ExtendAnchor+frames) / media.FPS)
		if total > MaxFrames {
			return nil, apperr.User("续拍一次最多往后接 %s 秒", fmtF0(float64(MaxFrames-ExtendAnchor)/media.FPS))
		}
		out.TotalFrames = total
		frames = total - ExtendAnchor
	}
	if frames < 22 || frames > MaxFrames {
		return nil, apperr.User("单段视频最长 22 秒，再长画面会开始重复。更长的片子请用「导演」分成几个镜头")
	}
	out.Frames = frames
	out.Seconds = math.Round(float64(frames)/media.FPS*1000) / 1000
	return out, nil
}

func itoa(n int) string { return media.G(float64(n)) }

// fmtF0 is Python's "{:.0f}" (round half to even).
func fmtF0(f float64) string { return media.G(math.RoundToEven(f)) }

// Public is the recipe list for the browser. The quality table depends on the engine settings, so it is
// worked out per request.
func (pl Planner) Public() map[string]any {
	ideo := pl.Ideogram()
	lift := pl.LiftFile() != ""
	list := []map[string]any{}
	for _, r := range all {
		out := map[string]any{}
		for k, v := range r.raw {
			out[k] = v
		}
		native := r.Kind == "image" && pl.Rules.SlotFor(r.ID, nil) == "image"
		isIdeo := native && ideo
		// finishing passes that make sense: Viggle takes can't be 二采'd, native 8-16 MP stills need nothing,
		// Ideogram has no canvas pass but its 1-4 MP stills can still be upscaled
		switch {
		case isIdeo || r.NoRefine():
			out["finish"] = []string{"none", "upscale"}
		case native:
			out["finish"] = []string{"none"}
		default:
			out["finish"] = []string{"none", "refine", "upscale", "both"}
		}
		table, _ := pl.mpTable(r)
		out["mp"] = table
		out["lift"] = r.Lift && lift
		out["max_side"] = nil
		if native {
			if isIdeo {
				out["max_side"] = IdeogramMaxSide
			} else {
				out["max_side"] = H3ImageMaxSide
			}
		}
		out["family"] = "h3"
		if isIdeo {
			out["family"] = "ideogram"
			if g, ok := ideogramGuides[r.ID]; ok {
				out["guide"] = g
			}
		}
		if r.Kind == "image" {
			out["aspects"] = ImageAspects
		} else {
			out["aspects"] = VideoAspects
		}
		list = append(list, out)
	}
	return map[string]any{"recipes": list, "aspects": VideoAspects, "control_modes": controlModes,
		"has_controlnet": pl.Rules.ControlNetFile() != "", "dials": pl.Dials(), "video_mp": mp.Video, "video_short": videoShort,
		"image_mp": mp.Image, "sound_label": soundLabel}
}
