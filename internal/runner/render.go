package runner

import (
	"bufio"
	"bytes"
	"context"
	_ "embed"
	"encoding/json"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/moyuwangzi/tela-workbench/internal/apperr"
	"github.com/moyuwangzi/tela-workbench/internal/config"
	"github.com/moyuwangzi/tela-workbench/internal/engine"
	"github.com/moyuwangzi/tela-workbench/internal/llm"
	"github.com/moyuwangzi/tela-workbench/internal/media"
	"github.com/moyuwangzi/tela-workbench/internal/model"
	"github.com/moyuwangzi/tela-workbench/internal/recipes"
	"github.com/moyuwangzi/tela-workbench/internal/tela"
)

// upscalePy runs ESRGAN-style upscale models (spandrel + PyTorch); written out by upscaleScript.
//
//go:embed upscale.py
var upscalePy []byte

func roundTrip(m map[string]any) map[string]any {
	b, _ := json.Marshal(m)
	var out map[string]any
	json.Unmarshal(b, &out)
	return out
}

// replace runs fn with the take moved aside to <stem><suffix>.mp4 and writes its result to the take's name.
func replace(out, suffix string, fn func(src string) error) error {
	tmp := strings.TrimSuffix(out, filepath.Ext(out)) + suffix + ".mp4"
	if err := os.Rename(out, tmp); err != nil {
		return err
	}
	defer os.Remove(tmp)
	return fn(tmp)
}

func (r *Runner) render(ctx context.Context, j *model.Job) error {
	if j.Params.Str("upscale_src") != "" {
		r.stage(j, "停掉引擎，腾出内存")
		r.stopForUpscale()
		return r.upscale(ctx, j)
	}
	if prep := r.prepare(j.Origin); prep != nil {
		if err := prep(llm.WithEffort(ctx, j.Params.Str("effort")), j); err != nil { // director: write the prompt / pick the previous shot's last frame
			return err
		}
	}
	// the slots may hold different models: restart the engine for another LoRA, or let the request itself
	// switch the checkpoint (then the first ≈1 min is tela loading weights)
	slot := r.Rules.SlotFor(j.Recipe, j.Params.Inputs())
	j.Slot = model.OptStr(slot)
	switching, swapLoras, err := r.ensure(ctx, j, slot)
	if err != nil {
		return err
	}
	pair := r.Rules.PairOf(slot, nil) // the LoRAs live in the engine, not in the request: keep them on the job
	j.Loras = []model.Lora{}
	if pair.Lora != "" && pair.Lora != "none" {
		j.Loras = append(j.Loras, model.Lora{File: pair.Lora, Strength: 1.0})
	}
	for _, st := range pair.Styles {
		j.Loras = append(j.Loras, model.Lora{File: st.File, Strength: st.Strength})
	}
	r.stage(j, "准备素材")
	payload, err := r.Planner.Payload(j)
	if err != nil {
		return err
	}
	if len(swapLoras) > 0 { // this request's LoRAs, in place of the engine's (no restart)
		opts, _ := payload["options"].([]string)
		payload["options"] = append(swapLoras, opts...)
	}
	j.TelaRequest = roundTrip(payload)
	r.save(j)
	out := filepath.Join(r.Cfg.Outputs, j.ID+".mp4")
	if j.Kind == "image" {
		out = filepath.Join(r.Cfg.Outputs, j.ID+".png")
	}

	var res map[string]any
	if j.Kind == "image" {
		if switching {
			r.stage(j, "换模型并出图（约 1 分钟）")
		} else {
			r.stage(j, "出图中")
		}
		var preview func(tela.ImagePreview)
		if engine.TelaAtLeast(r.telaVersion(), engine.TelaImagePreview) {
			live := r.LivePath(j.ID)
			defer func() { os.Remove(live); j.Live = 0 }()
			preview = func(p tela.ImagePreview) { // tela sends the picture so far after each step
				j.Stage = "出图中"
				if p.Steps > 0 {
					j.Progress = math.Round(float64(p.Step)/float64(p.Steps)*1000) / 10
				}
				if os.WriteFile(live+".part", p.PNG, 0o644) == nil && os.Rename(live+".part", live) == nil {
					j.Live = float64(time.Now().UnixMilli()) / 1000
				}
				r.save(j)
			}
		}
		res, err = r.Tela.GenerateImage(ctx, payload, out, preview)
		if err != nil {
			return err
		}
	} else {
		r.stage(j, "渲染中")
		live := r.LivePath(j.ID)
		var liveAt time.Time
		defer func() { os.Remove(live); j.Live = 0 }()
		progress := func(pct float64, info map[string]any) {
			j.Progress = math.Round(pct*10) / 10
			// tela's live preview (0.5.26): fetched every few seconds while it has one, for the page to show
			if info["preview_available"] == true && time.Since(liveAt) >= livePreviewEvery {
				liveAt = time.Now()
				vid, _ := info["id"].(string)
				pctx, cancel := context.WithTimeout(ctx, 10*time.Second)
				if vid != "" && r.Tela.Preview(pctx, vid, live) == nil {
					j.Live = float64(liveAt.UnixMilli()) / 1000
				}
				cancel()
			}
			switch {
			case info["status"] == "queued":
				j.Stage = "等待引擎"
			case switching && pct <= 0:
				j.Stage = "换模型（约 1 分钟）"
			default:
				j.Stage = "渲染中"
			}
			r.save(j)
		}
		if engine.TelaAtLeast(r.telaVersion(), engine.TelaLivePreview) {
			// tela makes live previews only when asked: its small TAEH3 decoder when it has one (vae/ or
			// vae_approx/), otherwise a rough linear one
			payload["preview"] = "on"
		}
		res, err = r.Tela.GenerateVideo(ctx, payload, out, progress, nil)
		if err != nil {
			return err
		}
		rec := recipes.ByID(j.Recipe)
		switch {
		case j.Params.Bool("extend_ref") || rec != nil && rec.Extend:
			r.stage(j, "接上原视频")
			if err := r.extendFinish(j, out); err != nil {
				return err
			}
		case rec != nil && rec.Dub:
			r.stage(j, "把新声音放回原视频")
			if err := r.dubFinish(j, out); err != nil {
				return err
			}
		}
		canvas := j.Params.Str("canvas_ref")
		if keep := j.Params.Int("canvas_frames", 0); canvas != "" && keep > 0 {
			// the canvas was padded: back to the take's own length
			if err := replace(out, "_long", func(src string) error { return r.Media.Trim(src, 0, keep, out, false) }); err != nil {
				return err
			}
		}
		if canvas != "" { // a refine pass renders silently: put the original sound back
			src, err := r.Planner.Refs.Resolve(canvas)
			if err != nil {
				return err
			}
			info, err := r.Media.Probe(src)
			if err != nil {
				return err
			}
			if info.HasAudio {
				if err := replace(out, "_v", func(tmp string) error { return r.Media.CopyAudio(tmp, src, out) }); err != nil {
					return err
				}
			}
		}
	}
	j.TelaResponse = map[string]any{}
	for k, v := range res {
		if k != "data" {
			j.TelaResponse[k] = v
		}
	}
	j.Output = filepath.Base(out)
	return nil
}

// extendFinish: tela returns the locked 1.6 s of the old clip followed by the new part. A director shot keeps
// only the new part (it plays right after the previous shot); 续拍 joins the whole original in front.
func (r *Runner) extendFinish(j *model.Job, out string) error {
	return replace(out, "_full", func(full string) error {
		info, err := r.Media.Probe(full)
		if err != nil {
			return err
		}
		if j.Params.Bool("extend_ref") { // director 「无缝续拍」
			return r.Media.Cut(full, float64(recipes.ExtendAnchor)/media.FPS, info.Duration, out)
		}
		src, err := r.Planner.Refs.Resolve(firstInput(j, "video"))
		if err != nil {
			return err
		}
		start := j.Params.Num("extend_from", 0)
		if start <= 0.05 {
			return os.Rename(full, out)
		}
		// the original up to where the locked part starts, then tela's clip as it is
		head := filepath.Join(r.Cfg.Derived, j.ID+"_head.mp4")
		defer os.Remove(head)
		if err := r.Media.Cut(src, 0, start, head); err != nil {
			return err
		}
		return r.Media.Assemble([]string{head, full}, out, info.Width, info.Height, "", 0.3, 0)
	})
}

func firstInput(j *model.Job, slot string) string {
	if list := j.Params.Inputs()[slot]; len(list) > 0 {
		return list[0]
	}
	return ""
}

// dubFinish puts tela's new soundtrack under the untouched picture (an .mp4 source is not re-encoded at all).
func (r *Runner) dubFinish(j *model.Job, out string) error {
	src, err := r.Planner.Refs.Resolve(firstInput(j, "video"))
	if err != nil {
		return err
	}
	info, err := r.Media.Probe(src)
	if err != nil {
		return err
	}
	start := math.Max(0, j.Params.Num("video_start", 0))
	return replace(out, "_dub", func(dubbed string) error {
		part := src
		if start > 0.01 || info.Duration-start > recipes.MaxSeconds+0.01 || strings.ToLower(filepath.Ext(src)) != ".mp4" {
			part = filepath.Join(r.Cfg.Derived, j.ID+"_part.mp4")
			defer os.Remove(part)
			if err := r.Media.Cut(src, start, math.Min(info.Duration, start+recipes.MaxSeconds), part); err != nil {
				return err
			}
		}
		return r.Media.CopyAudio(part, dubbed, out)
	})
}

// ------------------------------------------------------------------ 模型放大

func (r *Runner) upscale(ctx context.Context, j *model.Job) error {
	p := j.Params
	src, err := r.Planner.Refs.Resolve(p.Str("upscale_src"))
	if err != nil {
		return err
	}
	out := filepath.Join(r.Cfg.Outputs, j.ID+".mp4")
	if j.Kind == "image" {
		out = filepath.Join(r.Cfg.Outputs, j.ID+".png")
	}
	name := p.Str("upscale_model")
	scale := p.Num("upscale_scale", 2.0)
	if name == media.RefVSR {
		return r.refvsrUpscale(ctx, j, src, out)
	}
	if media.IsTela(name) {
		return r.telaUpscale(ctx, j, media.TelaSpec(name, scale), name, src, out)
	}
	r.stage(j, "放大中")
	py := r.Cfg.UpscalePython
	if py == "" {
		py = "python3"
	}
	script, err := r.upscaleScript()
	if err != nil {
		return err
	}
	cmd := config.Pinned(r.Cfg.CPUs, []string{py, script,
		r.upscaleModel(name), src, out, "--scale", media.G(scale)})
	c := exec.CommandContext(ctx, cmd[0], cmd[1:]...)
	c.Env = config.ChildEnv(r.Cfg.CPUs)
	var stderr strings.Builder
	c.Stderr = &stderr
	stdout, err := c.StdoutPipe()
	if err != nil {
		return err
	}
	if err := c.Start(); err != nil {
		return apperr.User("放大失败：%v", err)
	}
	result := map[string]any{}
	sc := bufio.NewScanner(stdout)
	for sc.Scan() {
		var msg map[string]any
		if json.Unmarshal(sc.Bytes(), &msg) != nil {
			continue
		}
		if pct, ok := msg["progress"].(float64); ok {
			j.Progress = pct
			r.save(j)
		} else {
			result = msg
		}
	}
	werr := c.Wait()
	if ctx.Err() != nil {
		os.Remove(out)
		return context.Cause(ctx)
	}
	if _, done := result["done"]; werr != nil || !done {
		os.Remove(out)
		why, _ := result["error"].(string)
		if why == "" {
			why = lastLine(stderr.String())
			if why == "没有日志" {
				why = "未知错误"
			}
		}
		return apperr.User("放大失败：%s", why)
	}
	j.TelaRequest = map[string]any{"upscale_model": name, "scale": scale, "source": p.Str("upscale_src")}
	j.Output = filepath.Base(out)
	return nil
}

// upscaleScript writes the embedded upscale.py (ESRGAN-style models, run by WORKBENCH_PYTHON) to var/tmp.
func (r *Runner) upscaleScript() (string, error) {
	p := filepath.Join(r.Cfg.Tmp, "upscale.py")
	if b, err := os.ReadFile(p); err == nil && bytes.Equal(b, upscalePy) {
		return p, nil
	}
	if err := os.WriteFile(p+".part", upscalePy, 0o644); err != nil {
		return "", err
	}
	return p, os.Rename(p+".part", p)
}

// telaUpscale runs tela's own upscalers (SeedVR2 / RelayVSR); keeps fps and audio.
func (r *Runner) telaUpscale(ctx context.Context, j *model.Job, alias, name, src, out string) error {
	r.stage(j, "放大中（"+media.Upscalers{Models: r.Cfg.ModelDirs()}.Info(name).Label+"）")
	if err := r.runTela(ctx, out, "-i", src, "--upscaler", alias, "-o", out); err != nil {
		return err
	}
	j.TelaRequest = map[string]any{"upscaler": alias, "source": j.Params.Str("upscale_src")}
	j.Output = filepath.Base(out)
	return nil
}

// refvsrPrompt describes the take when it has no prompt of its own (an imported video).
const refvsrPrompt = "A sharp, detailed, high-quality video."

// refvsrUpscale takes a video 2× with TaoMate-RefVSR: the Ref2VA model with its LoRA, its latent upsampler
// on the take as the canvas, the take's prompt and reference pictures. tela keeps the frames and the sound.
func (r *Runner) refvsrUpscale(ctx context.Context, j *model.Job, src, out string) error {
	r.stage(j, "放大中（TaoMate-RefVSR）")
	dirs := r.Cfg.ModelDirs()
	adapter, upsampler := media.Upscalers{Models: dirs}.RefVSRFiles()
	if adapter == "" || upsampler == "" {
		return apperr.User("放大失败：没有找到 TaoMate-RefVSR 的模型，到体检页下载")
	}
	ck := r.refvsrCheckpoint()
	prompt := strings.TrimSpace(j.Params.Str("prompt"))
	if prompt == "" {
		prompt = refvsrPrompt
	}
	args := []string{"--checkpoint", ck, "--lora", adapter + ":1.0", "--latent-upscaler", upsampler + ":x2",
		"--spark", "on", "--canvas", src}
	refs := r.refvsrRefs(j)
	for _, ref := range refs {
		args = append(args, "--ref", ref)
	}
	args = append(args, "--prompt", prompt, "-o", out)
	if err := r.runTela(ctx, out, args...); err != nil {
		return err
	}
	j.TelaRequest = map[string]any{"upscaler": "refvsr", "checkpoint": filepath.Base(ck), "refs": len(refs),
		"source": j.Params.Str("upscale_src")}
	j.Output = filepath.Base(out)
	return nil
}

// refvsrCheckpoint is the Ref2VA model RefVSR's LoRA was trained on: the official one when it is here, else
// the one in the Ref2VA slot (full path: it may be in the ComfyUI folder).
func (r *Runner) refvsrCheckpoint() string {
	dirs := r.Cfg.ModelDirs()
	if m := dirs.Glob("diffusion_models", "minimax_h3_ref2va*.safetensors"); len(m) > 0 {
		return m[0]
	}
	ck := r.Rules.PairOf("ref2va", nil).Checkpoint
	if p := dirs.Find("diffusion_models", ck); p != "" {
		return p
	}
	return dirs.Ref("diffusion_models", ck)
}

// refvsrRefs are the take's own reference pictures (at most 3), which RefVSR uses for detail.
func (r *Runner) refvsrRefs(j *model.Job) []string {
	var out []string
	var keys []string
	in := j.Params.Inputs()
	for k := range in {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		for _, ref := range in[k] {
			p, err := r.Planner.Refs.Resolve(ref)
			ext := strings.ToLower(filepath.Ext(p))
			if err != nil || ext != ".png" && ext != ".jpg" && ext != ".jpeg" && ext != ".webp" {
				continue
			}
			if out = append(out, p); len(out) == 3 {
				return out
			}
		}
	}
	return out
}

// runTela runs one `tela render` with args until it has written out; the error is tela's last useful line.
func (r *Runner) runTela(ctx context.Context, out string, args ...string) error {
	if why := r.Cfg.TelaProblem(); why != "" {
		return apperr.User("放大失败：%s", why)
	}
	cmd := config.Pinned(r.Cfg.CPUs, r.Cfg.TelaCommand(append([]string{"render"}, args...)...))
	c := exec.CommandContext(ctx, cmd[0], cmd[1:]...)
	c.Env = append(config.ChildEnv(r.Cfg.CPUs), r.Cfg.TelaVars()...)
	pipe, err := c.StdoutPipe()
	if err != nil {
		return err
	}
	c.Stderr = c.Stdout
	if err := c.Start(); err != nil {
		return apperr.User("放大失败：%v", err)
	}
	var tail []string
	sc := bufio.NewScanner(pipe)
	sc.Buffer(make([]byte, 64<<10), 1<<20)
	for sc.Scan() {
		if line := strings.TrimSpace(sc.Text()); line != "" {
			tail = append(tail, line)
			if len(tail) > 20 {
				tail = tail[1:]
			}
		}
	}
	werr := c.Wait()
	if ctx.Err() != nil {
		os.Remove(out)
		return context.Cause(ctx)
	}
	if _, serr := os.Stat(out); werr != nil || serr != nil {
		msg := ""
		for i := len(tail) - 1; i >= 0; i-- {
			l := strings.ToLower(tail[i])
			if strings.Contains(l, "error") || strings.Contains(l, "not found") {
				msg = tail[i]
				break
			}
		}
		if msg == "" && len(tail) > 0 {
			msg = tail[len(tail)-1]
		}
		return apperr.User("放大失败：%s", msg)
	}
	return nil
}

// upscaleModel is the full path of an upscale_models/ file, in whichever model folder has it.
func (r *Runner) upscaleModel(name string) string {
	if p := r.Cfg.ModelDirs().Find("upscale_models", name); p != "" {
		return p
	}
	return filepath.Join(r.Cfg.Models, "upscale_models", name)
}

// livePreviewEvery is how often a running render's live preview is fetched from tela.
const livePreviewEvery = 4 * time.Second

// LivePath is where a running render's live preview is kept (removed when the render ends).
func (r *Runner) LivePath(jobID string) string {
	return filepath.Join(r.Cfg.Derived, "live_"+jobID+".png")
}
