package web

import (
	"context"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/moyuwangzi/tela-workbench/internal/apperr"
	"github.com/moyuwangzi/tela-workbench/internal/engine"
	"github.com/moyuwangzi/tela-workbench/internal/media"
	"github.com/moyuwangzi/tela-workbench/internal/model"
	"github.com/moyuwangzi/tela-workbench/internal/settings"
)

// guidesReady: MiniMax's official prompt guides have been fetched.
func (s *Server) guidesReady() bool {
	for _, n := range []string{"SKILL.md", "base-en.txt", "ref-en.txt"} {
		if st, err := os.Stat(filepath.Join(s.Cfg.Guides, n)); err != nil || !st.Mode().IsRegular() {
			return false
		}
	}
	return true
}

func nilIfEmpty(v string) any {
	if v == "" {
		return nil
	}
	return v
}

// engineStatus is what tela serve runs (asked directly: one cheap request) and what the runner is doing.
func (s *Server) engineStatus(ctx context.Context) (map[string]any, error) {
	eng := s.Rules.Engine()
	loaded := s.Settings.Loaded()
	action, message := s.Runner.State(ctx)
	out := map[string]any{}
	h, err := s.Tela.Health(ctx)
	if err == nil {
		res, _ := h["residency"].(map[string]any)
		busy := model.ToFloat(h["jobs_in_progress"], 0) + model.ToFloat(h["jobs_queued"], 0)
		styles := loaded.Styles
		if styles == nil {
			styles = []settings.Style{}
		}
		modelName := h["model"]
		if m, _ := modelName.(string); m == "" {
			modelName = nilIfEmpty(loaded.Checkpoint)
		}
		state := "loading"
		if h["ready"] == true {
			state = "ready"
		}
		out = map[string]any{"state": state, "gpu": h["gpu"], "busy": busy, "model": modelName,
			"lora": nilIfEmpty(loaded.Lora), "styles": styles, "loaded_slots": s.loadedSlots(loaded, eng),
			"resident": res["aux_resident"], "idle_unload": h["idle_unload_seconds"]}
		if loaded, ok := h["vram_loaded"].(bool); ok && !loaded && state == "ready" && busy == 0 {
			out["state"] = "freed" // the weights are off the GPU (「释放显存」 or the idle timer): the next job reloads them
		}
	} else if action == "start" { // not reachable means not running (or still booting)
		out["state"] = "starting"
	} else {
		out["state"] = "stopped"
	}
	out["profile"], out["about"] = eng, s.Rules.Describe(eng)
	out["action"], out["message"] = nilIfEmpty(action), message
	return out, nil
}

// loadedSlots are the slots whose pair the running engine has.
func (s *Server) loadedSlots(loaded settings.Loaded, eng settings.Engine) []string {
	want := loaded.Checkpoint + "\x00" + engine.LoraKey(loaded.Lora, loaded.Styles)
	out := []string{}
	for _, slot := range append(slices.Clone(settings.Slots), engine.FixedSlots...) {
		p := s.Rules.PairOf(slot, eng)
		if p.Checkpoint+"\x00"+engine.LoraKey(p.Lora, p.Styles) == want {
			out = append(out, slot)
		}
	}
	return out
}

func (s *Server) status(r *http.Request) (any, error) {
	eng, err := s.engineStatus(r.Context())
	if err != nil {
		return nil, err
	}
	queue, err := s.DB.CountActive()
	if err != nil {
		return nil, err
	}
	// no LLM check here: this is polled, and every check is a request to the provider (with the key)
	return map[string]any{"engine": eng, "guides_ready": s.guidesReady(), "queue": queue, "version": s.Version}, nil
}

func (s *Server) recipes(*http.Request) (any, error) { return s.Planner.Public(), nil }

func (s *Server) upscalers() media.Upscalers { return media.Upscalers{Models: s.Cfg.ModelDirs()} }

func (s *Server) engineInfo(r *http.Request) (any, error) {
	out, err := s.engineStatus(r.Context())
	if err != nil {
		return nil, err
	}
	avail := s.Rules.Available()
	ups := s.upscalers()
	infos := []media.UpscalerInfo{}
	for _, n := range ups.List() {
		infos = append(infos, ups.Info(n))
	}
	out["available"] = map[string]any{"checkpoints": avail.Checkpoints, "loras": avail.Loras, "roles": avail.Roles,
		"lora_modes": avail.LoraModes, "models_dir": avail.ModelsDir, "upscalers": infos,
		"upscale_scales": media.Scales, "upscale_max_side": media.MaxSide}
	s.addIdleFree(out)
	return out, nil
}

type styleReq struct {
	File     string   `json:"file"`
	Strength *float64 `json:"strength"`
}

type slotReq struct {
	Checkpoint *string    `json:"checkpoint"`
	Lora       *string    `json:"lora"`
	Steps      *int       `json:"steps"`
	Styles     []styleReq `json:"styles"`
}

type engineReq struct {
	Action  string   `json:"action"`
	Minutes *int     `json:"minutes"` // idle: 「空闲后释放显存」
	Fl2va   *slotReq `json:"fl2va"`
	Ref2va  *slotReq `json:"ref2va"`
	Image   *slotReq `json:"image"`
}

func (s *Server) engineControl(r *http.Request) (any, error) {
	var req engineReq
	if err := decode(r, &req); err != nil {
		return nil, err
	}
	switch req.Action {
	case "save":
	case "idle":
		if req.Minutes == nil || !slices.Contains(settings.IdleFreeChoices, *req.Minutes) {
			return nil, invalid("minutes 只能是 %v", settings.IdleFreeChoices)
		}
		if err := s.Settings.SetIdleFree(*req.Minutes); err != nil {
			return nil, err
		}
		out, err := s.engineStatus(r.Context())
		if err == nil {
			s.addIdleFree(out)
		}
		return out, err
	case "start", "stop", "restart", "free":
		ctx, cancel := context.WithTimeout(r.Context(), 3*time.Minute)
		defer cancel()
		if err := s.Runner.Engine(ctx, req.Action); err != nil {
			if e, ok := apperr.As(err); ok {
				return nil, e
			}
			return nil, apperr.Upstream("引擎操作失败：%v", err)
		}
		return s.engineStatus(r.Context())
	default:
		return nil, invalid("action 只能是 start / stop / restart / free / save / idle")
	}
	avail := s.Rules.Available()
	slots := map[string]*settings.Slot{}
	for _, name := range settings.Slots {
		sr := map[string]*slotReq{"fl2va": req.Fl2va, "ref2va": req.Ref2va, "image": req.Image}[name]
		if sr == nil {
			continue
		}
		if sr.Checkpoint == nil {
			return nil, invalid("%s.checkpoint 必填", name)
		}
		if sr.Steps != nil && (*sr.Steps < 1 || *sr.Steps > settings.MaxSteps) {
			return nil, invalid("步数要在 1 到 %d 之间", settings.MaxSteps)
		}
		ck, lora := *sr.Checkpoint, "none"
		if sr.Lora != nil {
			lora = *sr.Lora
		}
		if ck == "" && name != "image" {
			return nil, apperr.User("请选择基模")
		}
		if ck != "" && !slices.Contains(avail.Checkpoints, ck) {
			return nil, apperr.User("找不到模型文件 %s", ck)
		}
		if lora != "none" && !slices.Contains(avail.Loras, lora) {
			return nil, apperr.User("找不到 LoRA 文件 %s", lora)
		}
		if bad := engine.SlotProblem(name, ck, lora); bad != "" {
			return nil, apperr.User("%s", bad)
		}
		styles := []settings.Style{}
		if ck != "" || name != "image" { // styles need the native image model
			seen := map[string]bool{lora: true}
			for _, st := range sr.Styles {
				strength := 1.0
				if st.Strength != nil {
					strength = *st.Strength
				}
				if !slices.Contains(avail.Loras, st.File) {
					return nil, apperr.User("找不到 LoRA 文件 %s", st.File)
				}
				if seen[st.File] {
					return nil, apperr.User("%s 在这一栏里重复了", st.File)
				}
				seen[st.File] = true
				if strength < -2 || strength > 2 {
					return nil, apperr.User("%s 的强度要在 -2 到 2 之间", st.File)
				}
				if bad := engine.CheckPair(ck, st.File); bad != "" {
					return nil, apperr.User("%s：%s", st.File, bad)
				}
				styles = append(styles, settings.Style{File: st.File, Strength: strength})
			}
		}
		if name == "image" {
			lora = "none"
		}
		slots[name] = &settings.Slot{Checkpoint: ck, Lora: lora, Styles: styles, Steps: sr.Steps}
	}
	if _, err := s.Settings.SaveEngine(slots); err != nil {
		return nil, err
	}
	return s.engineStatus(r.Context())
}

// addIdleFree adds 「空闲后释放显存」 to the 设置 page's engine view (not to the polled status: it may run
// `tela --version`).
func (s *Server) addIdleFree(out map[string]any) {
	tela := strings.TrimPrefix(s.installedTela(), "v")
	out["idle_free"] = map[string]any{"minutes": s.Settings.IdleFree(), "choices": settings.IdleFreeChoices,
		"needs": engine.TelaIdleUnload, "has": engine.TelaAtLeast(tela, engine.TelaIdleUnload)}
}
