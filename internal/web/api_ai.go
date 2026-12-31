package web

import (
	"context"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/moyuwangzi/tela-workbench/internal/apperr"
	"github.com/moyuwangzi/tela-workbench/internal/director"
	"github.com/moyuwangzi/tela-workbench/internal/engine"
	"github.com/moyuwangzi/tela-workbench/internal/llm"
	"github.com/moyuwangzi/tela-workbench/internal/media"
	"github.com/moyuwangzi/tela-workbench/internal/model"
	"github.com/moyuwangzi/tela-workbench/internal/prompts"
	"github.com/moyuwangzi/tela-workbench/internal/recipes"
	"github.com/moyuwangzi/tela-workbench/internal/skills"
)

func (s *Server) task(r *http.Request) (any, error) {
	t := s.Tasks.Get(r.PathValue("tid"))
	if t == nil {
		return nil, apperr.NotFound("任务已过期，请重新发起")
	}
	return t, nil
}

func taskReply(id string) map[string]string { return map[string]string{"task": id} }

// llmStatus: is the prompt AI reachable? Asked only when someone looks (settings page, 「重新检测」).
func (s *Server) llmStatus(r *http.Request) (any, error) { return s.LLM.Status(r.Context()), nil }

// llmEffort: GET /api/llm/effort — the thinking levels of the AI in use, for the slider in 「高级设置」.
func (s *Server) llmEffort(r *http.Request) (any, error) {
	p, err := s.Settings.ActiveProfile()
	if err != nil {
		return nil, err
	}
	out := map[string]any{"name": p.Name, "model": p.Model}
	e, err := s.LLM.EffortOf(r.Context())
	if err != nil { // no address yet: say so where the slider would be
		e = llm.Effort{Levels: []string{}, Why: apperr.Message(err)}
	}
	out["effort"] = e
	return out, nil
}

// tuning: GET /api/tuning/{recipe} — what a recipe renders with when 「高级设置」 is left alone, and which of
// its settings the model and the engine here take.
func (s *Server) tuning(r *http.Request) (any, error) {
	rec := recipes.ByID(r.PathValue("recipe"))
	if rec == nil {
		return nil, apperr.NotFound("没有这个功能")
	}
	prof := s.Rules.ProfileOf(s.Rules.SlotFor(rec.ID, nil), nil)
	shift := prof.Shift
	if rec.Kind == "image" && prof.Still != "" {
		shift = prof.Still
	}
	if shift == "" {
		shift = "12/3"
	}
	video, _, _ := strings.Cut(shift, "/")
	ideo := engine.IsIdeogram(prof.Checkpoint)
	own := ideo || prof.Auto || rec.Remake != "" // tela samples these its own way
	tela := strings.TrimPrefix(s.installedTela(), "v")
	return map[string]any{"steps": engine.RecommendedSteps(prof.Checkpoint, prof.Lora), "slot_steps": prof.Sampling.Steps,
		"label": prof.Label, "sampler": prof.Sampler, "shift": model.ToFloat(video, 12), "samplers": model.Samplers,
		"tunable": !own, "cfg": !ideo, "guidance": rec.Kind == "video" && rec.Remake == "",
		"slg": rec.Kind == "video" && rec.Remake == "" && !rec.Control, "spark": !ideo, "spark_always": rec.Remake != "",
		"ref_cache": slices.Contains([]string{"ref", "board", "motion", "swap", "vedit"}, rec.ID) && !ideo && engine.TelaAtLeast(tela, engine.TelaRefCache),
		"speed":     s.Settings.Speed()}, nil
}

type promptReq struct {
	Recipe     *string             `json:"recipe"`
	Idea       string              `json:"idea"`
	Inputs     map[string][]string `json:"inputs"`
	Seconds    *float64            `json:"seconds"`
	Sound      *string             `json:"sound"`
	VideoStart float64             `json:"video_start"`
	Aspect     *string             `json:"aspect"`   // 出图 / 改图: "auto" lets the expander pick (or keep) the canvas
	MaskRef    string              `json:"mask_ref"` // 局部重绘: the painted mask, shown to the AI
	Effort     string              `json:"effort"`   // how hard the AI thinks, "" = its own default
	Facefix    bool                `json:"facefix"`  // 局部重绘 with 细节放大重画: the prompt is for the painted part alone
}

func (s *Server) makePrompt(r *http.Request) (any, error) {
	var req promptReq
	if err := decode(r, &req); err != nil {
		return nil, err
	}
	switch {
	case req.Recipe == nil:
		return nil, invalid("recipe 必填")
	case req.Seconds != nil && (*req.Seconds < 1 || *req.Seconds > 22):
		return nil, invalid("seconds 要在 1 到 22 之间")
	case req.Sound != nil && *req.Sound != "generate" && *req.Sound != "none" && *req.Sound != "keep":
		return nil, invalid("sound 只能是 generate / none / keep")
	case req.VideoStart < 0:
		return nil, invalid("video_start 不能小于 0")
	case !llm.ValidEffort(req.Effort):
		return nil, invalid("effort 不认识")
	}
	seconds, sound, aspect := 5.0, "generate", "auto"
	if req.Seconds != nil {
		seconds = *req.Seconds
	}
	if req.Sound != nil {
		sound = *req.Sound
	}
	if req.Aspect != nil {
		aspect = *req.Aspect
	}
	hasInputs := false
	for _, v := range req.Inputs {
		hasInputs = hasInputs || len(v) > 0
	}
	if strings.TrimSpace(req.Idea) == "" && !hasInputs {
		return nil, apperr.User("先写一句想法，或者放上素材")
	}
	recipe := *req.Recipe
	return taskReply(s.Tasks.Spawn(func(ctx context.Context) (any, error) {
		return s.Prompts.ForRecipe(llm.WithEffort(ctx, req.Effort), recipe, req.Idea, req.Inputs, seconds, sound, req.VideoStart, aspect,
			prompts.Inpaint{Mask: req.MaskRef, CloseUp: req.Facefix})
	})), nil
}

// translate: 提示词互译 in the prompt editor. Asked only by its two buttons: each call spends the user's tokens.
func (s *Server) translate(r *http.Request) (any, error) {
	var req struct {
		Text      string `json:"text"`
		To        string `json:"to"`
		Reference string `json:"reference"`
	}
	if err := decode(r, &req); err != nil {
		return nil, err
	}
	to := strings.TrimSpace(req.To)
	switch {
	case strings.TrimSpace(req.Text) == "":
		return nil, apperr.User("没有要翻译的内容")
	case len([]rune(req.Text)) > 20000 || len([]rune(req.Reference)) > 20000:
		return nil, apperr.User("提示词太长，翻译不了（最多 20000 个字）")
	case to == "" || len([]rune(to)) > 40 || strings.ContainsAny(to, "\r\n"):
		return nil, invalid("to 要写一种语言，最多 40 个字")
	}
	return taskReply(s.Tasks.Spawn(func(ctx context.Context) (any, error) {
		return s.Prompts.Translate(ctx, req.Text, to, req.Reference)
	})), nil
}

// skills lists the looks a film can be made in.
func (s *Server) skills(*http.Request) (any, error) { return skills.All(), nil }

func uiLang(r *http.Request) string {
	if v := r.Header.Get("X-Ui-Lang"); v != "" {
		return v
	}
	return "zh"
}

// projectLook has the AI choose the film's look. Nothing is saved here: the page puts the answer in the film.
func (s *Server) projectLook(r *http.Request) (any, error) {
	doc, err := s.Director.Load(r.PathValue("pid"))
	if err != nil {
		return nil, err
	}
	lang := uiLang(r)
	return taskReply(s.Tasks.Spawn(func(ctx context.Context) (any, error) {
		return s.Prompts.PickLook(ctx, doc, "", lang)
	})), nil
}

type splitReq struct {
	Story *string  `json:"story"`
	Total *float64 `json:"total"`
	Count *int     `json:"count"`
}

func (s *Server) projectSplit(r *http.Request) (any, error) {
	var req splitReq
	if err := decode(r, &req); err != nil {
		return nil, err
	}
	switch {
	case req.Story == nil:
		return nil, invalid("story 必填")
	case len([]rune(*req.Story)) < 2:
		return nil, invalid("story 至少 2 个字")
	case req.Total != nil && (*req.Total < 4 || *req.Total > 180):
		return nil, invalid("total 要在 4 到 180 之间")
	case req.Count != nil && (*req.Count < 1 || *req.Count > 24):
		return nil, invalid("count 要在 1 到 24 之间")
	}
	doc, err := s.Director.Load(r.PathValue("pid"))
	if err != nil {
		return nil, err
	}
	total, count := 20.0, 0
	if req.Total != nil {
		total = *req.Total
	}
	if req.Count != nil {
		count = *req.Count
	}
	lang := uiLang(r)
	return taskReply(s.Tasks.Spawn(func(ctx context.Context) (any, error) {
		var pick prompts.LookPick
		if doc.Skill == skills.Auto { // the shots are planned in the look, so it comes first
			var err error
			if pick, err = s.Prompts.PickLook(ctx, doc, *req.Story, lang); err != nil {
				return nil, err
			}
			doc.Skill = pick.Skill
		}
		res, err := s.Prompts.SplitStory(ctx, doc, *req.Story, total, count)
		if err == nil && pick.Skill != "" {
			res["skill"], res["skill_why"] = pick.Skill, pick.Why
		}
		return res, err
	})), nil
}

func (s *Server) shotPrompt(r *http.Request) (any, error) {
	doc, err := s.Director.Load(r.PathValue("pid"))
	if err != nil {
		return nil, err
	}
	idx, err := director.ShotIndex(doc, r.PathValue("sid"))
	if err != nil {
		return nil, err
	}
	shot := &doc.Shots[idx]
	chained := idx > 0 && (shot.Link == "chain" || shot.Link == "extend")
	extend := chained && shot.Link == "extend"
	return taskReply(s.Tasks.Spawn(func(ctx context.Context) (any, error) {
		if shot.Adv != nil {
			ctx = llm.WithEffort(ctx, shot.Adv.Effort)
		}
		if idx > 0 {
			return s.Prompts.ShotPromptResult(ctx, doc, shot, &doc.Shots[idx-1], chained, "", extend)
		}
		return s.Prompts.ShotPromptResult(ctx, doc, shot, nil, chained, "", extend)
	})), nil
}

type analyzeReq struct {
	Ref *string `json:"ref"`
}

func (s *Server) cardAnalyze(r *http.Request) (any, error) {
	var req analyzeReq
	if err := decode(r, &req); err != nil {
		return nil, err
	}
	if req.Ref == nil {
		return nil, invalid("ref 必填")
	}
	path, err := s.Planner.Refs.Resolve(*req.Ref)
	if err != nil {
		return nil, err
	}
	if media.KindOf(path) != "image" {
		return nil, apperr.User("只能识别图片")
	}
	lang := uiLang(r)
	return taskReply(s.Tasks.Spawn(func(ctx context.Context) (any, error) {
		return s.Prompts.AnalyzeCard(ctx, path, lang)
	})), nil
}

type modelsReq struct {
	ID       *string `json:"id"`
	Provider *string `json:"provider"`
	BaseURL  string  `json:"base_url"`
	APIKey   string  `json:"api_key"` // empty = the saved key of profile `id`, if its address is unchanged
}

// llmModels asks a provider which models it has. The saved key is used only for the address it was saved with.
func (s *Server) llmModels(r *http.Request) (any, error) {
	var req modelsReq
	if err := decode(r, &req); err != nil {
		return nil, err
	}
	provider := "custom"
	if req.Provider != nil {
		provider = *req.Provider
	}
	if provider != "local_llama" && provider != "custom" {
		return nil, invalid("provider 只能是 local_llama / custom")
	}
	upstream := func(err error) error {
		if e, ok := apperr.As(err); ok && e.Status == http.StatusBadGateway {
			return err
		}
		return apperr.Upstream("%s", apperr.Message(err))
	}
	var base, key string
	if provider == "local_llama" {
		b, k, err := llm.LocalEndpoint(s.Cfg)
		if err != nil {
			return nil, upstream(err)
		}
		base, key = b, k
	} else {
		base = strings.TrimRight(strings.TrimSpace(req.BaseURL), "/")
		if !httpURL.MatchString(base) {
			return nil, apperr.User("先填接口地址（http:// 或 https:// 开头）")
		}
		key = req.APIKey
		if key == "" && req.ID != nil && *req.ID != "" {
			if saved, ok := s.Settings.Profile(*req.ID); ok && strings.TrimRight(saved.BaseURL, "/") == base {
				key = saved.APIKey
			}
		}
	}
	ids, err := llm.ListModels(r.Context(), base, key, 10*time.Second)
	if err != nil {
		return nil, upstream(err)
	}
	return map[string]any{"models": ids}, nil
}
