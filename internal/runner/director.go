package runner

import (
	"context"
	"path/filepath"
	"strings"

	"github.com/moyuwangzi/tela-workbench/internal/apperr"
	"github.com/moyuwangzi/tela-workbench/internal/director"
	"github.com/moyuwangzi/tela-workbench/internal/media"
	"github.com/moyuwangzi/tela-workbench/internal/model"
	"github.com/moyuwangzi/tela-workbench/internal/recipes"
)

// prepare is what runs right before a job of some origin renders.
func (r *Runner) prepare(origin string) func(context.Context, *model.Job) error {
	switch origin {
	case "director":
		return r.prepareShot
	case "frame_edit":
		return r.prepareFrameEdit
	case "keyframe":
		return r.prepareKeyframe
	case "shot_dub":
		return r.prepareShotDub
	}
	return nil
}

func (r *Runner) needPrompts() error {
	if r.Prompts == nil {
		return apperr.Upstream("写提示词的 AI 没有接上")
	}
	return nil
}

// prepareShot chains a storyboard shot from the previous one and writes its prompt if it has none.
func (r *Runner) prepareShot(ctx context.Context, j *model.Job) error {
	doc, err := r.Director.Load(string(j.Project))
	if err != nil {
		return err
	}
	idx, err := director.ShotIndex(doc, string(j.Shot))
	if err != nil {
		return err
	}
	shot := &doc.Shots[idx]
	var prev *model.Shot
	if idx > 0 {
		prev = &doc.Shots[idx-1]
	}
	chained := (shot.Link == "chain" || shot.Link == "extend") && prev != nil
	extend := chained && shot.Link == "extend"
	p := j.Params
	frame := ""
	if chained {
		take, err := r.Director.CurrentTake(doc.ID, prev)
		if err != nil {
			return err
		}
		if take == nil {
			what := "接上一镜"
			if extend {
				what = "无缝续拍"
			}
			return apperr.User("「%s」需要上一镜先有成片：先渲染上一个镜头", what)
		}
		frame = filepath.Join(r.Cfg.Derived, j.ID+"_first.png")
		r.stage(j, "取上一镜的结尾")
		src := filepath.Join(r.Cfg.Outputs, take.Output)
		if err := r.Media.LastFrame(src, frame); err != nil {
			return err
		}
		// a reference voice without a picture (library.VoicePicture): the frame goes as the reference too
		if in := p.Inputs(); j.Recipe == "ref" && len(in["refs"]) == 0 && len(in["audios"]) > 0 {
			in["refs"] = []string{"d:" + filepath.Base(frame)}
			p.SetInputs(in)
		}
		switch {
		case extend: // lock the end of the previous take; the new take keeps only what comes after it
			tail := filepath.Join(r.Cfg.Derived, j.ID+"_tail.mp4")
			if _, err := r.Media.TailClip(src, recipes.ExtendAnchor, tail); err != nil {
				return err
			}
			p["extend_ref"] = "d:" + filepath.Base(tail)
		case j.Recipe == "i2v" || j.Recipe == "fl2v": // a last keyframe stays as it is
			in := p.Inputs()
			in["first"] = []string{"d:" + filepath.Base(frame)}
			p.SetInputs(in)
		default:
			p["first_frame_ref"] = "d:" + filepath.Base(frame)
		}
		p["chained_from"] = take.ID
	}
	if strings.TrimSpace(p.Str("prompt")) == "" {
		if err := r.needPrompts(); err != nil {
			return err
		}
		r.stage(j, "AI 写 prompt")
		prompt, err := r.Prompts.ShotPrompt(ctx, doc, shot, prev, chained, frame, extend)
		if err != nil {
			return err
		}
		if prompt == "" {
			return apperr.Upstream("AI 没写出这个镜头的 prompt")
		}
		p["prompt"], p["prompt_auto"] = prompt, true
	}
	r.save(j)
	return nil
}

// frameEditDenoise: H3-Image's compressed 6-step schedule barely changes anything below ≈0.85 (a black shirt
// stays black at 0.85 and turns red at 0.90), so its strengths sit much higher than a video model's.
var frameEditDenoise = map[string]map[string]float64{
	"native": {"light": 0.85, "medium": 0.9, "strong": 0.95},
	"video":  {"light": 0.45, "medium": 0.6, "strong": 0.75},
}

// prepareFrameEdit runs before an 「AI 改首帧」 image job: grab the frame, size the canvas, write the prompt.
func (r *Runner) prepareFrameEdit(ctx context.Context, j *model.Job) error {
	p := j.Params
	src, err := r.Planner.Refs.Resolve(p.Str("frame_src"))
	if err != nil {
		return err
	}
	frame := filepath.Join(r.Cfg.Derived, j.ID+"_frame.png")
	r.stage(j, "截取首帧")
	if err := r.Media.FrameAt(src, p.Num("frame_at", 0), frame); err != nil {
		return err
	}
	native := r.Rules.SlotFor("image", nil) == "image"
	ideo := native && r.Planner.Ideogram()
	if ideo { // Ideogram edits from a reference and pastes the untouched pixels back (--snapback)
		p.SetInputs(map[string][]string{"refs": {"d:" + filepath.Base(frame)}})
	} else {
		info, err := r.Media.Probe(frame)
		if err != nil {
			return err
		}
		w, h := media.SizeFor(float64(info.Width), float64(info.Height), 1.0, 0)
		p["size_override"], p["canvas_ref"] = itoa(w)+"x"+itoa(h), "d:"+filepath.Base(frame)
		table := frameEditDenoise["video"]
		if native {
			table = frameEditDenoise["native"]
		}
		d, ok := table[p.Str("strength")]
		if !ok {
			d = table["medium"]
		}
		p["denoise"] = d
	}
	if strings.TrimSpace(p.Str("prompt")) == "" {
		if err := r.needPrompts(); err != nil {
			return err
		}
		r.stage(j, "AI 写改图提示词")
		prompt, err := r.Prompts.FrameEditPrompt(ctx, p.Str("idea"), frame, ideo)
		if err != nil {
			return err
		}
		if prompt == "" {
			return apperr.Upstream("AI 没写出改图提示词")
		}
		p["prompt"], p["prompt_auto"] = prompt, true
	}
	r.save(j)
	return nil
}

// prepareKeyframe writes the prompt of a picture drawn as a shot's keyframe.
func (r *Runner) prepareKeyframe(ctx context.Context, j *model.Job) error {
	p := j.Params
	if strings.TrimSpace(p.Str("prompt")) != "" {
		return nil
	}
	if err := r.needPrompts(); err != nil {
		return err
	}
	r.stage(j, "AI 写关键帧提示词")
	prompt, err := r.Prompts.KeyframePrompt(ctx, p.Str("idea"), p.Inputs(), p.Str("aspect"))
	if err != nil {
		return err
	}
	if prompt == "" {
		return apperr.Upstream("AI 没写出关键帧的提示词")
	}
	p["prompt"], p["prompt_auto"] = prompt, true
	r.save(j)
	return nil
}

// prepareShotDub writes the prompt of a director 重新配音 from the idea and the take's picture.
func (r *Runner) prepareShotDub(ctx context.Context, j *model.Job) error {
	p := j.Params
	if strings.TrimSpace(p.Str("prompt")) != "" {
		return nil
	}
	if err := r.needPrompts(); err != nil {
		return err
	}
	r.stage(j, "AI 写配音提示词")
	prompt, err := r.Prompts.DubPrompt(ctx, p.Str("idea"), p.Inputs())
	if err != nil {
		return err
	}
	if prompt == "" {
		return apperr.Upstream("AI 没写出配音的提示词")
	}
	p["prompt"], p["prompt_auto"] = prompt, true
	r.save(j)
	return nil
}

func itoa(n int) string { return media.G(float64(n)) }

// film joins the current take of every shot, with the film's music under it.
func (r *Runner) film(ctx context.Context, j *model.Job, out string) error {
	doc, err := r.Director.Load(string(j.Project))
	if err != nil {
		return err
	}
	var clips, missing []string
	for i := range doc.Shots {
		take, err := r.Director.CurrentTake(doc.ID, &doc.Shots[i])
		if err != nil {
			return err
		}
		if take == nil {
			missing = append(missing, "第 "+itoa(i+1)+" 镜")
		} else {
			clips = append(clips, filepath.Join(r.Cfg.Outputs, take.Output))
		}
	}
	if len(missing) > 0 {
		return apperr.User("这些镜头还没有成片：%s", strings.Join(missing, "、"))
	}
	if len(clips) == 0 {
		return apperr.User("还没有镜头")
	}
	music := ""
	for _, c := range doc.Cards {
		if c.ID == string(doc.Music.Card) && c.ID != "" {
			if music, err = r.Planner.Refs.Resolve(c.Src); err != nil {
				return err
			}
			break
		}
	}
	first, err := r.Media.Probe(clips[0])
	if err != nil {
		return err
	}
	if err := r.Media.Assemble(clips, out, first.Width, first.Height, music, doc.Music.Volume, 0); err != nil {
		return err
	}
	names := make([]any, len(clips))
	for i, c := range clips {
		names[i] = filepath.Base(c)
	}
	j.Params["clips"] = names
	return nil
}
