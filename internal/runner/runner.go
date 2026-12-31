// Package runner is the render queue process: jobs run one at a time against tela serve, which this process
// starts, stops and switches between model pairs. The web process only writes jobs into the database and
// asks for engine actions over the control socket, so a restarted web page never interrupts a render.
package runner

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/moyuwangzi/tela-workbench/internal/apperr"
	"github.com/moyuwangzi/tela-workbench/internal/config"
	"github.com/moyuwangzi/tela-workbench/internal/director"
	"github.com/moyuwangzi/tela-workbench/internal/engine"
	"github.com/moyuwangzi/tela-workbench/internal/jobs"
	"github.com/moyuwangzi/tela-workbench/internal/llm"
	"github.com/moyuwangzi/tela-workbench/internal/media"
	"github.com/moyuwangzi/tela-workbench/internal/memguard"
	"github.com/moyuwangzi/tela-workbench/internal/model"
	"github.com/moyuwangzi/tela-workbench/internal/osutil"
	"github.com/moyuwangzi/tela-workbench/internal/prompts"
	"github.com/moyuwangzi/tela-workbench/internal/recipes"
	"github.com/moyuwangzi/tela-workbench/internal/refs"
	"github.com/moyuwangzi/tela-workbench/internal/settings"
	"github.com/moyuwangzi/tela-workbench/internal/store"
	"github.com/moyuwangzi/tela-workbench/internal/tela"
	"github.com/moyuwangzi/tela-workbench/internal/teleserve"
	"github.com/moyuwangzi/tela-workbench/internal/textutil"
)

// PromptWriter writes prompts with the AI provider (the director's shots, AI 改首帧).
type PromptWriter interface {
	ShotPrompt(ctx context.Context, doc *model.Project, shot, prev *model.Shot, chained bool, frame string, extend bool) (string, error)
	FrameEditPrompt(ctx context.Context, idea, frame string, ideogram bool) (string, error)
	KeyframePrompt(ctx context.Context, idea string, inputs map[string][]string, aspect string) (string, error)
	DubPrompt(ctx context.Context, idea string, inputs map[string][]string) (string, error)
}

// Runner runs the queue.
type Runner struct {
	Cfg      *config.Config
	DB       *store.DB
	Media    *media.Tools
	Rules    engine.Rules
	Settings settings.Store
	Planner  recipes.Planner
	Jobs     *jobs.Service
	Director director.Service
	Tela     *tela.Client
	Serve    *teleserve.Manager
	Guard    memguard.Guard
	Prompts  PromptWriter
	Log      *log.Logger

	// Poll is how often the queue and a running job's cancel flag are looked at; Settle how often a
	// starting engine is asked whether it is ready.
	Poll, Settle time.Duration

	mu      sync.Mutex
	action  string // what is being done to the engine: "start", "stop" or ""
	message string
	engMu   sync.Mutex // one start / stop at a time
	kick    chan struct{}
}

// New wires a runner for one install.
func New(cfg *config.Config, db *store.DB) *Runner {
	tools := &media.Tools{Dir: cfg.FFmpegDir, Managed: cfg.FFmpegManaged(), SIF: cfg.SIF, ContainerOK: cfg.ContainerOK,
		Binds: cfg.ContainerBinds}
	set := settings.Store{DB: db}
	cfg.UseOutputs(set.OutputsDir())
	cfg.ComfySetting = set.ComfyDirFunc()
	rules := engine.Rules{Models: cfg.ModelDirs(), Settings: set}
	roots := refs.Roots{Uploads: cfg.Uploads, Outputs: cfg.Outputs, Derived: cfg.Derived}
	planner := recipes.Planner{Rules: rules, Media: tools, Refs: roots}
	r := &Runner{
		Cfg: cfg, DB: db, Media: tools, Rules: rules, Settings: set, Planner: planner,
		Director: director.Service{DB: db, Refs: roots},
		Tela:     &tela.Client{URL: cfg.TelaURL, Key: cfg.TelaAPIKey},
		Serve:    &teleserve.Manager{Cfg: cfg},
		Guard:    memguard.Guard{Limit: cfg.MemLimitBytes},
		Log:      log.New(os.Stderr, "runner ", log.LstdFlags),
		Poll:     time.Second, Settle: 3 * time.Second,
		kick: make(chan struct{}, 1),
	}
	r.Prompts = &prompts.Writer{LLM: &llm.Client{Cfg: cfg, Settings: set}, Planner: planner, Guides: cfg.Guides,
		Derived: cfg.Derived, Library: db.GetLibrary, Directing: true}
	r.Planner.Speed = r.speed // the runner's own planner builds the requests: it uses the engine's speed-ups
	r.Jobs = &jobs.Service{DB: db, Media: tools, Planner: planner, Outputs: cfg.Outputs, Derived: cfg.Derived, Kick: r.Kick}
	return r
}

// Kick wakes the queue loop (a job was submitted).
func (r *Runner) Kick() {
	select {
	case r.kick <- struct{}{}:
	default:
	}
}

// State is what is being done to the engine.
func (r *Runner) State() (string, string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.action, r.message
}

func (r *Runner) setState(action, message string) {
	r.mu.Lock()
	r.action, r.message = action, message
	r.mu.Unlock()
}

// Lock takes var/runner.lock so two runners never share one queue (the second would fail the first's job).
func Lock(cfg *config.Config) (*os.File, error) {
	f, err := os.OpenFile(filepath.Join(cfg.Var, "runner.lock"), os.O_CREATE|os.O_RDWR, 0o644)
	if err != nil {
		return nil, err
	}
	if err := osutil.Lock(f); err != nil {
		f.Close()
		return nil, errors.New("另一个 runner 已经在运行")
	}
	return f, nil
}

// Interrupted is the failure reason of a job cut off because the runner stopped (workbench stop --force).
const Interrupted = "工作台重启，任务被中断，可以重新提交"

// Run works the queue until ctx ends. A job cut off by a previous runner's end is marked failed first.
func (r *Runner) Run(ctx context.Context) error {
	running, err := r.DB.JobsWithStatus(model.Running)
	if err != nil {
		return err
	}
	for _, j := range running {
		j.Status, j.Error, j.Stage = model.Failed, Interrupted, "失败"
		j.Finished = model.OptFloat(textutil.Now())
		r.DB.SaveJob(j)
		r.DB.ClearCancel(j.ID)
	}
	for {
		j, err := r.pick()
		if err != nil {
			r.Log.Printf("pick: %v", err)
		}
		if j != nil {
			ok, err := r.DB.Claim(j)
			if err != nil {
				r.Log.Printf("claim %s: %v", j.ID, err)
			}
			if ok {
				r.run(ctx, j)
				continue
			}
		}
		select {
		case <-ctx.Done():
			return nil
		case <-r.kick:
		case <-time.After(r.Poll):
		}
	}
}

// ------------------------------------------------------------------ picking the next job
// Going from one slot to another whose LoRAs differ restarts tela (≈20 s with a warm disk cache, ≈1.5 min
// cold), and a checkpoint swap reloads weights. So when slots are mixed in the queue, the next job is the
// oldest one the loaded engine serves as it is. Upscales stop the engine (memory), so while it runs they wait
// for the renders it serves, and once it is stopped the remaining upscales go before anything that would start
// it again: like jobs run back to back. Order still holds where it matters:
//   - the oldest job goes first once it has been passed over MaxBypass times
//   - shots of one director film keep their order (「接上一镜」 needs the previous shot first)
//   - a job that reads the output of a job still waiting never moves ahead of it

// MaxBypass is how often the oldest job may be passed over.
const MaxBypass = 3

// BypassedStage is what a passed-over job shows.
const BypassedStage = "排队中 · 先跑同一套模型的任务"

// switchCost: 0 = runs as things are, 1 = the request swaps the checkpoint, 2 = the engine has to stop or (re)start.
func (r *Runner) switchCost(j *model.Job, loaded settings.Loaded, eng settings.Engine, up bool) int {
	if j.Kind == "film" {
		return 0 // no diffusion engine involved
	}
	if j.Params.Str("upscale_src") != "" {
		if up {
			return 2 // an upscale stops a running engine first
		}
		return 0
	}
	if !up {
		return 2 // a render starts the engine anyway
	}
	if recipes.ByID(j.Recipe) == nil {
		return 2 // unknown recipe: let it run in order and fail there
	}
	want := r.Rules.PairOf(r.Rules.SlotFor(j.Recipe, j.Params.Inputs()), eng)
	if engine.LoraKey(want.Lora, want.Styles) != engine.LoraKey(loaded.Lora, loaded.Styles) {
		return 2
	}
	if want.Checkpoint == loaded.Checkpoint {
		return 0
	}
	return 1
}

func (r *Runner) pick() (*model.Job, error) {
	queued, err := r.DB.JobsWithStatus(model.Queued)
	if err != nil || len(queued) == 0 {
		return nil, err
	}
	head := queued[0]
	if len(queued) == 1 || head.Bypassed >= MaxBypass {
		return head, nil
	}
	loaded, eng, up := r.Settings.Loaded(), r.Rules.Engine(), r.Serve.Running()
	best, bestCost := head, r.switchCost(head, loaded, eng, up)
	olderProjects := map[string]bool{}
	var olderIDs []string
	for _, j := range queued {
		blob, _ := json.Marshal(j.Params)
		blocked := j.Project != "" && olderProjects[string(j.Project)]
		for _, id := range olderIDs {
			if strings.Contains(string(blob), "o:"+id+".") {
				blocked = true
			}
		}
		if j.Project != "" {
			olderProjects[string(j.Project)] = true
		}
		olderIDs = append(olderIDs, j.ID)
		if j == head || blocked || bestCost == 0 {
			continue
		}
		if cost := r.switchCost(j, loaded, eng, up); cost < bestCost {
			best, bestCost = j, cost
		}
	}
	if best != head {
		for _, j := range queued {
			if j.Created < best.Created {
				r.DB.UpdateJob(j.ID, func(s *model.Job) error {
					if s.Status == model.Queued {
						s.Bypassed++
						s.Stage = BypassedStage
					}
					return nil
				})
			}
		}
	}
	return best, nil
}

// ------------------------------------------------------------------ running one job

// errMemory is the cause a job is stopped with when the session runs out of memory.
type errMemory struct{ used, limit int64 }

func (e errMemory) Error() string {
	return fmt.Sprintf("内存快用完了（已用 %s GB，上限 %s GB）：为了不让整个会话被系统停掉，这个任务已停止。"+
		"可以先停掉引擎、关掉别的程序再重新提交", memguard.GB(e.used), memguard.GB(e.limit))
}

// diskError is a readable reason for the two disk errors people actually hit, or "".
func diskError(err error) string {
	if errors.Is(err, syscall.EDQUOT) || errors.Is(err, syscall.ENOSPC) {
		return "磁盘空间满了（home 配额用完）：清理一下再重新提交。用 quota -s 看用量"
	}
	return ""
}

// watch cancels the job's context when someone cancels it or memory runs out.
func (r *Runner) watch(ctx context.Context, cancel context.CancelCauseFunc, j *model.Job) {
	t := time.NewTicker(r.Poll)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
		if r.DB.CancelRequested(j.ID) {
			cancel(apperr.Cancelled)
			return
		}
		if over, used := r.Guard.Over(); over {
			r.Log.Printf("%s: memory %s GB over %s GB, stopping it", j.ID, memguard.GB(used), memguard.GB(r.Guard.Limit))
			cancel(errMemory{used, r.Guard.Limit})
			if j.Params.Str("upscale_src") == "" && r.Serve.Running() {
				r.stopEngine("内存不够，停掉了引擎")
			}
			return
		}
	}
}

func (r *Runner) save(j *model.Job) {
	if err := r.DB.SaveJob(j); err != nil {
		r.Log.Printf("save %s: %v", j.ID, err)
	}
}

func (r *Runner) stage(j *model.Job, text string) {
	j.Stage = text
	r.save(j)
}

func (r *Runner) run(parent context.Context, j *model.Job) {
	j.Status, j.Started, j.Stage = model.Running, model.OptFloat(textutil.Now()), "开始"
	r.save(j)
	ctx, cancel := context.WithCancelCause(parent)
	go r.watch(ctx, cancel, j)
	err := r.runJob(ctx, j)
	if err == nil {
		r.stage(j, "收尾")
		err = r.Jobs.Finish(j)
	}
	if cause := context.Cause(ctx); err != nil && cause != nil {
		err = cause // the watcher stopped it: say why
	}
	if err != nil && parent.Err() != nil {
		err = apperr.User(Interrupted) // the runner is stopping, not the job's fault
	}
	cancel(nil)
	switch {
	case err == nil:
		j.Status, j.Progress, j.Stage = model.Done, 100, "完成"
		r.save(j)
		if ferr := r.Jobs.FollowUp(j); ferr != nil { // the take itself is fine; just log
			r.Log.Printf("%s: follow-up pass: %v", j.ID, ferr)
		}
	case errors.Is(err, apperr.Cancelled):
		j.Status, j.Stage = model.Cancelled, "已取消"
	default:
		j.Status, j.Stage = model.Failed, "失败"
		var te *tela.Error
		var me errMemory
		switch {
		case errors.As(err, &me):
			j.Error = me.Error()
		case diskError(err) != "":
			j.Error = diskError(err)
		case errors.As(err, &te):
			j.Error = te.Msg
		default:
			if e, ok := apperr.As(err); ok {
				j.Error = e.Msg
			} else {
				j.Error = err.Error()
				r.Log.Printf("%s failed: %v", j.ID, err)
			}
		}
	}
	j.Finished = model.OptFloat(textutil.Now())
	r.save(j)
	r.DB.ClearCancel(j.ID)
}

func (r *Runner) runJob(ctx context.Context, j *model.Job) error {
	if j.Kind == "film" {
		out := j.ID + ".mp4"
		r.stage(j, "合成中")
		if err := r.film(ctx, j, filepath.Join(r.Cfg.Outputs, out)); err != nil {
			return err
		}
		j.Output = out
		return nil
	}
	return r.render(ctx, j)
}
