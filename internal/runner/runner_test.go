package runner

import (
	"context"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/moyuwangzi/tela-workbench/internal/config"
	"github.com/moyuwangzi/tela-workbench/internal/jobs"
	"github.com/moyuwangzi/tela-workbench/internal/media"
	"github.com/moyuwangzi/tela-workbench/internal/memguard"
	"github.com/moyuwangzi/tela-workbench/internal/model"
	"github.com/moyuwangzi/tela-workbench/internal/settings"
	"github.com/moyuwangzi/tela-workbench/internal/store"
	"github.com/moyuwangzi/tela-workbench/internal/testutil"
)

// TestMain doubles as a fake `tela serve` when the runner starts this test binary through the fake wrapper.
func TestMain(m *testing.M) {
	if os.Getenv("FAKE_TELA_SERVE") == "1" {
		fakeTela(os.Args[1:])
		os.Exit(0)
	}
	os.Exit(m.Run())
}

// fakeTela answers like tela serve: ready after a moment, videos done after two polls (never, for the prompt
// "slow"), results copied from FAKE_TELA_CLIP / FAKE_TELA_PIC. Every request body is appended to FAKE_TELA_LOG.
func fakeTela(args []string) {
	if len(args) > 0 && args[0] == "--version" {
		fmt.Printf("tela %s\n", os.Getenv("FAKE_TELA_VERSION"))
		return
	}
	if len(args) > 0 && args[0] == "render" { // a one-shot render (模型放大): log it, copy the clip to -o
		logf, _ := os.OpenFile(os.Getenv("FAKE_TELA_LOG"), os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o644)
		fmt.Fprintf(logf, "RENDER %s\n", strings.Join(args, " "))
		for i, a := range args {
			if a == "-o" && i+1 < len(args) {
				b, _ := os.ReadFile(os.Getenv("FAKE_TELA_CLIP"))
				os.WriteFile(args[i+1], b, 0o644)
			}
		}
		return
	}
	listen := ""
	for i, a := range args {
		if a == "--listen" && i+1 < len(args) {
			listen = args[i+1]
		}
	}
	logf, _ := os.OpenFile(os.Getenv("FAKE_TELA_LOG"), os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o644)
	fmt.Fprintf(logf, "START %s\n", strings.Join(args, " "))
	started := time.Now()
	var mu sync.Mutex
	polls := map[string]int{}
	slow := map[string]bool{}
	n := 0
	mux := http.NewServeMux()
	mux.HandleFunc("/health", func(w http.ResponseWriter, r *http.Request) {
		json.NewEncoder(w).Encode(map[string]any{"ready": time.Since(started) > 200*time.Millisecond, "gpu": "fake",
			"version": os.Getenv("FAKE_TELA_VERSION")})
	})
	mux.HandleFunc("/v1/videos", func(w http.ResponseWriter, r *http.Request) {
		var body map[string]any
		json.NewDecoder(r.Body).Decode(&body)
		b, _ := json.Marshal(body)
		mu.Lock()
		n++
		id := fmt.Sprintf("v%d", n)
		slow[id] = body["prompt"] == "slow"
		fmt.Fprintf(logf, "VIDEO %s\n", b)
		mu.Unlock()
		json.NewEncoder(w).Encode(map[string]any{"id": id, "status": "queued"})
	})
	mux.HandleFunc("/v1/videos/", func(w http.ResponseWriter, r *http.Request) {
		id := strings.Split(strings.TrimPrefix(r.URL.Path, "/v1/videos/"), "/")[0]
		mu.Lock()
		defer mu.Unlock()
		switch {
		case r.Method == "DELETE":
			fmt.Fprintf(logf, "DELETE %s\n", id)
			w.Write([]byte("{}"))
		case strings.HasSuffix(r.URL.Path, "/content"):
			http.ServeFile(w, r, os.Getenv("FAKE_TELA_CLIP"))
		case strings.HasSuffix(r.URL.Path, "/preview"):
			fmt.Fprintf(logf, "PREVIEW %s\n", id)
			http.ServeFile(w, r, os.Getenv("FAKE_TELA_PIC"))
		default:
			polls[id]++
			if polls[id] < 2 || slow[id] {
				previews := os.Getenv("FAKE_TELA_VERSION") >= "0.5.26"
				json.NewEncoder(w).Encode(map[string]any{"id": id, "status": "in_progress", "progress": 50,
					"preview_available": previews})
				return
			}
			json.NewEncoder(w).Encode(map[string]any{"id": id, "status": "completed", "progress": 100, "seed": 1234})
		}
	})
	mux.HandleFunc("/v1/images/generations", func(w http.ResponseWriter, r *http.Request) {
		var body map[string]any
		json.NewDecoder(r.Body).Decode(&body)
		b, _ := json.Marshal(body)
		fmt.Fprintf(logf, "IMAGE %s\n", b)
		if body["stream"] == true {
			pic, _ := os.ReadFile(os.Getenv("FAKE_TELA_PIC"))
			event := func(kind string, step int) {
				b, _ := json.Marshal(map[string]any{"type": "image_generation." + kind, "b64_json": pic, "step": step, "steps": 4})
				fmt.Fprintf(w, "event: image_generation.%s\ndata: %s\n\n", kind, b)
				w.(http.Flusher).Flush()
			}
			event("partial_image", 1)
			if body["prompt"] == "slow" {
				<-r.Context().Done()
				fmt.Fprintf(logf, "IMAGE CLOSED\n")
				return
			}
			event("completed", 0)
			return
		}
		json.NewEncoder(w).Encode(map[string]any{"data": []any{map[string]any{"url": "/files/out.png"}}, "seed": 99})
	})
	mux.HandleFunc("/files/out.png", func(w http.ResponseWriter, r *http.Request) {
		http.ServeFile(w, r, os.Getenv("FAKE_TELA_PIC"))
	})
	http.ListenAndServe(listen, mux)
}

type env struct {
	t   *testing.T
	cfg *config.Config
	db  *store.DB
	r   *Runner
	log string
}

func freePort(t *testing.T) int {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	return ln.Addr().(*net.TCPAddr).Port
}

func setup(t *testing.T) *env {
	ffprobe, err := exec.LookPath("ffprobe")
	if dir := os.Getenv("TEST_FFMPEG_DIR"); dir != "" {
		ffprobe, err = filepath.Join(dir, "ffprobe"), nil
	}
	if err != nil {
		t.Skip("no ffmpeg")
	}
	root := t.TempDir()
	media := filepath.Join(testutil.Testdata(), "parity", "media")
	port := freePort(t)
	wrapper := filepath.Join(root, "fake-tela.sh")
	self, _ := os.Executable()
	os.WriteFile(wrapper, []byte("#!/bin/sh\nexec \""+self+"\" \"$@\"\n"), 0o755)
	logPath := filepath.Join(root, "tela-requests.log")
	t.Setenv("FAKE_TELA_SERVE", "1") // inherited by the engine only: this process checked it already
	t.Setenv("FAKE_TELA_LOG", logPath)
	t.Setenv("FAKE_TELA_CLIP", filepath.Join(media, "clip_5s.mp4"))
	t.Setenv("FAKE_TELA_PIC", filepath.Join(media, "pic_916.png"))
	t.Setenv("TELA_MODELS", testutil.Models(t))
	t.Setenv("TELA_PORT", fmt.Sprint(port))
	t.Setenv("TELA_URL", fmt.Sprintf("http://127.0.0.1:%d", port))
	t.Setenv("TELA_WRAPPER", wrapper)
	cfg, err := config.Load(root)
	if err != nil {
		t.Fatal(err)
	}
	cfg.FFmpegDir = filepath.Dir(ffprobe)
	db, err := store.Open(cfg.DBPath)
	if err != nil {
		t.Fatal(err)
	}
	r := New(cfg, db)
	r.Poll, r.Settle = 50*time.Millisecond, 50*time.Millisecond
	r.Serve.StopWait = 5 * time.Second
	t.Cleanup(func() {
		r.Serve.Stop()
		db.Close()
	})
	for _, f := range []string{"clip_5s.mp4", "pic_916.png", "voice.wav"} {
		b, _ := os.ReadFile(filepath.Join(media, f))
		os.WriteFile(filepath.Join(cfg.Uploads, f), b, 0o644)
	}
	return &env{t, cfg, db, r, logPath}
}

func (e *env) start() context.CancelFunc {
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { e.r.Run(ctx); close(done) }()
	e.t.Cleanup(func() { cancel(); <-done })
	return cancel
}

// wait polls a job until it reaches one of the states.
func (e *env) wait(id string, states ...string) *model.Job {
	e.t.Helper()
	deadline := time.Now().Add(60 * time.Second)
	for time.Now().Before(deadline) {
		j, err := e.db.GetJob(id)
		if err == nil {
			for _, s := range states {
				if j.Status == s {
					return j
				}
			}
		}
		time.Sleep(50 * time.Millisecond)
	}
	j, _ := e.db.GetJob(id)
	e.t.Fatalf("job %s never got to %v: %+v", id, states, j)
	return nil
}

func (e *env) submit(recipe, kind string, p model.Params) *model.Job {
	e.t.Helper()
	j, err := e.r.Jobs.Submit(jobs.New(recipe, kind, p))
	if err != nil {
		e.t.Fatal(err)
	}
	return j
}

func (e *env) requests() string {
	b, _ := os.ReadFile(e.log)
	return string(b)
}

func TestRenderRefineAndFinish(t *testing.T) {
	e := setup(t)
	e.start()
	j := e.submit("t2v", "video", model.Params{"prompt": "summary: a cat\nmore", "aspect": "9:16", "quality": "standard",
		"seconds": 5.0, "sound": "generate", "seed": 7.0, "after": []any{"refine"}})
	if j.Title != "a cat" {
		t.Errorf("title %q", j.Title)
	}
	done := e.wait(j.ID, model.Done, model.Failed)
	if done.Status != model.Done {
		t.Fatalf("failed: %s", done.Error)
	}
	if done.Slot != "fl2va" || done.Width == 0 || done.Poster == "" || done.TelaRequest["prompt"] == nil || done.TelaResponse["seed"] != 1234.0 {
		t.Errorf("done job %+v", done)
	}
	for _, f := range []string{done.Output, done.Poster, done.ID + ".json"} {
		if _, err := os.Stat(filepath.Join(e.cfg.Outputs, f)); err != nil {
			t.Errorf("missing %s", f)
		}
	}
	if !e.r.Serve.Running() || e.r.Settings.Loaded().Slot != "fl2va" {
		t.Errorf("engine running %v, loaded %+v", e.r.Serve.Running(), e.r.Settings.Loaded())
	}
	// the refine pass it asked for
	all, _ := e.db.AllJobs()
	if len(all) != 2 || all[1].Parent != model.OptStr(j.ID) {
		t.Fatalf("follow-up pass missing: %d jobs", len(all))
	}
	pass := e.wait(all[1].ID, model.Done, model.Failed)
	if pass.Status != model.Done {
		t.Fatalf("refine failed: %s", pass.Error)
	}
	if pass.Params["canvas_ref"] != "o:"+done.Output || pass.Params["seed"] != 7.0 {
		t.Errorf("refine params %v", pass.Params)
	}
	info, _ := e.r.Media.Probe(filepath.Join(e.cfg.Outputs, pass.Output))
	if !info.HasAudio {
		t.Error("refine pass lost the original sound")
	}
	if reqs := e.requests(); strings.Count(reqs, "START") != 1 || !strings.Contains(reqs, `canvas=`) {
		t.Errorf("tela saw:\n%s", reqs)
	}
}

func TestCancelAndMemoryGuard(t *testing.T) {
	e := setup(t)
	e.start()
	p := model.Params{"prompt": "slow", "seconds": 5.0, "seed": 1.0}
	j := e.submit("t2v", "video", p)
	e.wait(j.ID, model.Running)
	time.Sleep(500 * time.Millisecond)
	if _, err := e.r.Jobs.Cancel(j.ID); err != nil {
		t.Fatal(err)
	}
	if got := e.wait(j.ID, model.Cancelled, model.Failed); got.Status != model.Cancelled {
		t.Errorf("cancel: %+v", got)
	}
	if !strings.Contains(e.requests(), "DELETE") {
		t.Error("the render was not cancelled on the tela side")
	}
	// a queued job is cancelled at once
	q := jobs.New("t2v", "video", p)
	q.Status = model.Queued
	e.db.InsertJob(q)
	if c, _ := e.r.Jobs.Cancel(q.ID); c.Status != model.Cancelled && c.Status != model.Running {
		t.Errorf("queued cancel: %s", c.Status)
	}

	// memory runs out while rendering: the job stops and the engine goes
	cg := t.TempDir()
	os.WriteFile(filepath.Join(cg, "memory.current"), []byte("1000"), 0o644)
	e.r.Guard = memguard.Guard{Dir: cg, Limit: 2000}
	m := e.submit("t2v", "video", p)
	e.wait(m.ID, model.Running)
	time.Sleep(300 * time.Millisecond)
	os.WriteFile(filepath.Join(cg, "memory.current"), []byte("5000"), 0o644)
	got := e.wait(m.ID, model.Failed, model.Done, model.Cancelled)
	if got.Status != model.Failed || !strings.Contains(got.Error, "内存快用完了") {
		t.Errorf("memory guard: %s %q", got.Status, got.Error)
	}
	time.Sleep(200 * time.Millisecond)
	if e.r.Serve.Running() {
		t.Error("engine still running after the memory guard")
	}
}

// the runner stopping (workbench stop --force) fails the running job with a reason people can read
func TestStopWhileRendering(t *testing.T) {
	e := setup(t)
	stop := e.start()
	j := e.submit("t2v", "video", model.Params{"prompt": "slow", "seconds": 5.0, "seed": 1.0})
	e.wait(j.ID, model.Running)
	time.Sleep(300 * time.Millisecond)
	stop()
	got := e.wait(j.ID, model.Failed, model.Done, model.Cancelled)
	if got.Status != model.Failed || got.Error != Interrupted {
		t.Errorf("stopped runner: %s %q, want failed %q", got.Status, got.Error, Interrupted)
	}
}

func TestFilmAndControlSocket(t *testing.T) {
	e := setup(t)
	e.start()
	doc, err := e.r.Director.New("Film")
	if err != nil {
		t.Fatal(err)
	}
	saved, err := e.r.Director.Save(doc.ID, map[string]any{"shots": []any{map[string]any{"id": "s1"}, map[string]any{"id": "s2"}}})
	if err != nil {
		t.Fatal(err)
	}
	clip := filepath.Join(e.cfg.Uploads, "clip_5s.mp4")
	for _, sh := range saved.Shots {
		if _, err := e.r.Jobs.ImportVideo(clip, "take", "u:clip_5s.mp4", doc.ID, sh.ID); err != nil {
			t.Fatal(err)
		}
	}
	f := jobs.New("film", "film", model.Params{"title": "Film · 成片"})
	f.Project = model.OptStr(doc.ID)
	e.r.Jobs.Submit(f)
	got := e.wait(f.ID, model.Done, model.Failed)
	if got.Status != model.Done || got.Duration < 9.5 || len(got.Params.Strs("clips")) != 2 {
		t.Errorf("film %s %q %v", got.Status, got.Error, got.Duration)
	}
	if e.r.Serve.Running() {
		t.Error("a film started the engine")
	}

	sock := filepath.Join(t.TempDir(), "r.sock")
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go e.r.ServeControl(ctx, sock)
	c := NewClient(sock)
	for i := 0; i < 50 && func() bool { _, err := os.Stat(sock); return err != nil }(); i++ {
		time.Sleep(20 * time.Millisecond)
	}
	if err := c.Engine(context.Background(), "start"); err != nil {
		t.Fatal(err)
	}
	if action, _ := c.State(context.Background()); action != "start" && !e.r.Serve.Running() {
		t.Errorf("after start: action %q", action)
	}
	deadline := time.Now().Add(10 * time.Second)
	for !e.r.ready(context.Background()) && time.Now().Before(deadline) {
		time.Sleep(50 * time.Millisecond)
	}
	if err := c.Engine(context.Background(), "stop"); err != nil {
		t.Fatal(err)
	}
	if _, msg := c.State(context.Background()); e.r.Serve.Running() || msg != "已停止，显存已释放" {
		t.Errorf("after stop: running %v, message %q", e.r.Serve.Running(), msg)
	}
	if err := c.Engine(context.Background(), "explode"); err == nil {
		t.Error("unknown action accepted")
	}
	if err := NewClient(filepath.Join(t.TempDir(), "none")).Engine(context.Background(), "start"); err == nil || !strings.Contains(err.Error(), "后台任务进程没有运行") {
		t.Errorf("no runner: %v", err)
	}
}

// A shot with a reference voice and no picture that carries on from the one before sends the last frame of that
// shot as its reference, besides starting from it.
func TestVoiceCarriesOn(t *testing.T) {
	e := setup(t)
	doc, err := e.r.Director.New("Film")
	if err != nil {
		t.Fatal(err)
	}
	saved, err := e.r.Director.Save(doc.ID, map[string]any{"shots": []any{map[string]any{"id": "s1"},
		map[string]any{"id": "s2", "link": "chain"}, map[string]any{"id": "s3", "link": "extend"}}})
	if err != nil {
		t.Fatal(err)
	}
	for _, sh := range saved.Shots[:2] {
		if _, err := e.r.Jobs.ImportVideo(filepath.Join(e.cfg.Uploads, "clip_5s.mp4"), "take", "u:clip_5s.mp4", doc.ID, sh.ID); err != nil {
			t.Fatal(err)
		}
	}
	e.start()
	for _, c := range []struct{ shot, also string }{{"s2", `"first_frame":"`}, {"s3", `extend=`}} {
		j := jobs.New("ref", "video", model.Params{"prompt": "she speaks " + c.shot, "aspect": "9:16", "quality": "draft",
			"seconds": 4.0, "sound": "generate", "inputs": map[string]any{"refs": []any{}, "audios": []any{"u:voice.wav"}}})
		j.Project, j.Shot, j.Origin = model.OptStr(doc.ID), model.OptStr(c.shot), "director"
		if _, err := e.r.Jobs.Submit(j); err != nil {
			t.Fatal(err)
		}
		if got := e.wait(j.ID, model.Done, model.Failed); got.Status != model.Done {
			t.Fatalf("%s: %s", c.shot, got.Error)
		}
		sent := ""
		for _, l := range strings.Split(e.requests(), "\n") {
			if strings.Contains(l, "she speaks "+c.shot) {
				sent = l
			}
		}
		_, refs, _ := strings.Cut(sent, `"refs":[`)
		refs, _, _ = strings.Cut(refs, "]")
		if !strings.Contains(refs, j.ID+"_first.png") || !strings.Contains(refs, "voice.wav") || !strings.Contains(sent, c.also) {
			t.Errorf("%s sent %s", c.shot, sent)
		}
	}
}

func TestPickOrder(t *testing.T) {
	e := setup(t)
	mk := func(recipe string, p model.Params, project string, age float64) *model.Job {
		j := jobs.New(recipe, "video", p)
		j.Created -= age
		j.Project = model.OptStr(project)
		e.db.InsertJob(j)
		return j
	}
	// the engine is not running: an upscale (cost 0) goes before a render that would start it
	render := mk("t2v", model.Params{"prompt": "x"}, "", 30)
	up := mk("t2v", model.Params{"upscale_src": "o:x.mp4"}, "", 20)
	got, _ := e.r.pick()
	if got.ID != up.ID {
		t.Errorf("picked %s, want the upscale", got.ID)
	}
	if j, _ := e.db.GetJob(render.ID); j.Bypassed != 1 || j.Stage != BypassedStage {
		t.Errorf("passed-over job %+v", j)
	}
	// once passed over MaxBypass times the oldest goes first
	e.db.UpdateJob(render.ID, func(j *model.Job) error { j.Bypassed = MaxBypass; return nil })
	if got, _ := e.r.pick(); got.ID != render.ID {
		t.Errorf("picked %s, want the oldest", got.ID)
	}
	// a job that reads the output of a waiting job never jumps it
	e.db.UpdateJob(render.ID, func(j *model.Job) error { j.Bypassed = 0; return nil })
	e.db.DeleteJob(up.ID)
	mk("t2v", model.Params{"upscale_src": "o:" + render.ID + ".mp4"}, "", 10)
	if got, _ := e.r.pick(); got.ID != render.ID {
		t.Errorf("picked %s, want the job whose output is read", got.ID)
	}
}

// tela 0.5.23+ takes a request's own LoRAs: going from a FL2VA job to a Ref2VA one with another LoRA keeps the
// engine running; an older tela (no version) restarts it as before. 0.5.24+ adds LiteCa on 10+ euler steps.
func TestLoraSwapAndSpeed(t *testing.T) {
	for _, tc := range []struct {
		version string
		starts  int
	}{{"0.5.25", 1}, {"", 2}} {
		t.Run("tela "+tc.version, func(t *testing.T) {
			t.Setenv("FAKE_TELA_VERSION", tc.version)
			e := setup(t)
			e.r.Settings.PutEngine(settings.Engine{
				"fl2va":  {Checkpoint: "minimax_h3_fl2va_int8.safetensors", Lora: "none"},
				"ref2va": {Checkpoint: "minimax_h3_ref2va_int8.safetensors", Lora: "h3_ref2v_style.safetensors"},
			})
			e.start()
			a := e.submit("t2v", "video", model.Params{"prompt": "a", "seconds": 2.0, "seed": 1.0})
			if j := e.wait(a.ID, model.Done, model.Failed); j.Status != model.Done {
				t.Fatalf("t2v: %s", j.Error)
			}
			b := e.submit("ref", "video", model.Params{"prompt": "b", "seconds": 2.0, "seed": 1.0,
				"inputs": map[string]any{"refs": []any{"u:pic_916.png"}}})
			if j := e.wait(b.ID, model.Done, model.Failed); j.Status != model.Done {
				t.Fatalf("ref: %s", j.Error)
			}
			reqs := e.requests()
			if n := strings.Count(reqs, "START"); n != tc.starts {
				t.Errorf("engine started %d times, want %d:\n%s", n, tc.starts, reqs)
			}
			swapped := strings.Contains(reqs, `"lora=none","lora=h3_ref2v_style.safetensors:1.0"`)
			if swapped != (tc.version != "") {
				t.Errorf("per-request LoRAs %v:\n%s", swapped, reqs)
			}
			// no LoRA on FL2VA: the native 25 euler steps, where LiteCa applies
			if liteca := strings.Contains(reqs, "step-cache=liteca"); liteca != (tc.version != "") {
				t.Errorf("liteca %v:\n%s", liteca, reqs)
			}
		})
	}
}

// 模型放大 with TaoMate-RefVSR: the Ref2VA model, its LoRA and upsampler, the take as the canvas with its
// prompt and reference picture; a still is refused.
func TestRefVSRUpscale(t *testing.T) {
	e := setup(t)
	models := e.cfg.Models
	os.WriteFile(filepath.Join(models, "loras", "taomate_refvsr_adapter.safetensors"), []byte("x"), 0o644)
	os.MkdirAll(filepath.Join(models, "latent_upscale_models"), 0o755)
	os.WriteFile(filepath.Join(models, "latent_upscale_models", "taomate_refvsr_upsampler.safetensors"), []byte("x"), 0o644)
	e.start()
	a := e.submit("ref", "video", model.Params{"prompt": "a dancer", "seconds": 2.0, "seed": 1.0,
		"inputs": map[string]any{"refs": []any{"u:pic_916.png"}}})
	take := e.wait(a.ID, model.Done, model.Failed)
	if take.Status != model.Done {
		t.Fatalf("take: %s", take.Error)
	}
	up, err := e.r.Jobs.UpscaleOf(take, media.RefVSR, nil, 2, false)
	if err != nil {
		t.Fatal(err)
	}
	if done := e.wait(up.ID, model.Done, model.Failed); done.Status != model.Done {
		t.Fatalf("upscale: %s", done.Error)
	}
	var render string
	for _, l := range strings.Split(e.requests(), "\n") {
		if strings.HasPrefix(l, "RENDER ") {
			render = l
		}
	}
	for _, want := range []string{"--checkpoint " + filepath.Join(models, "diffusion_models", "minimax_h3_ref2va_int8.safetensors"),
		"--lora " + filepath.Join(models, "loras", "taomate_refvsr_adapter.safetensors") + ":1.0",
		"--latent-upscaler " + filepath.Join(models, "latent_upscale_models", "taomate_refvsr_upsampler.safetensors") + ":x2",
		"--spark on", "--canvas " + filepath.Join(e.cfg.Outputs, take.Output), "--ref " + filepath.Join(e.cfg.Uploads, "pic_916.png"),
		"--prompt a dancer"} {
		if !strings.Contains(render, want) {
			t.Errorf("render lacks %q:\n%s", want, render)
		}
	}
	still := &model.Job{ID: "s1", Kind: "image", Width: 1024, Height: 1024, Output: "s1.png", Params: model.Params{}}
	if _, err := e.r.Jobs.UpscaleOf(still, media.RefVSR, nil, 2, false); err == nil || !strings.Contains(err.Error(), "只能放大视频") {
		t.Errorf("a still: %v", err)
	}
	big := &model.Job{ID: "b1", Kind: "video", Width: 1920, Height: 1080, Output: "b1.mp4", Params: model.Params{}}
	if _, err := e.r.Jobs.UpscaleOf(big, media.RefVSR, nil, 2, false); err == nil || !strings.Contains(err.Error(), "最大放大到长边 2560") {
		t.Errorf("1080p: %v", err)
	}
	// queued ahead of time (fit): another upscaler takes over, or none when RefVSR is the only one
	if j, err := e.r.Jobs.UpscaleOf(big, media.RefVSR, nil, 2, true); err == nil && j.Params["upscale_model"] == media.RefVSR {
		t.Errorf("fit kept RefVSR for 1080p")
	}
}

// tela 0.5.26: the engine starts with 「空闲后释放显存」, and a running render's live preview is kept for the
// page, then removed when the render ends. An older tela gets neither (it would refuse the flag).
func TestIdleUnloadAndLivePreview(t *testing.T) {
	for _, version := range []string{"0.6.1", "0.5.25"} {
		t.Run("tela "+version, func(t *testing.T) {
			t.Setenv("FAKE_TELA_VERSION", version)
			e := setup(t)
			e.r.Settings.SetIdleFree(10)
			e.start()
			j := e.submit("t2v", "video", model.Params{"prompt": "slow", "seconds": 2.0, "seed": 1.0})
			e.wait(j.ID, model.Running)
			new := version == "0.6.1"
			live := e.r.LivePath(j.ID)
			deadline := time.Now().Add(10 * time.Second)
			for new && time.Now().Before(deadline) {
				if got, _ := e.db.GetJob(j.ID); got.Live > 0 {
					break
				}
				time.Sleep(50 * time.Millisecond)
			}
			got, _ := e.db.GetJob(j.ID)
			_, err := os.Stat(live)
			if (got.Live > 0) != new || (err == nil) != new {
				t.Errorf("live preview: live=%v file=%v, want %v", got.Live, err == nil, new)
			}
			if asked := strings.Contains(e.requests(), `"preview":"on"`); asked != new {
				t.Errorf("preview asked for %v, want %v", asked, new)
			}
			if idle := strings.Contains(e.requests(), "--idle-unload-seconds 600"); idle != new {
				t.Errorf("--idle-unload-seconds %v, want %v:\n%s", idle, new, e.requests())
			}
			e.r.Jobs.Cancel(j.ID)
			done := e.wait(j.ID, model.Cancelled, model.Failed)
			if done.Live != 0 {
				t.Errorf("a finished job still says it has a live preview: %v", done.Live)
			}
			if _, err := os.Stat(live); err == nil {
				t.Error("the live preview was not removed")
			}
		})
	}
}

// tela 0.6.3 streams a still: the picture so far shows while it renders, and cancelling closes the stream. An
// older tela is asked the old way.
func TestImageLivePreview(t *testing.T) {
	for _, version := range []string{"0.6.3", "0.6.2"} {
		t.Run("tela "+version, func(t *testing.T) {
			t.Setenv("FAKE_TELA_VERSION", version)
			e := setup(t)
			e.start()
			streams := version == "0.6.3"
			j := e.submit("image", "image", model.Params{"prompt": "a cat", "aspect": "1:1", "seed": 1.0})
			done := e.wait(j.ID, model.Done, model.Failed)
			if done.Status != model.Done || done.Live != 0 || done.Width == 0 {
				t.Fatalf("still: %+v", done)
			}
			if asked := strings.Contains(e.requests(), `"stream":true`); asked != streams {
				t.Errorf("streamed %v, want %v", asked, streams)
			}
			if !streams {
				return
			}
			j = e.submit("image", "image", model.Params{"prompt": "slow", "aspect": "1:1", "seed": 1.0})
			deadline := time.Now().Add(10 * time.Second)
			var got *model.Job
			for time.Now().Before(deadline) {
				if got, _ = e.db.GetJob(j.ID); got.Live > 0 {
					break
				}
				time.Sleep(50 * time.Millisecond)
			}
			if _, err := os.Stat(e.r.LivePath(j.ID)); err != nil || got.Live == 0 || got.Progress != 25 {
				t.Errorf("no live preview: %v, %+v", err, got)
			}
			e.r.Jobs.Cancel(j.ID)
			if done := e.wait(j.ID, model.Cancelled, model.Failed); done.Status != model.Cancelled || done.Live != 0 {
				t.Errorf("after cancel: %+v", done)
			}
			if _, err := os.Stat(e.r.LivePath(j.ID)); err == nil {
				t.Error("the live preview was not removed")
			}
			for time.Now().Before(deadline) && !strings.Contains(e.requests(), "IMAGE CLOSED") {
				time.Sleep(50 * time.Millisecond)
			}
			if !strings.Contains(e.requests(), "IMAGE CLOSED") {
				t.Error("tela was not told to stop")
			}
		})
	}
}
