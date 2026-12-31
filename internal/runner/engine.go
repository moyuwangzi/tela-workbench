package runner

import (
	"context"
	"os"
	"strings"
	"time"

	"github.com/moyuwangzi/tela-workbench/internal/apperr"
	"github.com/moyuwangzi/tela-workbench/internal/engine"
	"github.com/moyuwangzi/tela-workbench/internal/media"
	"github.com/moyuwangzi/tela-workbench/internal/model"
	"github.com/moyuwangzi/tela-workbench/internal/recipes"
	"github.com/moyuwangzi/tela-workbench/internal/settings"
	"github.com/moyuwangzi/tela-workbench/internal/tela"
	"github.com/moyuwangzi/tela-workbench/internal/teleserve"
)

func (r *Runner) ready(ctx context.Context) bool {
	hctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	return r.Tela.Ready(hctx)
}

// telaVersion is the running engine's version ("0.5.25"); "" when it does not answer or does not say.
func (r *Runner) telaVersion() string {
	ctx, cancel := context.WithTimeout(context.Background(), 4*time.Second)
	defer cancel()
	h, err := r.Tela.Health(ctx)
	if err != nil {
		return ""
	}
	v, _ := h["version"].(string)
	return v
}

// speed is what the request builder may use: the running engine's version and 「设置 › 加速」.
func (r *Runner) speed() recipes.Speed {
	s := r.Settings.Speed()
	return recipes.Speed{Tela: r.telaVersion(), LiteCa: s.LiteCa, Spectral: s.Spectral, Spark: s.Spark, RefCache: s.RefCache}
}

// bareLoras: every LoRA of the pair is at the top of a loras folder, as tela takes one in a request (no
// folders, no paths).
func bareLoras(p engine.Pair) bool {
	names := []string{p.Lora}
	for _, st := range p.Styles {
		names = append(names, st.File)
	}
	for _, n := range names {
		if strings.ContainsAny(n, `/\`) {
			return false
		}
	}
	return true
}

// requestLoras are the options that swap the engine's LoRAs for one request: `lora=none` drops the ones it
// started with, then the pair's (tela 0.5.23).
func requestLoras(p engine.Pair) []string {
	out := []string{"lora=none"}
	if p.Lora != "" && p.Lora != "none" {
		out = append(out, "lora="+p.Lora+":1.0")
	}
	for _, st := range p.Styles {
		if st.File != "" {
			out = append(out, "lora="+st.File+":"+media.G(st.Strength))
		}
	}
	return out
}

// startPair restarts the engine with a slot's pair and records what it runs.
func (r *Runner) startPair(slot string, p engine.Pair) error {
	r.engMu.Lock()
	defer r.engMu.Unlock()
	r.Serve.Stop()
	if _, err := r.Serve.Start(teleserve.Pair{Checkpoint: p.Checkpoint, Lora: p.Lora, Styles: p.Styles, IdleUnload: r.idleUnload()}); err != nil {
		return err
	}
	lora := p.Lora
	if lora == "" {
		lora = "none"
	}
	return r.Settings.SetLoaded(settings.Loaded{Slot: slot, Checkpoint: p.Checkpoint, Lora: lora, Styles: p.Styles})
}

// idleUnload is 「空闲后释放显存」 in seconds when the tela here has it (an older one would not start with it).
func (r *Runner) idleUnload() int {
	m := r.Settings.IdleFree()
	if m <= 0 || !engine.TelaAtLeast(r.Serve.Version(), engine.TelaIdleUnload) {
		return 0
	}
	return m * 60
}

func (r *Runner) stopEngine(message string) bool {
	r.setState("stop", message)
	defer r.setState("", "")
	r.engMu.Lock()
	defer r.engMu.Unlock()
	return r.Serve.Stop()
}

// stopForUpscale stops tela serve completely before an upscale (its own process), so its host memory goes back
// too. 「释放显存」 is not enough: it moves the weights from the GPU into host RAM, and serve + upscaler together
// went past the session's memory limit (the batch system then holds the session and every process goes). The
// next render starts the engine again.
func (r *Runner) stopForUpscale() bool {
	if !r.Serve.Running() {
		return false
	}
	return r.stopEngine("放大前停掉引擎，腾出内存")
}

// ensure makes sure the running engine can serve this slot's checkpoint + LoRA before a job. switching: the
// request itself will switch the checkpoint (same family, other weights), so the first progress waits ≈1 min
// while tela loads them. loras: the options that give this request its own LoRAs, when the engine runs others
// and tela can swap them per request (0.5.23, LoRAs at the top of loras/) instead of restarting.
func (r *Runner) ensure(ctx context.Context, j *model.Job, slot string) (switching bool, loras []string, err error) {
	want := r.Rules.PairOf(slot, nil)
	loaded := r.Settings.Loaded()
	ready := r.ready(ctx)
	// Ideogram and MiniMax-H3 are different engines (own text encoder and VAE, given at start): never hot-swap
	sameFamily := engine.IsIdeogram(loaded.Checkpoint) == engine.IsIdeogram(want.Checkpoint)
	// a request can only switch to a checkpoint at the top of diffusion_models/; one in a subfolder has to be
	// given by path when the engine starts
	reachable := loaded.Checkpoint == want.Checkpoint || !strings.Contains(want.Checkpoint, "/")
	sameLoras := engine.LoraKey(loaded.Lora, loaded.Styles) == engine.LoraKey(want.Lora, want.Styles)
	swap := ready && !sameLoras && bareLoras(want) && engine.TelaAtLeast(r.telaVersion(), engine.TelaRequestLoras)
	if ready && (sameLoras || swap) && sameFamily && reachable {
		switching = loaded.Checkpoint != want.Checkpoint
		if switching { // the request names the checkpoint; record it so the next job knows what is loaded
			lora := loaded.Lora // the LoRAs it started with stay; a request only swaps them for itself
			if lora == "" {
				lora = "none"
			}
			r.Settings.SetLoaded(settings.Loaded{Slot: slot, Checkpoint: want.Checkpoint, Lora: lora, Styles: loaded.Styles})
		}
		if swap {
			loras = requestLoras(want)
		}
		return switching, loras, nil
	}
	action, _ := r.State()
	waited := !ready && action == "start"
	if waited { // someone else is starting it: wait, then check the pair again
		r.stage(j, "等待引擎启动")
	} else {
		if ready {
			r.stage(j, "切换模型（半分钟到 1 分半）")
		} else {
			r.stage(j, "启动引擎（半分钟到 1 分半）")
		}
		r.setState("start", "正在换上「"+strings.SplitN(engine.SlotText[slot], "、", 2)[0]+"」用的模型")
		if err := r.startPair(slot, want); err != nil {
			r.setState("", "")
			return false, nil, &tela.Error{Msg: "引擎没有启动：" + err.Error()}
		}
		defer r.setState("", "")
	}
	deadline := time.Now().Add(10 * time.Minute)
	for !r.ready(ctx) {
		if ctx.Err() != nil {
			return false, nil, context.Cause(ctx)
		}
		if !waited && !r.Serve.Running() {
			return false, nil, &tela.Error{Msg: "引擎启动失败：" + lastLine(r.Serve.LogTail(20))}
		}
		if time.Now().After(deadline) {
			return false, nil, &tela.Error{Msg: "引擎 10 分钟内没有启动好，看一下日志：workbench log engine"}
		}
		select {
		case <-ctx.Done():
			return false, nil, context.Cause(ctx)
		case <-time.After(r.Settle):
		}
	}
	if waited {
		return r.ensure(ctx, j, slot)
	}
	return false, nil, nil
}

func lastLine(s string) string {
	lines := strings.Split(strings.TrimSpace(s), "\n")
	for i := len(lines) - 1; i >= 0; i-- {
		if l := strings.TrimSpace(lines[i]); l != "" {
			return l
		}
	}
	return "没有日志"
}

// manualPair is what a manual start brings back: what ran last (Viggle / H3-Image pairs are not in the
// settings), else the saved pair of the last slot, else the text-to-video slot.
func (r *Runner) manualPair() (string, engine.Pair) {
	last := r.Settings.Loaded()
	if last.Checkpoint != "" {
		if st, err := os.Stat(r.Cfg.ModelDirs().Find("diffusion_models", last.Checkpoint)); err == nil && !st.IsDir() {
			return last.Slot, engine.Pair{Checkpoint: last.Checkpoint, Lora: last.Lora, Styles: last.Styles}
		}
	}
	eng := r.Rules.Engine()
	slot := last.Slot
	if slot == "" {
		slot = "fl2va"
	}
	s, ok := eng[slot]
	if !ok || s.Checkpoint == "" { // a Viggle slot or an image slot that follows the video slots
		slot, s = "fl2va", eng["fl2va"]
	}
	if s.Checkpoint == "" {
		s.Checkpoint = settings.DefaultCheckpoint
	}
	return slot, engine.Pair{Checkpoint: s.Checkpoint, Lora: s.Lora, Styles: s.Styles}
}

// Engine runs an action from the 设置 page: start, stop, restart or free.
func (r *Runner) Engine(ctx context.Context, action string) error {
	switch action {
	case "free":
		if err := r.Tela.FreeVRAM(ctx); err != nil {
			return err
		}
		r.setState("", "已释放显存。下次生成会自动重新加载模型，第一条会多等约 1 分钟")
		return nil
	case "stop":
		r.stopEngine("")
		r.setState("", "已停止，显存已释放")
		return nil
	case "start", "restart":
	default:
		return apperr.User("未知操作 %s", action)
	}
	if action == "start" && r.Serve.Running() {
		r.setState("", "")
		return nil
	}
	slot, pair := r.manualPair()
	r.setState("start", map[string]string{"start": "正在启动，约 1 分钟", "restart": "正在重启，约 1 分钟"}[action])
	if err := r.startPair(slot, pair); err != nil {
		r.setState("", "操作没有成功："+err.Error())
		return nil
	}
	go func() { // clear the "starting" flag once the engine answers (≈1 min)
		for i := 0; i < 120; i++ {
			time.Sleep(r.Settle)
			if r.ready(context.Background()) {
				r.setState("", "")
				return
			}
			if !r.Serve.Running() {
				r.setState("", "引擎启动失败："+lastLine(r.Serve.LogTail(20)))
				return
			}
		}
		_, msg := r.State()
		r.setState("", msg)
	}()
	return nil
}
