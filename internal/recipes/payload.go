package recipes

import (
	"crypto/rand"
	"encoding/binary"
	"fmt"
	"math"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/moyuwangzi/tela-workbench/internal/apperr"
	"github.com/moyuwangzi/tela-workbench/internal/engine"
	"github.com/moyuwangzi/tela-workbench/internal/media"
	"github.com/moyuwangzi/tela-workbench/internal/model"
)

// Repr formats a float like Python's repr() ("1.0", "0.29").
func Repr(f float64) string {
	a := math.Abs(f)
	switch {
	case f == math.Trunc(f) && a < 1e16:
		return strconv.FormatFloat(f, 'f', 1, 64)
	case a >= 1e-4 && a < 1e16:
		return strconv.FormatFloat(f, 'f', -1, 64)
	}
	return strconv.FormatFloat(f, 'e', -1, 64)
}

// round2 is Python's round(x, 2): correctly rounded, ties to even on the exact value.
func round2(x float64) float64 {
	f, _ := strconv.ParseFloat(strconv.FormatFloat(x, 'f', 2, 64), 64)
	return f
}

func f2(x float64) string { return strconv.FormatFloat(x, 'f', 2, 64) }

// seed always sends a concrete seed, so every take can be reproduced from its record.
func seed(v any) int64 {
	n := int64(-1)
	switch x := v.(type) {
	case float64:
		n = int64(x)
	case string:
		if i, err := strconv.ParseInt(strings.TrimSpace(x), 10, 64); err == nil {
			n = i
		}
	}
	if n >= 0 {
		return n
	}
	var b [8]byte
	rand.Read(b[:])
	return int64(binary.LittleEndian.Uint64(b[:]) % (1 << 31))
}

// h3ImageRefSize is tela's ":<n>mp" for a MiniMax-H3-Image reference, matching ComfyUI's
// MiniMaxH3ImageConditioning: keep the aspect, put the short edge inside 1024-2048.
func (pl Planner) h3ImageRefSize(path string) (string, error) {
	info, err := pl.Media.Probe(path)
	if err != nil {
		return "", err
	}
	w, h := float64(info.Width), float64(info.Height)
	short := math.Min(w, h)
	scale := math.Min(math.Max(short, 1024), 2048) / short
	return ":" + f2(w*h*scale*scale/1e6) + "mp", nil
}

// Payload builds the tela request for a job. It may write derived files (a trimmed guide video, a padded
// clip) and records what later steps need in the job's params (extend_from, canvas_frames).
func (pl Planner) Payload(j *model.Job) (map[string]any, error) {
	p := j.Params
	plan, err := pl.Plan(j.Recipe, p)
	if err != nil {
		return nil, err
	}
	r := plan.Recipe
	prof := pl.Rules.ProfileOf(pl.Rules.SlotFor(j.Recipe, p.Inputs()), nil)
	derived := func(suffix string) string { return filepath.Join(pl.Refs.Derived, j.ID+suffix) }

	cfg := prof.CFG
	if v, ok := p["cfg"]; ok && v != nil && v != "" {
		cfg = model.ToFloat(v, prof.CFG)
	}
	body := map[string]any{
		"prompt": p.Str("prompt"),
		// the engine may hold other weights (same LoRA): naming the checkpoint makes tela switch to it
		"model": prof.Checkpoint,
		"size":  fmt.Sprintf("%dx%d", plan.Width, plan.Height),
		"seed":  seed(p["seed"]),
		"cfg":   cfg,
	}
	if strings.Contains(prof.Checkpoint, "/") {
		// tela serve finds "model" at the top of diffusion_models/ only; a checkpoint in a subfolder was given
		// by path when the engine started, so the loaded weights are the ones
		delete(body, "model")
	}
	userSteps := p.Int("steps", 0)
	if userSteps != 0 || !prof.Auto { // H3-Image: leave the schedule to tela unless steps are forced
		if userSteps != 0 {
			body["steps"] = userSteps
		} else {
			body["steps"] = prof.Sampling.Steps
		}
	}
	if prof.Sampler != "" {
		body["sampler"] = prof.Sampler
	}
	opts := []string{}
	ideo := engine.IsIdeogram(prof.Checkpoint)
	if ideo {
		body["cfg"] = 1.0 // Ideogram 4.6 is CFG-free: cfg > 1 and a negative prompt are refused outright
	} else if neg := p.Str("negative"); neg != "" {
		opts = append(opts, "prompt-neg="+neg)
	} else if cfg > 1 { // tela refuses CFG above 1 without one
		opts = append(opts, "prompt-neg="+DefaultNegative)
	}
	// 高级设置: another sampler or timestep shift. Not for models tela samples its own way.
	tunable := !ideo && !prof.Auto && r.Remake == ""
	shift := prof.Shift
	if r.Kind == "image" && prof.Still != "" {
		shift = prof.Still
	}
	userShift := p.Num("shift", 0)
	if tunable {
		if s := p.Str("sampler"); s != "" {
			body["sampler"] = s
		}
		if userShift > 0 {
			shift = media.G(userShift) + "/3"
		}
	} else {
		userShift = 0
	}
	if shift != "" {
		opts = append(opts, "shift="+shift)
	}
	if prof.Knots != "" && userSteps == 0 && userShift == 0 {
		// tela drops knots whenever "steps" is sent too (it rebuilds the schedule from steps + shift), so a
		// distilled model's own sigma curve only applies when steps is left out
		opts = append(opts, "knots="+prof.Knots)
		delete(body, "steps")
	}
	opts = append(opts, pl.sparkOptions(r, plan, p, ideo)...)
	sound := p.Str("sound")
	if sound == "" {
		sound = "generate"
	}
	if r.Kind == "video" {
		body["frames"] = plan.Frames
		if sound == "keep" {
			body["audio"] = "forced"
		} else {
			body["audio"] = sound
		}
	}
	mats := plan.Materials
	images := func() []string {
		var out []string
		for _, m := range mats {
			if m.Kind == "image" {
				out = append(out, m.Path)
			}
		}
		return out
	}
	var refList []string
	switch {
	case r.Dub:
		// tela --dub keeps the picture and writes sound for whole 17k+5 blocks: hand it the part padded to one
		// (the sound is put back onto the untouched video afterwards)
		clip := derived("_dub.mp4")
		if err := pl.Media.PadClip(plan.video(r).Path, plan.VideoStart, plan.ClipSeconds, plan.Frames, clip); err != nil {
			return nil, err
		}
		opts = append(opts, "dub="+clip)
		body["audio"] = "generate"
		delete(body, "size") // both come from the video
		delete(body, "frames")
	case r.Extend:
		// the clip goes in as --extend below, never as a reference
	case r.Control:
		trimmed := derived("_guide.mp4")
		if err := pl.Media.Trim(plan.video(r).Path, plan.VideoStart, plan.Frames, trimmed, false); err != nil {
			return nil, err
		}
		ctl := trimmed
		mode := p.Str("control_mode")
		if mode == "" || mode == "canny" {
			ctl = derived("_edges.mp4")
			if err := pl.Media.Edges(trimmed, ctl); err != nil {
				return nil, err
			}
		}
		cs, ok := controlStrength[p.Str("control_strength")]
		if !ok {
			cs = controlStrength["medium"]
		}
		cn := pl.Rules.ControlNetFile()
		if cn == "" {
			return nil, apperr.User("model_patches 里没有 ControlNet 模型（%s）", controlNetName)
		}
		cn = pl.Rules.Models.Ref("model_patches", cn)
		opts = append(opts, fmt.Sprintf("controlnet=%s:%s:0:%s", cn, media.G(cs[0]), media.G(cs[1])), "control="+ctl)
		refList = images()
		if sound == "keep" {
			body["audio"] = "generate"
		}
	case j.Recipe == "i2v" || j.Recipe == "fl2v":
		for _, m := range mats {
			if m.Slot == "first" {
				body["first_frame"] = m.Path
				break
			}
		}
		for _, m := range mats {
			if m.Slot == "last" {
				body["last_frame"] = m.Path
				break
			}
		}
	case r.GuideVideo:
		trimmed := derived("_guide.mp4")
		if err := pl.Media.Trim(plan.video(r).Path, plan.VideoStart, plan.Frames, trimmed, false); err != nil {
			return nil, err
		}
		if sound == "keep" && !plan.GuideHasAudio {
			if r.Remake != "" {
				body["audio"] = "none"
			} else {
				body["audio"] = "generate"
			}
		}
		if r.Remake != "" {
			// Viggle Remake: the guide first (at half the output pixels: ≈27 % faster, same look), then the
			// character pictures unpinned, then a pinned first frame
			guideMP := round2(float64(plan.Width*plan.Height) / 2e6)
			refList = append(refList, trimmed+":"+Repr(guideMP)+"mp")
			var pins []string
			pinned := false
			for _, m := range mats {
				if m.Kind != "image" {
					continue
				}
				refList = append(refList, m.Path)
				if m.Slot == "pin" {
					pins, pinned = append(pins, "0"), true
				} else {
					pins = append(pins, "none")
				}
			}
			if pinned {
				body["pins"] = strings.Join(pins, ",")
				body["keyframe_until"] = 0.9 // hold the pin on the coarse steps, release for smooth motion
			}
			body["remake"] = true
		} else {
			refList = append(images(), trimmed)
		}
	default:
		for _, m := range mats {
			if r.ID == "inpaint" && m.Slot == "source" { // the canvas under the mask (editOptions), not a reference
				continue
			}
			ref := m.Path
			if prof.Auto && m.Kind == "image" { // native H3-Image: references enter the VAE at 1024-2048 short edge
				size, err := pl.h3ImageRefSize(m.Path)
				if err != nil {
					return nil, err
				}
				ref += size
			}
			refList = append(refList, ref)
		}
		// director keyframes: the pictures after the cast are pinned to the frames they must show
		if at := model.ToNums(p["pin_at"]); len(at) > 0 {
			body["pins"] = pinList(at, len(images()), plan.Frames)
		}
	}
	if ideo && len(refList) > 0 {
		// --snapback (on by default) pastes the untouched pixels of ref[0] back, which only works when the output
		// has ref[0]'s exact size. 改图 with just the picture and a free frame: let tela size it from the picture
		// and keep the lock. Anything else (several pictures, another frame): turn it off.
		aspect := p.Str("aspect")
		if (r.ID == "imgedit" || p.Bool("frame_src")) && len(refList) == 1 && (aspect == "" || aspect == "auto") && !p.Bool("size_override") {
			delete(body, "size")
		} else if !strings.Contains(prof.Checkpoint, "/") {
			opts = append(opts, "snapback=off")
		} else {
			size := p.Str("size_override")
			if size == "" {
				size = fmt.Sprint(body["size"])
			}
			if refList[0], err = pl.offSize(refList[0], size, derived("_ref.png")); err != nil {
				return nil, err
			}
		}
	}
	// director shots and continuations add an extra first frame on top of references
	if ff := p.Str("first_frame_ref"); ff != "" {
		if _, has := body["first_frame"]; !has {
			path, err := pl.Refs.Resolve(ff)
			if err != nil {
				return nil, err
			}
			body["first_frame"] = path
		}
	}
	if lf := p.Str("last_frame_ref"); lf != "" {
		if _, has := body["last_frame"]; !has {
			path, err := pl.Refs.Resolve(lf)
			if err != nil {
				return nil, err
			}
			body["last_frame"] = path
		}
	}
	if len(refList) > 0 {
		body["refs"] = refList
	}
	// 续拍 (a recipe, or a director shot set to 「无缝续拍」): the clip's end is locked at frame 0
	if r.Extend || p.Bool("extend_ref") {
		var tail string
		if r.Extend {
			tail = derived("_tail.mp4")
			from, err := pl.Media.TailClip(plan.video(r).Path, ExtendAnchor, tail)
			if err != nil {
				return nil, err
			}
			p["extend_from"] = from
		} else {
			tail, err = pl.Refs.Resolve(p.Str("extend_ref"))
			if err != nil {
				return nil, err
			}
		}
		info, err := pl.Media.Probe(tail)
		if err != nil {
			return nil, err
		}
		opt := fmt.Sprintf("extend=%s:%d", tail, ExtendAnchor)
		if body["audio"] == "none" || !info.HasAudio {
			opt += ":no-audio"
		}
		opts = append(opts, opt)
		body["frames"] = plan.TotalFrames
	}
	// composable guidance for undistilled models (only does anything with CFG > 1)
	if body["cfg"].(float64) > 1.0 && r.Kind == "video" {
		if p.Bool("guidance") {
			opts = append(opts, "guidance=zero-star,tcfg")
		}
		if p.Bool("slg") && !r.Control {
			opts = append(opts, "slg=7,8,9")
		}
	}
	if dials, ok := p["dials"].([]any); ok {
		for _, d := range dials {
			m, _ := d.(map[string]any)
			name, _ := m["name"].(string)
			opts = append(opts, fmt.Sprintf("dial=%s:%s", name, media.G(model.ToFloat(m["strength"], 1.0))))
		}
	}
	if plan.Lift && !p.Bool("canvas_ref") {
		// SelfLift split: S1 steps at the base size, lift, S2 steps at 2×; S1+S2 must equal the step count
		// (with a knot curve that's the number of knots minus one)
		curve := false
		for _, o := range opts {
			if strings.HasPrefix(o, "knots=") {
				curve = true
			}
		}
		var n int
		if curve {
			n = len(strings.Split(prof.Knots, ",")) - 1
		} else if s, ok := body["steps"].(int); ok && s != 0 {
			n = s
		} else if prof.Sampling.Steps != 0 {
			n = prof.Sampling.Steps
		} else {
			n = 8
		}
		s2 := 1
		if n >= 6 {
			s2 = liftSplit
		}
		if n-s2 < 2 {
			return nil, apperr.User("步数太少（%d 步），超清至少要 4 步", n)
		}
		opts = append(opts, fmt.Sprintf("latent-upscaler=%s:%d+%d:x2", pl.LiftFile(), n-s2, s2))
	}
	// refine pass: re-render on top of an earlier result
	if canvasRef := p.Str("canvas_ref"); canvasRef != "" {
		canvas, err := pl.Refs.Resolve(canvasRef)
		if err != nil {
			return nil, err
		}
		if frames, ok := body["frames"].(int); ok && r.Kind == "video" && frames > 0 {
			// a take can come out a few frames short of its 17k+5 request (seen on takes rendered elsewhere: 359
			// of 362), and tela refuses a canvas shorter than the render. Hold its last frame up to the length;
			// the extra frames are cut off again after the render (canvas_frames).
			have, err := pl.Media.FrameCount(canvas)
			if err != nil {
				return nil, err
			}
			if have > 0 && have < frames {
				padded := derived("_canvas.mp4")
				info, err := pl.Media.Probe(canvas)
				if err != nil {
					return nil, err
				}
				if err := pl.Media.PadClip(canvas, 0, info.Duration+1, frames, padded); err != nil {
					return nil, err
				}
				p["canvas_frames"] = have
				canvas = padded
			}
		}
		denoise := p.Num("denoise", 0)
		if denoise == 0 {
			denoise = 0.45
		}
		opts = append(opts, "canvas="+canvas, "denoise="+f2(denoise))
		if r.Kind == "video" {
			body["audio"] = "none" // the original soundtrack is copied back afterwards
		}
	}
	opts, err = pl.editOptions(r, plan, p, body, opts)
	if err != nil {
		return nil, err
	}
	opts = pl.speedOptions(r, plan, p, body, opts, ideo)
	if len(opts) > 0 {
		body["options"] = opts
	}
	if so := p.Str("size_override"); so != "" {
		body["size"] = so
	}
	return body, nil
}

// DefaultNegative goes with a CFG above 1 when the user wrote no negative prompt.
const DefaultNegative = "low quality, blurry, distorted, deformed hands, extra limbs, flicker, text, watermark"

// offSize turns snapback off without the option: tela serve (0.6.2) takes a default checkpoint kept in a subfolder
// for an H3 model and refuses Ideogram's options. Snapback only runs when the output is exactly as large as the
// first reference, so a reference of that size goes in 2 px larger.
func (pl Planner) offSize(ref, size, out string) (string, error) {
	info, err := pl.Media.Probe(ref)
	if err != nil {
		return "", err
	}
	w, h := int(info.Width), int(info.Height)
	if size != fmt.Sprintf("%dx%d", w, h) && size != fmt.Sprintf("%dx%d", h, w) { // either way up: EXIF rotation
		return ref, nil
	}
	return out, pl.Media.Grow(ref, 2, out)
}

// pinList is tela's --pins for n reference pictures: at[i] < 0 leaves picture i free, else it is pinned to the
// frame that far in (seconds), kept clear of the first and last frame and of each other.
func pinList(at []float64, n, frames int) string {
	out := make([]string, n)
	used := map[int]bool{}
	for i := range out {
		out[i] = "none"
		if i >= len(at) || at[i] < 0 || frames < 5 {
			continue
		}
		f := min(max(int(math.Round(at[i]*media.FPS)), 1), frames-2)
		for used[f] && f < frames-2 {
			f++
		}
		for used[f] && f > 1 {
			f--
		}
		used[f] = true
		out[i] = strconv.Itoa(f)
	}
	return strings.Join(out, ",")
}
