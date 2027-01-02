package web

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/moyuwangzi/tela-workbench/internal/apperr"
	"github.com/moyuwangzi/tela-workbench/internal/director"
	"github.com/moyuwangzi/tela-workbench/internal/jobs"
	"github.com/moyuwangzi/tela-workbench/internal/library"
	"github.com/moyuwangzi/tela-workbench/internal/media"
	"github.com/moyuwangzi/tela-workbench/internal/model"
	"github.com/moyuwangzi/tela-workbench/internal/prompts"
	"github.com/moyuwangzi/tela-workbench/internal/recipes"
	"github.com/moyuwangzi/tela-workbench/internal/store"
	"github.com/moyuwangzi/tela-workbench/internal/textutil"
	"github.com/moyuwangzi/tela-workbench/internal/zipstream"
)

func oneOf(v string, def string, choices ...string) (string, error) {
	if v == "" {
		return def, nil
	}
	if slices.Contains(choices, v) {
		return v, nil
	}
	return "", invalid("%q 只能是 %s", v, strings.Join(choices, " / "))
}

func toParams(v any) model.Params {
	b, _ := json.Marshal(v)
	var p model.Params
	json.Unmarshal(b, &p)
	return p
}

type dialReq struct {
	Name     string   `json:"name"`
	Strength *float64 `json:"strength"`
}

type jobReq struct {
	Recipe          string              `json:"recipe"`
	Prompt          *string             `json:"prompt"`
	Idea            string              `json:"idea"`
	Inputs          map[string][]string `json:"inputs"`
	Aspect          string              `json:"aspect"`
	Quality         string              `json:"quality"`
	Seconds         *float64            `json:"seconds"`
	Sound           string              `json:"sound"`
	VideoStart      float64             `json:"video_start"`
	Seed            *int64              `json:"seed"`
	Steps           *int                `json:"steps"`
	CFG             *float64            `json:"cfg"`
	Negative        string              `json:"negative"`
	Count           *int                `json:"count"`
	After           []string            `json:"after"`
	UpscaleScale    *float64            `json:"upscale_scale"`
	ControlMode     string              `json:"control_mode"`
	ControlStrength string              `json:"control_strength"`
	Guidance        bool                `json:"guidance"`
	SLG             bool                `json:"slg"`
	Dials           []dialReq           `json:"dials"`
	// 改图 / 局部重绘: how much may change (1 = free, the default), the painted mask (d:mask_….png), close-up redraw
	EditStrength *float64 `json:"edit_strength"`
	MaskRef      string   `json:"mask_ref"`
	Facefix      bool     `json:"facefix"`
	model.Tuning
}

// check fills defaults and applies the field rules the page has always been held to.
func (q *jobReq) check() error {
	var err error
	if q.Recipe == "" {
		return invalid("recipe 必填")
	}
	if q.Prompt == nil || *q.Prompt == "" || len([]rune(*q.Prompt)) > 40000 {
		return invalid("prompt 要有 1 到 40000 个字")
	}
	if q.Inputs == nil {
		q.Inputs = map[string][]string{}
	}
	if q.Aspect == "" {
		q.Aspect = "auto"
	}
	if q.Quality, err = oneOf(q.Quality, "standard", "draft", "standard", "fine", "hd", "2k", "ultra"); err != nil {
		return err
	}
	if q.Seconds == nil {
		q.Seconds = new(float64)
		*q.Seconds = 5
	}
	if *q.Seconds < 0.5 || *q.Seconds > 22 {
		return invalid("seconds 要在 0.5 到 22 之间")
	}
	if q.Sound, err = oneOf(q.Sound, "generate", "generate", "none", "keep"); err != nil {
		return err
	}
	if q.VideoStart < 0 {
		return invalid("video_start 不能小于 0")
	}
	if q.Seed == nil {
		q.Seed = new(int64)
		*q.Seed = -1
	}
	if q.Steps != nil && (*q.Steps < 1 || *q.Steps > 60) {
		return invalid("steps 要在 1 到 60 之间")
	}
	if q.CFG != nil && (*q.CFG < 0 || *q.CFG > 15) {
		return invalid("cfg 要在 0 到 15 之间")
	}
	if q.Count == nil {
		q.Count = new(int)
		*q.Count = 1
	}
	if *q.Count < 1 || *q.Count > 4 {
		return invalid("count 要在 1 到 4 之间")
	}
	if q.After == nil {
		q.After = []string{}
	}
	for _, a := range q.After {
		if a != "refine" && a != "upscale" {
			return invalid("after 只能有 refine / upscale")
		}
	}
	if q.UpscaleScale == nil {
		q.UpscaleScale = new(float64)
		*q.UpscaleScale = 2
	}
	if *q.UpscaleScale < 1 || *q.UpscaleScale > 4 {
		return invalid("upscale_scale 要在 1 到 4 之间")
	}
	if q.EditStrength != nil && (*q.EditStrength < 0.2 || *q.EditStrength > 1) {
		return invalid("edit_strength 要在 0.2 到 1 之间")
	}
	if why := q.Tuning.Problem(); why != "" {
		return invalid("%s", why)
	}
	if q.ControlMode, err = oneOf(q.ControlMode, "canny", "canny", "raw"); err != nil {
		return err
	}
	if q.ControlStrength, err = oneOf(q.ControlStrength, "medium", "loose", "medium", "strict"); err != nil {
		return err
	}
	if q.Dials == nil {
		q.Dials = []dialReq{}
	}
	if len(q.Dials) > 4 {
		return invalid("最多 4 个旋钮")
	}
	for i := range q.Dials {
		if q.Dials[i].Strength == nil {
			q.Dials[i].Strength = new(float64)
			*q.Dials[i].Strength = 1
		}
		if s := *q.Dials[i].Strength; s < -3 || s > 3 {
			return invalid("旋钮强度要在 -3 到 3 之间")
		}
	}
	return nil
}

func (s *Server) publicList(list []*model.Job) []map[string]any {
	out := make([]map[string]any, len(list))
	for i, j := range list {
		out[i] = s.Jobs.Public(j)
	}
	return out
}

func (s *Server) createJob(r *http.Request) (any, error) {
	var req jobReq
	if err := decode(r, &req); err != nil {
		return nil, err
	}
	if err := req.check(); err != nil {
		return nil, err
	}
	count := *req.Count
	req.Count = nil
	params := toParams(req)
	delete(params, "count")
	plan, err := s.Planner.Plan(req.Recipe, params.Clone()) // validate now, so mistakes show before queueing
	if err != nil {
		return nil, err
	}
	known := s.Planner.Dials()
	for _, d := range req.Dials {
		if !slices.Contains(known, d.Name) {
			return nil, apperr.User("找不到旋钮 %s", d.Name)
		}
	}
	if slices.Contains(req.After, "upscale") && len(s.upscalers().List()) == 0 {
		return nil, apperr.User("没有可用的放大模型")
	}
	after := []any{}
	noRefine := plan.Recipe.NoRefine() || s.Rules.SlotFor(req.Recipe, req.Inputs) == "image" || plan.Lift
	for _, step := range jobs.FinishSteps {
		if slices.Contains(req.After, step) && !(step == "refine" && noRefine) { // 二采 makes no sense there
			after = append(after, step)
		}
	}
	params["after"] = after
	out := []map[string]any{}
	for i := 0; i < count; i++ {
		p := params.Clone()
		p["seed"] = -1.0
		if *req.Seed >= 0 {
			p["seed"] = float64(*req.Seed + int64(i))
		}
		j, err := s.Jobs.Submit(jobs.New(req.Recipe, plan.Recipe.Kind, p))
		if err != nil {
			return nil, err
		}
		out = append(out, s.Jobs.Public(j))
	}
	return out, nil
}

func (s *Server) job(id string) (*model.Job, error) {
	j, err := s.DB.GetJob(id)
	if errors.Is(err, store.ErrNotFound) {
		return nil, apperr.NotFound("找不到这个作品")
	}
	return j, err
}

// finished is a done image or video job, or the error given.
func (s *Server) finished(id, why string) (*model.Job, error) {
	j, err := s.DB.GetJob(id)
	if err != nil && !errors.Is(err, store.ErrNotFound) {
		return nil, err
	}
	if j == nil || j.Status != model.Done || (j.Kind != "image" && j.Kind != "video") {
		return nil, apperr.User("%s", why)
	}
	return j, nil
}

func (s *Server) refine(r *http.Request) (any, error) {
	var req struct {
		Strength string `json:"strength"`
	}
	if err := decode(r, &req); err != nil {
		return nil, err
	}
	strength, err := oneOf(req.Strength, "medium", "light", "medium", "strong")
	if err != nil {
		return nil, err
	}
	src, err := s.finished(r.PathValue("jid"), "只能精修已经完成的图片或视频")
	if err != nil {
		return nil, err
	}
	j, err := s.Jobs.RefineOf(src, strength, nil, nil)
	if err != nil {
		return nil, err
	}
	return s.Jobs.Public(j), nil
}

func (s *Server) upscale(r *http.Request) (any, error) {
	var req struct {
		Model *string  `json:"model"`
		Scale *float64 `json:"scale"`
	}
	if err := decode(r, &req); err != nil {
		return nil, err
	}
	scale := 2.0
	if req.Scale != nil {
		scale = *req.Scale
	}
	if scale < 1 || scale > 4 {
		return nil, invalid("scale 要在 1 到 4 之间")
	}
	src, err := s.finished(r.PathValue("jid"), "只能放大已经完成的图片或视频")
	if err != nil {
		return nil, err
	}
	name := ""
	if req.Model != nil {
		name = *req.Model
	}
	j, err := s.Jobs.UpscaleOf(src, name, nil, scale, false)
	if err != nil {
		return nil, err
	}
	return s.Jobs.Public(j), nil
}

// frameEdit is AI 改首帧: repaint the video's first frame with the edit, as an ordinary image job.
func (s *Server) frameEdit(r *http.Request) (any, error) {
	var req struct {
		Video    string  `json:"video"`
		At       float64 `json:"at"`
		Idea     string  `json:"idea"`
		Strength string  `json:"strength"`
	}
	if err := decode(r, &req); err != nil {
		return nil, err
	}
	if n := len([]rune(req.Idea)); n < 1 || n > 2000 || req.At < 0 {
		return nil, invalid("idea 要有 1 到 2000 个字，at 不能小于 0")
	}
	strength, err := oneOf(req.Strength, "medium", "light", "medium", "strong")
	if err != nil {
		return nil, err
	}
	path, err := s.Planner.Refs.Resolve(req.Video)
	if err != nil {
		return nil, err
	}
	if media.KindOf(path) != "video" {
		return nil, apperr.User("需要一个视频")
	}
	if !s.Rules.Supports("image", nil) {
		return nil, apperr.User("「设置」里的出图模型不可用")
	}
	params := model.Params{"inputs": map[string]any{}, "prompt": "", "idea": req.Idea, "aspect": "auto",
		"quality": "standard", "frame_src": req.Video, "frame_at": req.At, "strength": strength,
		"seed": -1.0, "title": "改首帧 · " + req.Idea}
	j := jobs.New("image", "image", params)
	j.Origin = "frame_edit"
	if _, err := s.Jobs.Submit(j); err != nil {
		return nil, err
	}
	return s.Jobs.Public(j), nil
}

// listJobs is polled every 1.5 s while something renders, through the Jupyter proxy: gzip cuts it ~8×.
func (s *Server) listJobs(w http.ResponseWriter, r *http.Request) {
	limit := 300
	if v := r.URL.Query().Get("limit"); v != "" {
		n, err := strconv.Atoi(v)
		if err != nil {
			s.fail(w, r, invalid("limit 必须是整数"))
			return
		}
		limit = n
	}
	list, err := s.DB.ListJobs(r.URL.Query().Get("project"), limit)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	writeGzipJSON(w, r, s.publicList(list))
}

func (s *Server) cancelJob(r *http.Request) (any, error) {
	j, err := s.Jobs.Cancel(r.PathValue("jid"))
	if err != nil {
		return nil, err
	}
	return s.Jobs.Public(j), nil
}

func (s *Server) starJob(r *http.Request) (any, error) {
	j, err := s.DB.ToggleStar(r.PathValue("jid"))
	if errors.Is(err, store.ErrNotFound) {
		return nil, apperr.NotFound("找不到这个作品")
	}
	if err != nil {
		return nil, err
	}
	return s.Jobs.Public(j), nil
}

func dedupe(list []string) []string {
	seen := map[string]bool{}
	var out []string
	for _, x := range list {
		if !seen[x] {
			seen[x] = true
			out = append(out, x)
		}
	}
	return out
}

// deleteJobs removes several finished / failed / cancelled jobs with their files; active ones are skipped.
func (s *Server) deleteJobs(r *http.Request) (any, error) {
	var req struct {
		IDs []string `json:"ids"`
	}
	if err := decode(r, &req); err != nil {
		return nil, err
	}
	if req.IDs == nil || len(req.IDs) > 5000 {
		return nil, invalid("ids 必填，最多 5000 个")
	}
	deleted, skipped := []string{}, []string{}
	for _, id := range dedupe(req.IDs) {
		j, err := s.DB.GetJob(id)
		if err != nil {
			continue
		}
		if j.Active() {
			skipped = append(skipped, id)
			continue
		}
		if err := s.Jobs.Delete(j); err != nil {
			return nil, err
		}
		deleted = append(deleted, id)
	}
	return map[string][]string{"deleted": deleted, "skipped": skipped}, nil
}

func (s *Server) deleteJob(r *http.Request) (any, error) {
	j, err := s.job(r.PathValue("jid"))
	if err != nil {
		return nil, err
	}
	if j.Active() {
		return nil, apperr.User("先取消这个任务再删除")
	}
	if err := s.Jobs.Delete(j); err != nil {
		return nil, err
	}
	return map[string]string{"deleted": j.ID}, nil
}

// jobsZip streams the chosen finished takes as one zip, named <id>_<title>.<ext>.
func (s *Server) jobsZip(w http.ResponseWriter, r *http.Request) {
	if !r.URL.Query().Has("ids") {
		s.fail(w, r, invalid("ids 必填"))
		return
	}
	var paths, names []string
	for _, id := range dedupe(strings.Split(r.URL.Query().Get("ids"), ",")) {
		j, err := s.DB.GetJob(id)
		if err != nil || j.Status != model.Done || j.Output == "" {
			continue
		}
		p := filepath.Join(s.Cfg.Outputs, j.Output)
		if st, err := os.Stat(p); err != nil || !st.Mode().IsRegular() {
			continue
		}
		// titles are often the whole prompt: keep the first words, the id makes the name unique
		name := strings.TrimRight(j.ID+"_"+zipstream.SafeName(textTrunc(j.Title, 24), ""), "_")
		paths, names = append(paths, p), append(names, name+filepath.Ext(p))
	}
	if len(paths) == 0 {
		s.fail(w, r, apperr.User("选中的作品里没有出好的文件"))
		return
	}
	entries := []zipstream.Entry{}
	for i, n := range zipstream.Unique(names) {
		entries = append(entries, zipstream.Entry{Path: paths[i], Name: n})
	}
	s.streamZip(w, r, entries, fmt.Sprintf("作品_%d个.zip", len(entries)))
}

func textTrunc(s string, n int) string {
	if r := []rune(s); len(r) > n {
		return string(r[:n])
	}
	return s
}

// videoFrame is the first or last frame of a finished video as a PNG (made once, kept in derived/).
func (s *Server) videoFrame(jid, which string) (*model.Job, string, error) {
	j, err := s.DB.GetJob(jid)
	if err != nil && !errors.Is(err, store.ErrNotFound) {
		return nil, "", err
	}
	if j == nil || j.Status != model.Done || j.Kind == "image" || j.Output == "" {
		return nil, "", apperr.User("只能从已经完成的视频里导出帧")
	}
	if which != "first" && which != "last" {
		return nil, "", apperr.NotFound("Not Found")
	}
	out := filepath.Join(s.Cfg.Derived, "frame_"+jid+"_"+which+".png")
	if _, err := os.Stat(out); err != nil {
		src := filepath.Join(s.Cfg.Outputs, j.Output)
		tmp := filepath.Join(s.Cfg.Derived, ".tmp_frame_"+jid+"_"+which+".png")
		if which == "first" {
			err = s.Media.FrameAt(src, 0, tmp)
		} else {
			err = s.Media.LastFrame(src, tmp)
		}
		if err != nil {
			return nil, "", err
		}
		if err := os.Rename(tmp, out); err != nil {
			return nil, "", err
		}
	}
	return j, out, nil
}

func (s *Server) jobFrame(w http.ResponseWriter, r *http.Request) {
	_, path, err := s.videoFrame(r.PathValue("jid"), r.PathValue("which"))
	if err != nil {
		s.fail(w, r, err)
		return
	}
	w.Header().Set("Content-Type", "image/png")
	http.ServeFile(w, r, path)
}

// jobLive: GET /api/jobs/{id}/preview, the latest live preview of a running render (the runner keeps it in
// var/derived while tela has one); 404 when there is none.
func (s *Server) jobLive(w http.ResponseWriter, r *http.Request) {
	j, err := s.job(r.PathValue("jid"))
	if err != nil {
		s.fail(w, r, err)
		return
	}
	if j == nil || j.Status != model.Running || j.Live == 0 {
		s.fail(w, r, apperr.NotFound("没有实时预览"))
		return
	}
	path := filepath.Join(s.Cfg.Derived, "live_"+j.ID+".png")
	if _, err := os.Stat(path); err != nil {
		s.fail(w, r, apperr.NotFound("没有实时预览"))
		return
	}
	w.Header().Set("Content-Type", "image/png")
	w.Header().Set("Cache-Control", "no-store")
	http.ServeFile(w, r, path)
}

var unsafeTitle = regexp.MustCompile(`[\\/:*?"<>|\s]+`)

// jobFrameSave keeps the frame in 素材, so it can go straight into a slot or a library entry.
func (s *Server) jobFrameSave(r *http.Request) (any, error) {
	which := r.PathValue("which")
	j, path, err := s.videoFrame(r.PathValue("jid"), which)
	if err != nil {
		return nil, err
	}
	title := j.Title
	if title == "" {
		title = j.ID
	}
	title = strings.Trim(textTrunc(unsafeTitle.ReplaceAllString(strings.TrimSpace(title), "_"), 24), "_")
	if title == "" {
		title = j.ID
	}
	word := "首帧"
	if which == "last" {
		word = "尾帧"
	}
	return s.Uploads.StoreFile(path, title+"_"+word+".png")
}

// ------------------------------------------------------------------ director: takes, renders, passes

// shotImport is 「导入视频」: a finished video (an upload or a work) becomes one of the shot's takes.
func (s *Server) shotImport(r *http.Request) (any, error) {
	var req struct {
		Ref string `json:"ref"`
	}
	if err := decode(r, &req); err != nil {
		return nil, err
	}
	if n := len(req.Ref); n < 3 || n > 200 {
		return nil, invalid("ref 长度不对")
	}
	doc, err := s.Director.Load(r.PathValue("pid"))
	if err != nil {
		return nil, err
	}
	idx, err := director.ShotIndex(doc, r.PathValue("sid"))
	if err != nil {
		return nil, err
	}
	shot := doc.Shots[idx]
	src, err := s.Planner.Refs.Resolve(req.Ref)
	if err != nil {
		return nil, err
	}
	if media.KindOf(src) != "video" {
		return nil, apperr.User("只能导入视频")
	}
	info, err := s.Media.Probe(src)
	if err != nil {
		return nil, err
	}
	if info.Duration == 0 || info.Width == 0 {
		return nil, apperr.User("读不出这个视频的尺寸或时长，文件可能坏了")
	}
	name := shot.Title
	if name == "" {
		name = fmt.Sprintf("第 %d 镜", idx+1)
	}
	j, err := s.Jobs.ImportVideo(src, doc.Title+" · "+name+" · 导入", req.Ref, doc.ID, shot.ID)
	if err != nil {
		return nil, err
	}
	return s.Jobs.Public(j), nil
}

func (s *Server) projectRender(r *http.Request) (any, error) {
	var req struct {
		Shots []string `json:"shots"`
		Count *int     `json:"count"`
	}
	if err := decode(r, &req); err != nil {
		return nil, err
	}
	count := 1
	if req.Count != nil {
		count = *req.Count
	}
	if req.Shots == nil || count < 1 || count > 4 {
		return nil, invalid("shots 必填，count 要在 1 到 4 之间")
	}
	doc, err := s.Director.Load(r.PathValue("pid"))
	if err != nil {
		return nil, err
	}
	lib, err := s.DB.GetLibrary()
	if err != nil {
		return nil, err
	}
	type planned struct {
		recipe string
		params model.Params
		shot   string
	}
	var todo []planned
	for _, sid := range req.Shots { // check every shot before queueing any
		idx, err := director.ShotIndex(doc, sid)
		if err != nil {
			return nil, err
		}
		shot := &doc.Shots[idx]
		name := shot.Title
		if name == "" {
			name = "镜头"
		}
		pics, voices, err := director.ShotMaterials(lib, doc, shot)
		if err != nil {
			return nil, err
		}
		chained := idx > 0 && (shot.Link == "chain" || shot.Link == "extend")
		if len(voices) > 0 && len(pics) == 0 {
			pic, ok := library.VoicePicture(shot, chained, idx > 0 && shot.Link == "extend")
			if !ok && shot.Board == "" {
				return nil, apperr.User("「%s」用了参考声音，还需要一张图：在「出场」里勾一张，或者加一张关键帧", name)
			}
			if pic.Src != "" { // else the end of the shot before: the runner adds it (prepareShot)
				pics = append(pics, pic)
			}
		}
		first, last, mids := shot.Keyframes(chained, idx > 0 && shot.Link == "extend")
		if shot.Board != "" { // after the cast, before the keyframes: the number the prompt gives it
			pics = append(pics, library.Material{Type: "image", Src: shot.Board})
		}
		if len(pics)+len(mids) > director.MaxPics {
			return nil, apperr.User("「%s」的参考图、分镜草稿和中间关键帧加起来最多 %d 张", name, director.MaxPics)
		}
		recipe := "t2v"
		switch {
		case len(pics) > 0 || len(voices) > 0 || len(mids) > 0:
			recipe = "ref"
		case last != "" && (first != "" || shot.Link == "chain"):
			recipe = "fl2v" // 接上一镜: the first frame comes from the shot before
		case first != "" || shot.Link == "chain":
			recipe = "i2v"
		}
		if !s.Rules.Supports(recipe, nil) {
			return nil, apperr.User("「%s」需要%s，「设置」里给它选的模型和 LoRA 不配套，去「设置」改一下", name, recipes.ByID(recipe).Name)
		}
		inputs := map[string]any{}
		extra := model.Params{}
		switch recipe {
		case "ref":
			refsList, audios, pinAt := []any{}, []any{}, []any{}
			for _, c := range pics {
				refsList, pinAt = append(refsList, c.Src), append(pinAt, -1.0)
			}
			for _, k := range mids { // pinned after the cast: <Picture n> keeps its number in the prompt
				refsList, pinAt = append(refsList, k.Src), append(pinAt, k.At)
			}
			for _, c := range voices {
				audios = append(audios, c.Src)
			}
			inputs = map[string]any{"refs": refsList, "audios": audios}
			if len(mids) > 0 {
				extra["pin_at"] = pinAt
			}
			if first != "" {
				extra["first_frame_ref"] = first
			}
			if last != "" {
				extra["last_frame_ref"] = last
			}
		case "fl2v", "i2v":
			if first != "" {
				inputs["first"] = []any{first}
			}
			if last != "" {
				inputs["last"] = []any{last}
			}
		default:
			if last != "" {
				extra["last_frame_ref"] = last
			}
		}
		for i := 0; i < count; i++ {
			params := model.Params{"inputs": inputs, "prompt": shot.Prompt,
				"aspect": doc.Aspect, "quality": doc.Quality, "seconds": shot.Seconds, "sound": doc.Sound,
				"seed": -1.0, "title": doc.Title + " · " + name}
			for k, v := range extra {
				params[k] = v
			}
			if shot.Adv != nil {
				for k, v := range toParams(shot.Adv) {
					params[k] = v
				}
				if shot.Adv.Seed != nil { // several takes of one seed would be the same video
					params["seed"] = float64(*shot.Adv.Seed + int64(i))
				}
			}
			todo = append(todo, planned{recipe, params, sid})
		}
	}
	out := []map[string]any{}
	for _, t := range todo {
		j := jobs.New(t.recipe, "video", toParams(t.params))
		j.Project, j.Shot, j.Origin = model.OptStr(doc.ID), model.OptStr(t.shot), "director"
		if _, err := s.Jobs.Submit(j); err != nil {
			return nil, err
		}
		out = append(out, s.Jobs.Public(j))
	}
	return out, nil
}

// shotKeyframe draws pictures for a shot's keyframes with the 出图 model: image jobs of the film (not takes of
// the shot), marked keyframe_for so the shot lists them.
func (s *Server) shotKeyframe(r *http.Request) (any, error) {
	var req struct {
		Idea  string `json:"idea"`
		Cast  bool   `json:"cast"`
		Count int    `json:"count"`
	}
	if err := decode(r, &req); err != nil {
		return nil, err
	}
	if n := len([]rune(strings.TrimSpace(req.Idea))); n < 1 || n > 2000 || req.Count < 1 || req.Count > 4 {
		return nil, invalid("idea 要有 1 到 2000 个字，count 要在 1 到 4 之间")
	}
	doc, err := s.Director.Load(r.PathValue("pid"))
	if err != nil {
		return nil, err
	}
	idx, err := director.ShotIndex(doc, r.PathValue("sid"))
	if err != nil {
		return nil, err
	}
	shot := &doc.Shots[idx]
	if !s.Rules.Supports("image", nil) {
		return nil, apperr.User("「设置」里的出图模型不可用")
	}
	refsList := []any{}
	if req.Cast {
		lib, err := s.DB.GetLibrary()
		if err != nil {
			return nil, err
		}
		pics, _, err := director.ShotMaterials(lib, doc, shot)
		if err != nil {
			return nil, err
		}
		for _, c := range pics {
			if len(refsList) < recipes.ByID("image").Slots[0].Max {
				refsList = append(refsList, c.Src)
			}
		}
	}
	idea := strings.TrimSpace(req.Idea)
	if style := prompts.FilmStyle(doc); style != "" {
		idea += "\n画风：" + style
	}
	out := []map[string]any{}
	for i := 0; i < req.Count; i++ {
		j := jobs.New("image", "image", toParams(model.Params{"inputs": map[string]any{"refs": refsList}, "prompt": "",
			"idea": idea, "aspect": doc.Aspect, "quality": "standard", "seed": -1.0, "keyframe_for": shot.ID,
			"title": "关键帧 · " + textutil.Trunc(strings.TrimSpace(req.Idea), 30)}))
		j.Project, j.Origin = model.OptStr(doc.ID), "keyframe"
		if _, err := s.Jobs.Submit(j); err != nil {
			return nil, err
		}
		out = append(out, s.Jobs.Public(j))
	}
	return out, nil
}

// shotDub is 重新配音 of one take of a shot: the picture stays, new sound is written from the idea. The result
// is another take of the same shot (under the take it came from), not chosen until the user picks it.
func (s *Server) shotDub(r *http.Request) (any, error) {
	var req struct {
		Take  string `json:"take"`
		Idea  string `json:"idea"`
		Count int    `json:"count"`
	}
	if err := decode(r, &req); err != nil {
		return nil, err
	}
	if n := len([]rune(strings.TrimSpace(req.Idea))); n < 1 || n > 2000 || req.Count < 1 || req.Count > 4 {
		return nil, invalid("idea 要有 1 到 2000 个字，count 要在 1 到 4 之间")
	}
	doc, err := s.Director.Load(r.PathValue("pid"))
	if err != nil {
		return nil, err
	}
	idx, err := director.ShotIndex(doc, r.PathValue("sid"))
	if err != nil {
		return nil, err
	}
	shot := &doc.Shots[idx]
	src, err := s.finished(req.Take, "只能给已经完成的视频配音")
	if err != nil {
		return nil, err
	}
	if src.Kind != "video" || string(src.Project) != doc.ID || string(src.Shot) != shot.ID {
		return nil, apperr.User("这条视频不是这一镜的候选")
	}
	if !s.Rules.Supports("dub", nil) {
		return nil, apperr.User("「%s」需要%s，「设置」里给它选的模型和 LoRA 不配套，去「设置」改一下", "配音", recipes.ByID("dub").Name)
	}
	name := shot.Title
	if name == "" {
		name = "镜头"
	}
	out := []map[string]any{}
	for i := 0; i < req.Count; i++ {
		j := jobs.New("dub", "video", toParams(model.Params{"inputs": map[string]any{"video": []any{"o:" + src.Output}},
			"prompt": "", "idea": strings.TrimSpace(req.Idea), "sound": "generate", "seed": -1.0, "aspect": "auto",
			"quality": doc.Quality, "title": doc.Title + " · " + name + " · 配音"}))
		j.Parent, j.Project, j.Shot, j.Origin = model.OptStr(src.ID), src.Project, src.Shot, "shot_dub"
		if _, err := s.Jobs.Submit(j); err != nil {
			return nil, err
		}
		out = append(out, s.Jobs.Public(j))
	}
	return out, nil
}

// projectFinish queues 二采 / 放大 of the chosen take of each listed shot.
func (s *Server) projectFinish(r *http.Request) (any, error) {
	var req struct {
		Shots    []string `json:"shots"`
		Op       string   `json:"op"`
		Strength string   `json:"strength"`
		Model    *string  `json:"model"`
		Scale    *float64 `json:"scale"`
	}
	if err := decode(r, &req); err != nil {
		return nil, err
	}
	if len(req.Shots) < 1 || len(req.Shots) > 200 {
		return nil, invalid("shots 要有 1 到 200 个")
	}
	if req.Op != "refine" && req.Op != "upscale" && req.Op != "both" {
		return nil, invalid("op 只能是 refine / upscale / both")
	}
	strength, err := oneOf(req.Strength, "medium", "light", "medium", "strong")
	if err != nil {
		return nil, err
	}
	scale := 2.0
	if req.Scale != nil {
		scale = *req.Scale
	}
	if scale < 1 || scale > 4 {
		return nil, invalid("scale 要在 1 到 4 之间")
	}
	modelName := ""
	if req.Model != nil {
		modelName = *req.Model
	}
	pid := r.PathValue("pid")
	doc, err := s.Director.Load(pid)
	if err != nil {
		return nil, err
	}
	out, skipped := []map[string]any{}, []map[string]string{}
	for _, sid := range req.Shots {
		idx, err := director.ShotIndex(doc, sid)
		if err != nil {
			return nil, err
		}
		shot := &doc.Shots[idx]
		name := shot.Title
		if name == "" {
			name = fmt.Sprintf("第 %d 镜", idx+1)
		}
		take, err := s.Director.CurrentTake(pid, shot)
		if err != nil {
			return nil, err
		}
		if take == nil {
			skipped = append(skipped, map[string]string{"shot": sid, "reason": name + "：还没有成片"})
			continue
		}
		var j *model.Job
		switch req.Op {
		case "upscale":
			j, err = s.Jobs.UpscaleOf(take, modelName, nil, scale, true)
		case "both": // the upscale after the 二采 uses the factor picked here
			j, err = s.Jobs.RefineOf(take, strength, []string{"upscale"}, model.Params{"upscale_scale": scale})
		default:
			j, err = s.Jobs.RefineOf(take, strength, nil, nil)
		}
		if e, ok := apperr.As(err); ok && e.Status == http.StatusBadRequest {
			skipped = append(skipped, map[string]string{"shot": sid, "reason": name + "：" + e.Msg})
			continue
		}
		if err != nil {
			return nil, err
		}
		out = append(out, map[string]any{"shot": sid, "job": s.Jobs.Public(j)})
	}
	return map[string]any{"jobs": out, "skipped": skipped}, nil
}

func (s *Server) projectAssemble(r *http.Request) (any, error) {
	doc, err := s.Director.Load(r.PathValue("pid"))
	if err != nil {
		return nil, err
	}
	if len(doc.Shots) == 0 {
		return nil, apperr.User("还没有镜头")
	}
	j := jobs.New("film", "film", model.Params{"title": doc.Title + " · 成片"})
	j.Project = model.OptStr(doc.ID)
	if _, err := s.Jobs.Submit(j); err != nil {
		return nil, err
	}
	return s.Jobs.Public(j), nil
}
