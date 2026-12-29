// Package jobs is what the web and the runner processes share about jobs: making one, the finishing passes
// (二采 / 模型放大), the view the page gets, removing one with its files, and the record written next to a
// finished take.
//
//	kind "image" / "video": a recipe render (also director shots and refine / upscale passes)
//	kind "film":            director shots joined into one video (ffmpeg only)
package jobs

import (
	"encoding/json"
	"errors"
	"io"
	"math"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/moyuwangzi/tela-workbench/internal/apperr"
	"github.com/moyuwangzi/tela-workbench/internal/engine"
	"github.com/moyuwangzi/tela-workbench/internal/media"
	"github.com/moyuwangzi/tela-workbench/internal/model"
	"github.com/moyuwangzi/tela-workbench/internal/recipes"
	"github.com/moyuwangzi/tela-workbench/internal/refs"
	"github.com/moyuwangzi/tela-workbench/internal/relocate"
	"github.com/moyuwangzi/tela-workbench/internal/store"
	"github.com/moyuwangzi/tela-workbench/internal/textutil"
)

// RefineDenoise is how much a 二采 pass repaints.
var RefineDenoise = map[string]float64{"light": 0.3, "medium": 0.45, "strong": 0.6}

// FinishSteps are the passes a take can have queued after it, in order.
var FinishSteps = []string{"refine", "upscale"}

// passKeys are params of a take that a finishing pass of it must not inherit.
var passKeys = map[string]bool{"canvas_ref": true, "canvas_frames": true, "denoise": true, "size_override": true,
	"chained_from": true, "prompt_auto": true, "upscale_src": true, "upscale_model": true, "after": true,
	"title": true, "frame_src": true, "frame_at": true, "strength": true, "extend_ref": true,
	"extend_frames": true, "extend_keep": true, "dub_ref": true}

// Service holds what the job logic needs.
type Service struct {
	DB      *store.DB
	Media   *media.Tools
	Planner recipes.Planner
	Outputs string
	Derived string
	// Kick tells the runner there is new work (nil: it finds it on its next look).
	Kick func()
}

func (s *Service) refs() refs.Roots { return s.Planner.Refs }

func (s *Service) upscalers() media.Upscalers { return media.Upscalers{Models: s.Planner.Rules.Models} }

var (
	summaryRE = regexp.MustCompile(`(?m)^summary:\s*(.+)$`)
	labelRE   = regexp.MustCompile(`^[a-z_]+:\s*`)
	shotRE    = regexp.MustCompile(`^\[Shot \d+\]\s*`)
)

// PromptTitle is a readable title from an H3 prompt: skip alignment lines and section headers, prefer the summary.
func PromptTitle(prompt string) string {
	if m := summaryRE.FindStringSubmatch(prompt); m != nil {
		return strings.TrimRight(m[1], "\r")
	}
	for _, line := range strings.Split(prompt, "\n") {
		line = labelRE.ReplaceAllString(strings.TrimSpace(line), "")
		line = shotRE.ReplaceAllString(line, "")
		if line != "" && !strings.HasPrefix(line, "For the target video") &&
			!strings.HasPrefix(line, "How the reference pictures") && !strings.HasPrefix(line, "<Subject") {
			return line
		}
	}
	return ""
}

// New makes a queued job (not yet stored).
func New(recipe, kind string, params model.Params) *model.Job {
	title := params.Str("title")
	if title == "" {
		title = params.Str("idea")
	}
	if title == "" {
		title = PromptTitle(params.Str("prompt"))
	}
	title = strings.TrimSpace(title)
	if title != "" {
		title = textutil.Trunc(strings.SplitN(title, "\n", 2)[0], 80)
	}
	return &model.Job{ID: textutil.JobID(), Recipe: recipe, Kind: kind, Params: params, Title: title,
		Status: model.Queued, Stage: "排队中", Created: textutil.Now()}
}

// Submit stores a new job and wakes the runner.
func (s *Service) Submit(j *model.Job) (*model.Job, error) {
	if err := s.DB.InsertJob(j); err != nil {
		return nil, err
	}
	if s.Kick != nil {
		s.Kick()
	}
	return j, nil
}

func passParams(src *model.Job) model.Params {
	p := model.Params{}
	for k, v := range src.Params.Clone() {
		if !passKeys[k] {
			p[k] = v
		}
	}
	return p
}

// refineVideoMax is the largest a video's 二采 pass renders (MP): a take already that big (2K) gains nothing.
const refineVideoMax = 1.4

// CanRefine says why a take cannot get a 二采 pass ("" = it can).
func (s *Service) CanRefine(src *model.Job) string {
	if src.Recipe == "import" {
		return "导入的视频没有提示词，不能二采，可以用模型放大"
	}
	if r := recipes.ByID(src.Recipe); r != nil && r.NoRefine() {
		return "「" + r.Name + "」的结果不能二采，可以用模型放大"
	}
	if src.Slot == "image" {
		ck, _ := src.TelaRequest["model"].(string)
		if engine.IsIdeogram(ck) {
			return "Ideogram 4.6 不支持二采，可以用模型放大"
		}
		return "原生高清出图已经是 4–16 MP，不需要二采"
	}
	if src.Params.Str("quality") == "ultra" {
		return "超清已经在大尺寸上采过一遍，不需要二采，可以用模型放大"
	}
	if src.Kind == "video" && float64(src.Width)*float64(src.Height) >= refineVideoMax*1e6 {
		return "画面已经比二采的尺寸大了，不需要二采，可以用模型放大"
	}
	return ""
}

// MaxScale is the largest factor whose result still fits (4K for a video, 8K for a still).
func MaxScale(src *model.Job) float64 {
	side := max(int(src.Width), int(src.Height))
	if side == 0 {
		side = 1
	}
	limit := media.MaxSide["video"]
	if src.Kind == "image" {
		limit = media.MaxSide["image"]
	}
	return float64(limit) / float64(side)
}

func afterList(after []string) []any {
	out := []any{}
	for _, a := range after {
		out = append(out, a)
	}
	return out
}

func (s *Service) pass(src *model.Job, p model.Params) (*model.Job, error) {
	j := New(src.Recipe, src.Kind, p)
	j.Parent, j.Project, j.Shot = model.OptStr(src.ID), src.Project, src.Shot
	return s.Submit(j)
}

// RefineOf queues a 二采 pass of a finished take; set adds params (the factor of an upscale that follows).
func (s *Service) RefineOf(src *model.Job, strength string, after []string, set model.Params) (*model.Job, error) {
	if why := s.CanRefine(src); why != "" {
		return nil, apperr.User("%s", why)
	}
	w, h := float64(src.Width), float64(src.Height)
	mp := w * h / 1e6
	target := math.Min(mp*2, 8.0)
	if src.Kind == "video" {
		target = math.Min(math.Max(mp*1.8, 0.92), refineVideoMax)
	}
	tw, th := media.SizeFor(w, h, target, 0)
	p := passParams(src)
	p["canvas_ref"], p["denoise"] = "o:"+src.Output, RefineDenoise[strength]
	p["size_override"] = itoa(tw) + "x" + itoa(th)
	p["title"], p["after"] = "精修 · "+src.Title, afterList(after)
	if seed, ok := src.TelaRequest["seed"].(float64); ok && seed >= 0 {
		p["seed"] = seed
	}
	for k, v := range set {
		p[k] = v
	}
	return s.pass(src, p)
}

func itoa(n int) string { return media.G(float64(n)) }

// UpscaleOf queues an upscale of a finished take. fit (finishing passes queued ahead of time) lowers a factor
// that would overshoot to the largest one that fits, instead of refusing.
func (s *Service) UpscaleOf(src *model.Job, name string, after []string, scale float64, fit bool) (*model.Job, error) {
	ups := s.upscalers()
	names := ups.List()
	if len(names) == 0 {
		return nil, apperr.User("模型目录里没有放大模型")
	}
	if scale == 0 {
		scale = 2.0
	}
	has := func(n string) bool {
		for _, x := range names {
			if x == n {
				return true
			}
		}
		return false
	}
	contains := func(list []float64, f float64) bool {
		for _, x := range list {
			if x == f {
				return true
			}
		}
		return false
	}
	w, h := int(src.Width), int(src.Height)
	if fit && name != "" && has(name) {
		// queued ahead of time for a take this one cannot do (a still, too big, no factor that small): the
		// best one that can
		info, ok := ups.Info(name), false
		for _, sc := range info.Scales {
			ok = ok || sc <= scale && info.Fits(src.Kind, w, h, sc) == ""
		}
		if !ok {
			name = ""
		}
	}
	if fit {
		can := media.Scales
		if name != "" && has(name) {
			can = ups.Info(name).Scales
		}
		var fitting []float64
		for _, sc := range can {
			if sc <= scale && sc <= MaxScale(src)+1e-6 {
				fitting = append(fitting, sc)
			}
		}
		if len(fitting) == 0 {
			return nil, apperr.User("已经够大了，不需要再放大")
		}
		scale = fitting[len(fitting)-1]
	}
	if !contains(media.Scales, scale) {
		return nil, apperr.User("不支持放大 %s 倍", media.G(scale))
	}
	if scale > MaxScale(src)+1e-6 {
		tw, th := media.UpscaleTarget(int(src.Width), int(src.Height), scale)
		limit := "4K"
		if src.Kind == "image" {
			limit = "8K"
		}
		return nil, apperr.User("放大 %s 倍会到 %d×%d，超过 %s，选小一点的倍数", media.G(scale), tw, th, limit)
	}
	if name == "" { // the best one that can do this factor
		for _, n := range names {
			if info := ups.Info(n); contains(info.Scales, scale) && info.Fits(src.Kind, w, h, scale) == "" {
				name = n
				break
			}
		}
		if name == "" {
			return nil, apperr.User("没有能放大 %s 倍的模型", media.G(scale))
		}
	}
	if !has(name) {
		return nil, apperr.User("找不到放大模型 %s", name)
	}
	info := ups.Info(name)
	if !contains(info.Scales, scale) {
		can := make([]string, len(info.Scales))
		for i, sc := range info.Scales {
			can[i] = media.G(sc) + "×"
		}
		return nil, apperr.User("%s 只能放大 %s", info.Label, strings.Join(can, " / "))
	}
	if why := info.Fits(src.Kind, w, h, scale); why != "" {
		return nil, apperr.User("%s", why)
	}
	p := passParams(src)
	p["upscale_src"], p["upscale_model"], p["upscale_scale"] = "o:"+src.Output, name, scale
	p["title"], p["after"] = "放大 "+media.G(scale)+"× · "+src.Title, afterList(after)
	return s.pass(src, p)
}

// FollowUp queues the next finishing pass a finished take asked for. The take itself is fine either way.
func (s *Service) FollowUp(j *model.Job) error {
	var after []string
	for _, a := range model.ToStrs(j.Params["after"]) {
		if a == "refine" || a == "upscale" {
			after = append(after, a)
		}
	}
	if len(after) == 0 || (j.Kind != "image" && j.Kind != "video") {
		return nil
	}
	var err error
	if after[0] == "refine" {
		_, err = s.RefineOf(j, "light", after[1:], nil)
	} else {
		_, err = s.UpscaleOf(j, "", after[1:], j.Params.Num("upscale_scale", 2.0), true)
	}
	return err
}

// Cancel stops a job: a queued one at once, a running one when the runner sees the flag.
func (s *Service) Cancel(id string) (*model.Job, error) {
	j, err := s.DB.Cancel(id, func(j *model.Job) {
		j.Status, j.Stage, j.Finished = model.Cancelled, "已取消", model.OptFloat(textutil.Now())
	})
	if errors.Is(err, store.ErrNotFound) {
		return nil, apperr.NotFound("找不到这个作品")
	}
	if err == nil && j.Status == model.Running {
		j.Stage = "正在取消…"
	}
	return j, err
}

// Delete removes a finished job with its files.
func (s *Service) Delete(j *model.Job) error {
	for _, name := range []string{j.Output, j.Poster} {
		if name == "" {
			continue
		}
		p := filepath.Join(s.Outputs, name)
		relocate.RemoveWork(p) // after a link move: the file behind the link too
		relocate.RemoveWork(strings.TrimSuffix(p, filepath.Ext(p)) + ".json")
	}
	if m, err := filepath.Glob(filepath.Join(s.Derived, globEscape(j.ID)+"_*")); err == nil {
		for _, p := range m {
			os.Remove(p)
		}
	}
	return s.DB.DeleteJob(j.ID)
}

func globEscape(s string) string {
	return strings.NewReplacer("*", `\*`, "?", `\?`, "[", `\[`).Replace(s)
}

// Finish reads a finished take's size, makes its poster and writes its record beside it.
func (s *Service) Finish(j *model.Job) error {
	out := filepath.Join(s.Outputs, j.Output)
	info, err := s.Media.Probe(out)
	if err != nil {
		return err
	}
	j.Width, j.Height = model.OptInt(info.Width), model.OptInt(info.Height)
	j.Duration = model.OptFloat(info.Duration)
	if j.Kind == "video" || j.Kind == "film" {
		d := info.Duration
		if d == 0 {
			d = 1
		}
		poster := j.ID + ".jpg"
		if s.Media.Poster(out, filepath.Join(s.Outputs, poster), math.Min(0.6, d/3)) == nil {
			j.Poster = poster
		}
	}
	meta := map[string]any{"id": j.ID, "recipe": j.Recipe, "kind": j.Kind, "title": j.Title, "params": j.Params,
		"parent": j.Parent, "project": j.Project, "shot": j.Shot, "tela_request": j.TelaRequest,
		"tela_response": j.TelaResponse}
	b, err := json.MarshalIndent(meta, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(strings.TrimSuffix(out, filepath.Ext(out))+".json", b, 0o644)
}

// ------------------------------------------------------------------ the page's view

var publicFields = []string{"id", "recipe", "kind", "title", "params", "status", "progress", "stage", "error",
	"output", "poster", "width", "height", "duration", "created", "started", "finished", "parent", "project",
	"shot", "starred", "tela_request", "slot", "loras", "live"}

func urls(v any) []string {
	out := []string{}
	list, _ := v.([]any)
	for _, x := range list {
		if s, ok := x.(string); ok && strings.Contains(s, ":") {
			out = append(out, refs.URL(s))
		}
	}
	return out
}

// Public is a job as the page gets it.
func (s *Service) Public(j *model.Job) map[string]any {
	b, _ := json.Marshal(j)
	var all map[string]any
	json.Unmarshal(b, &all)
	out := map[string]any{}
	for _, k := range publicFields {
		out[k] = all[k]
	}
	inputs := map[string]any{}
	if m, ok := j.Params["inputs"].(map[string]any); ok {
		for k, v := range m {
			inputs[k] = urls(v)
		}
	}
	out["inputs_url"] = inputs
	if j.Output != "" {
		out["url"], out["ref"] = refs.URL("o:"+j.Output), "o:"+j.Output
	}
	if j.Poster != "" {
		out["poster_url"] = refs.URL("o:" + j.Poster)
	}
	if j.Status == model.Done && (j.Kind == "image" || j.Kind == "video") {
		out["can_refine"] = s.CanRefine(j) == ""
		out["can_upscale"] = MaxScale(j) >= media.Scales[0]
	}
	if src := s.editSource(j); src != nil {
		out["edit_source"] = src
	}
	return out
}

// editSource is the picture an image edit started from, for 「对比原图」: 改图's original, or the frame
// 「AI 改首帧」 grabbed. Refine / upscale passes of an edit compare with their parent instead. The size is read
// once (header only) and kept on the job; a deleted original just drops the button.
func (s *Service) editSource(j *model.Job) map[string]any {
	if j.Kind != "image" || j.Status != model.Done || j.Parent != "" {
		return nil
	}
	var ref string
	switch {
	case model.Truthy(j.Params["frame_src"]):
		ref = "d:" + j.ID + "_frame.png"
	case j.Recipe == "imgedit" || j.Recipe == "inpaint":
		if src := j.Params.Inputs()["source"]; len(src) > 0 {
			ref = src[0]
		}
	default:
		return nil
	}
	if ref == "" {
		return nil
	}
	path, err := s.refs().Resolve(ref)
	if err != nil {
		return nil
	}
	cached := j.EditSrc
	if cached["ref"] != ref {
		w, h, err := media.ImageSize(path)
		if err != nil {
			return nil
		}
		cached = map[string]any{"ref": ref, "width": float64(w), "height": float64(h)}
		j.EditSrc = cached
		s.DB.UpdateJob(j.ID, func(stored *model.Job) error { stored.EditSrc = cached; return nil })
	}
	return map[string]any{"url": refs.URL(ref), "width": cached["width"], "height": cached["height"], "kind": "image"}
}

// ImportVideo records a finished video brought in from outside (导演台「导入视频」) as a done take of recipe
// "import", so choosing it, 接上一镜 / 无缝续拍 from it, 合成成片 and 模型放大 all treat it like a rendered one.
// The take gets its own file: an MP4 is hard-linked (copied across file systems), anything else becomes an MP4
// at 24 fps, so deleting the take never touches the original upload or work.
func (s *Service) ImportVideo(src, title, source string, project, shot string) (*model.Job, error) {
	now := textutil.Now()
	j := &model.Job{ID: textutil.JobID(), Recipe: "import", Kind: "video", Title: textutil.Trunc(title, 80),
		Params: model.Params{"title": title, "source": source}, Status: model.Done, Progress: 100,
		Created: now, Started: model.OptFloat(now), Finished: model.OptFloat(now),
		Project: model.OptStr(project), Shot: model.OptStr(shot), Origin: "director"}
	out := filepath.Join(s.Outputs, j.ID+".mp4")
	if strings.ToLower(filepath.Ext(src)) == ".mp4" {
		if err := os.Link(src, out); err != nil {
			if err := copyFile(src, out); err != nil {
				return nil, err
			}
		}
	} else {
		info, err := s.Media.Probe(src)
		if err != nil {
			return nil, err
		}
		if err := s.Media.Cut(src, 0, info.Duration, out); err != nil {
			return nil, err
		}
	}
	j.Output = filepath.Base(out)
	if err := s.Finish(j); err != nil {
		os.Remove(out)
		return nil, err
	}
	if err := s.DB.InsertJob(j); err != nil {
		os.Remove(out)
		return nil, err
	}
	return j, nil
}

func copyFile(src, dst string) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.Create(dst)
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, in); err != nil {
		out.Close()
		os.Remove(dst)
		return err
	}
	return out.Close()
}
