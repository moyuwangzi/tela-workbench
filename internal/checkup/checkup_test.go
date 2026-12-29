package checkup

import (
	"archive/tar"
	"archive/zip"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/moyuwangzi/tela-workbench/internal/config"
	"github.com/moyuwangzi/tela-workbench/internal/engine"
	"github.com/moyuwangzi/tela-workbench/internal/media"
	"github.com/moyuwangzi/tela-workbench/internal/modeldirs"
	"github.com/moyuwangzi/tela-workbench/internal/settings"
	"github.com/moyuwangzi/tela-workbench/internal/store"
	"github.com/ulikunitz/xz"
)

func touch(t *testing.T, root string, rels ...string) {
	for _, rel := range rels {
		p := filepath.Join(root, rel)
		os.MkdirAll(filepath.Dir(p), 0o755)
		if err := os.WriteFile(p, nil, 0o644); err != nil {
			t.Fatal(err)
		}
	}
}

// an install in a temp folder: models under it, tela missing unless made
func setup(t *testing.T) (*Checker, *store.DB) {
	root := t.TempDir()
	t.Setenv("TELA_MODELS", filepath.Join(root, "models"))
	t.Setenv("TELA_BIN", filepath.Join(root, "no-tela"))
	t.Setenv("TELA_CONTAINER", "off")
	t.Setenv("COMFYUI_MODELS", "off") // never this machine's ~/ComfyUI
	t.Setenv("TELA_WRAPPER", "")
	t.Setenv("TELA_FFMPEG_DIR", filepath.Join(root, "no-ffmpeg"))
	t.Setenv("PATH", "")
	t.Setenv("WORKBENCH_MEM_LIMIT_GB", "")
	cfg, err := config.Load(root)
	if err != nil {
		t.Fatal(err)
	}
	db, err := store.Open(cfg.DBPath)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	set := settings.Store{DB: db}
	c := &Checker{Cfg: cfg, Rules: engine.Rules{Models: cfg.ModelDirs(), Settings: set},
		Tools: &media.Tools{Dir: cfg.FFmpegDir, Managed: cfg.FFmpegManaged()}}
	return c, db
}

func byID(r Report) map[string]Check {
	m := map[string]Check{}
	for _, c := range r.Checks {
		m[c.ID] = c
	}
	return m
}

func TestNothingInstalled(t *testing.T) {
	c, _ := setup(t)
	c.LLMStatus = func(context.Context) map[string]any { return map[string]any{"ok": false, "error": "连不上"} }
	r, raw := c.Run(context.Background())
	if raw != nil {
		t.Error("doctor ran without tela")
	}
	m := byID(r)
	want := map[string]string{"tela": Fail, "ffmpeg": Fail, "models": Fail, "engine": Fail, "ai": Warn, "guides": Warn}
	for id, st := range want {
		if m[id].Status != st {
			t.Errorf("%s: %s (%s), want %s", id, m[id].Status, m[id].Detail, st)
		}
	}
	if f := m["tela"].Fixes; len(f) == 0 || !strings.Contains(f[0].Command, "install.sh") {
		t.Errorf("tela fix: %+v", f)
	}
	if f := m["ffmpeg"].Fixes; len(f) == 0 || f[0].Action != "ffmpeg" {
		t.Errorf("ffmpeg fix: %+v", f)
	}
	if len(r.Groups) != len(Groups) || r.Groups[0].Complete || r.Groups[0].MissingBytes < 30e9 {
		t.Errorf("groups: %+v", r.Groups[0])
	}
	if r.Counts[Fail] < 4 {
		t.Errorf("counts: %v", r.Counts)
	}
}

// a fake tela doctor: a GPU, tela's version; models found by our own scan
func TestInstalled(t *testing.T) {
	c, _ := setup(t)
	touch(t, c.Cfg.Models,
		"text_encoders/qwen3vl_32b_minimax_h3_nvfp4_awq.safetensors", // another quantization counts
		"vae/minimax_h3_video_vae_fp16.safetensors", "vae/minimax_h3_audio_vae_fp32.safetensors",
		"diffusion_models/sub/minimax_h3_fl2va_pruned_int8_convrot.safetensors",
		"loras/pika_h3_flex_fl2va_v1_bf16.safetensors")
	c.Doctor = func(context.Context) (*Doctor, []byte, error) {
		d := &Doctor{Version: "0.5.21"}
		d.GPU.OK, d.GPU.Name, d.GPU.Support, d.GPU.VramTotalMB, d.GPU.VramFreeMB, d.GPU.DriverVersion = true, "RTX 4090", "supported", 24564, 23000, 12080
		return d, []byte(`{"ok":true}`), nil
	}
	os.WriteFile(c.Cfg.TelaBin, []byte("#!/bin/sh\n"), 0o755)
	m := byID(func() Report { r, _ := c.Run(context.Background()); return r }())
	if m["gpu"].Status != OK || m["gpu"].Detail != "RTX 4090，显存 23 GB（空闲 22 GB），驱动支持 CUDA 12.8" {
		t.Errorf("gpu: %+v", m["gpu"])
	}
	// an older tela works, with a note on what a newer one adds
	if m["tela"].Status != Warn || m["tela"].Detail != "tela 0.5.21" || len(m["tela"].Lines) != 1+len(newerTela) || len(m["tela"].Fixes) != 1 {
		t.Errorf("tela: %+v", m["tela"])
	}
	if m["models"].Status != OK {
		t.Errorf("models: %+v", m["models"])
	}
	gs := GroupStates(c.Cfg.ModelDirs())
	if !gs[0].Complete || !gs[1].Complete || gs[2].Complete || gs[1].Files[0].Found != "sub/minimax_h3_fl2va_pruned_int8_convrot.safetensors" {
		t.Errorf("groups: %+v", gs[:3])
	}
	// the engine slots point at the default model, which is not here: fill them
	if m["engine"].Status != Fail || m["engine"].Fixes[0].Action != "engine" {
		t.Fatalf("engine: %+v", m["engine"])
	}
	changed, err := c.FillEngine()
	if err != nil || strings.Join(changed, ",") != "fl2va" {
		t.Fatalf("FillEngine: %v %v", changed, err)
	}
	eng := c.Rules.Engine()
	if eng["fl2va"].Checkpoint != "sub/minimax_h3_fl2va_pruned_int8_convrot.safetensors" || eng["fl2va"].Lora != "pika_h3_flex_fl2va_v1_bf16.safetensors" {
		t.Errorf("fl2va slot: %+v", eng["fl2va"])
	}
	// Ref2VA has no model of its own: only a warning now (FL2VA works)
	m = byID(func() Report { r, _ := c.Run(context.Background()); return r }())
	if m["engine"].Status != Warn {
		t.Errorf("after fill: %+v", m["engine"])
	}
}

func TestDoctorFails(t *testing.T) {
	c, _ := setup(t)
	os.WriteFile(c.Cfg.TelaBin, []byte("#!/bin/sh\n"), 0o755)
	c.Doctor = func(context.Context) (*Doctor, []byte, error) {
		return nil, nil, errors.New("tela: /lib64/libc.so.6: version `GLIBC_2.34' not found")
	}
	m := byID(func() Report { r, _ := c.Run(context.Background()); return r }())
	if m["tela"].Status != Fail || len(m["tela"].Lines) != 1 || !strings.Contains(m["tela"].Lines[0], "Apptainer") {
		t.Errorf("tela: %+v", m["tela"])
	}
}

func TestPickSlot(t *testing.T) {
	avail := engine.Available{Checkpoints: []string{"10Eros_hybrid.safetensors", "x/minimax_h3_ref2va_bf16.safetensors",
		"minimax_h3_ref2va_pruned_int8_convrot.safetensors"},
		Loras: []string{"minimax_h3_ref2v_turbo_4step_v0.1_comfyui_bf16.safetensors", "pika_h3_flex_fl2va_v1_bf16.safetensors"}}
	if ck, l := pickSlot("ref2va", avail); ck != "minimax_h3_ref2va_pruned_int8_convrot.safetensors" || l != "minimax_h3_ref2v_turbo_4step_v0.1_comfyui_bf16.safetensors" {
		t.Errorf("ref2va: %s %s", ck, l)
	}
	if ck, l := pickSlot("fl2va", avail); ck != "10Eros_hybrid.safetensors" || l != "pika_h3_flex_fl2va_v1_bf16.safetensors" { // a hybrid serves both
		t.Errorf("fl2va: %s %s", ck, l)
	}
	if ck, _ := pickSlot("fl2va", engine.Available{}); ck != "" {
		t.Error("nothing installed")
	}
}

// ---------------------------------------------------------------- ffmpeg download

func TestPickFFmpeg(t *testing.T) {
	sums := `aaa  ffmpeg-master-latest-linux64-gpl.tar.xz
bbb  ffmpeg-n8.1-latest-linux64-gpl-8.1.tar.xz
ccc  ffmpeg-n9.1-latest-linux64-lgpl-9.1.tar.xz
ddd  ffmpeg-n9.1-latest-linux64-gpl-9.1.tar.xz
eee  ffmpeg-n9.1-latest-linux64-gpl-shared-9.1.tar.xz
fff  ffmpeg-n10.0-latest-linuxarm64-gpl-10.0.tar.xz
ggg  ffmpeg-n9.1-latest-win64-gpl-9.1.zip
`
	if name, sum, err := pickFFmpeg(sums); err != nil || name != "ffmpeg-n9.1-latest-linux64-gpl-9.1.tar.xz" || sum != "ddd" {
		t.Errorf("%s %s %v", name, sum, err)
	}
	if name, _, _ := pickFFmpeg("aaa  ffmpeg-master-latest-linux64-gpl.tar.xz\n"); name != "ffmpeg-master-latest-linux64-gpl.tar.xz" {
		t.Errorf("master fallback: %s", name)
	}
	if _, _, err := pickFFmpeg("x  something.zip\n"); err == nil {
		t.Error("no build: no error")
	}
}

func fakeArchive(t *testing.T) []byte {
	var tarBuf bytes.Buffer
	tw := tar.NewWriter(&tarBuf)
	for name, body := range map[string]string{
		"ffmpeg-n9.1-latest-linux64-gpl-9.1/bin/ffmpeg":  "#!/bin/sh\necho 'ffmpeg version 9.1-test Copyright'\n",
		"ffmpeg-n9.1-latest-linux64-gpl-9.1/bin/ffprobe": "#!/bin/sh\necho probe\n",
		"ffmpeg-n9.1-latest-linux64-gpl-9.1/bin/ffplay":  "not wanted",
		"ffmpeg-n9.1-latest-linux64-gpl-9.1/LICENSE.txt": "GPL",
	} {
		tw.WriteHeader(&tar.Header{Name: name, Mode: 0o755, Size: int64(len(body)), Typeflag: tar.TypeReg})
		tw.Write([]byte(body))
	}
	tw.Close()
	var out bytes.Buffer
	xw, err := xz.NewWriter(&out)
	if err != nil {
		t.Fatal(err)
	}
	io.Copy(xw, &tarBuf)
	xw.Close()
	return out.Bytes()
}

func serveRelease(t *testing.T, archive []byte, sum string) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/checksums.sha256":
			w.Write([]byte(sum + "  ffmpeg-n9.1-latest-linux64-gpl-9.1.tar.xz\n"))
		case "/ffmpeg-n9.1-latest-linux64-gpl-9.1.tar.xz":
			w.Write(archive)
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(srv.Close)
	old := FFmpegRelease
	FFmpegRelease = srv.URL
	t.Cleanup(func() { FFmpegRelease = old })
}

func TestDownloadFFmpeg(t *testing.T) {
	archive := fakeArchive(t)
	s := sha256.Sum256(archive)
	serveRelease(t, archive, hex.EncodeToString(s[:]))
	c, _ := setup(t)
	var last int64
	name, err := DownloadFFmpeg(context.Background(), http.DefaultClient, c.Cfg.FFmpegManaged(), func(done, total int64) { last = done })
	if err != nil || name != "ffmpeg-n9.1-latest-linux64-gpl-9.1.tar.xz" || last != int64(len(archive)) {
		t.Fatalf("%s %v (progress %d of %d)", name, err, last, len(archive))
	}
	entries, _ := os.ReadDir(c.Cfg.FFmpegManaged())
	var names []string
	for _, e := range entries {
		names = append(names, e.Name())
	}
	if strings.Join(names, " ") != "LICENSE.txt ffmpeg ffprobe" {
		t.Errorf("files: %v", names)
	}
	// the running checker uses it at once (no restart): Tools.Managed is looked at on every call
	t.Setenv("PATH", "/usr/bin:/bin")
	m := byID(func() Report { r, _ := c.Run(context.Background()); return r }())
	if m["ffmpeg"].Status != OK || m["ffmpeg"].Detail != "ffmpeg 9.1-test（工作台下载的）" {
		t.Errorf("ffmpeg check: %+v", m["ffmpeg"])
	}
}

func TestDownloadFFmpegChecksum(t *testing.T) {
	serveRelease(t, fakeArchive(t), strings.Repeat("0", 64))
	dest := t.TempDir()
	if _, err := DownloadFFmpeg(context.Background(), http.DefaultClient, dest, nil); err == nil || !strings.Contains(err.Error(), "sha256") {
		t.Fatalf("err = %v", err)
	}
	if entries, _ := os.ReadDir(dest); len(entries) != 0 {
		t.Errorf("left files behind: %v", entries)
	}
}

// ---------------------------------------------------------------- diagnostics

func TestDiagnostics(t *testing.T) {
	c, db := setup(t)
	home, _ := os.UserHomeDir()
	key := "sk-very-secret-key-123"
	name, url := "测试", "http://127.0.0.1:9/v1"
	set := settings.Store{DB: db}
	if _, err := set.SaveProfile(settings.ProfileChange{Provider: "custom", Name: &name, BaseURL: &url, APIKey: &key}, false); err != nil {
		t.Fatal(err)
	}
	providers, _ := set.Public()
	logf := filepath.Join(c.Cfg.Var, "web.log")
	os.WriteFile(logf, []byte("line one\nopened "+home+"/TelaWorkbench/x\n"), 0o644)
	c.Cfg.HFToken = "hf_secret_token"
	r, _ := c.Run(context.Background())
	var buf bytes.Buffer
	err := WriteDiagnostics(&buf, DiagInput{Version: "v1.2.3", Report: r, Engine: c.Rules.Engine(), LLM: providers,
		Jobs: []map[string]any{{"id": "j1", "status": "failed", "error": "boom"}}, Cfg: c.Cfg,
		Logs: map[string]string{"web.log": logf, "runner.log": filepath.Join(c.Cfg.Var, "none.log")}})
	if err != nil {
		t.Fatal(err)
	}
	z, err := zip.NewReader(bytes.NewReader(buf.Bytes()), int64(buf.Len()))
	if err != nil {
		t.Fatal(err)
	}
	all := ""
	var names []string
	for _, f := range z.File {
		names = append(names, f.Name)
		rc, _ := f.Open()
		b, _ := io.ReadAll(rc)
		all += string(b)
	}
	if strings.Join(names, " ") != "README.txt system.txt checkup.json engine.json ai-providers.json jobs.json logs/web.log" {
		t.Errorf("files: %v", names)
	}
	for _, secret := range []string{key, "hf_secret_token", home + "/"} {
		if strings.Contains(all, secret) {
			t.Errorf("zip contains %q", secret)
		}
	}
	for _, want := range []string{"workbench v1.2.3", "HF_TOKEN set", "opened ~/TelaWorkbench/x", `"has_api_key": true`, `"error": "boom"`} {
		if !strings.Contains(all, want) {
			t.Errorf("zip lacks %q", want)
		}
	}
}

func TestSessionLimitBatch(t *testing.T) {
	if cgroupLimit() > 0 {
		t.Skip("this machine has a cgroup memory limit")
	}
	ad := filepath.Join(t.TempDir(), ".job.ad")
	os.WriteFile(ad, []byte("RequestCpus = 4\nRequestMemory = 40000\nMemoryProvisioned = 32768\n"), 0o644)
	t.Setenv("_CONDOR_JOB_AD", ad)
	if v := sessionLimit(); v != 32768<<20 {
		t.Errorf("condor: %d", v)
	}
	t.Setenv("_CONDOR_JOB_AD", "")
	t.Setenv("SLURM_MEM_PER_NODE", "16000")
	if v := sessionLimit(); v != 16000<<20 {
		t.Errorf("slurm: %d", v)
	}
}

func TestPickImage(t *testing.T) {
	ideo := "ideogram/ideogram_4.6_int8_convrot.safetensors"
	if got := pickImage(engine.Available{Checkpoints: []string{ideo, "minimax_h3_fl2va_pruned_int8_convrot.safetensors"}}); got != ideo {
		t.Errorf("only Ideogram: %q", got)
	}
	if got := pickImage(engine.Available{Checkpoints: []string{ideo, "x/minimax_h3_image_bf16.safetensors",
		"minimax_h3_image_pruned_int8_convrot.safetensors"}}); got != "minimax_h3_image_pruned_int8_convrot.safetensors" {
		t.Errorf("the official H3-Image first: %q", got)
	}
	if got := pickImage(engine.Available{Checkpoints: []string{ideo, "x/minimax_h3_image_bf16.safetensors"}}); got != "x/minimax_h3_image_bf16.safetensors" {
		t.Errorf("H3-Image before Ideogram: %q", got)
	}
	if pickImage(engine.Available{Checkpoints: []string{"minimax_h3_fl2va_pruned_int8_convrot.safetensors"}}) != "" {
		t.Error("no image model")
	}
}

// Viggle keeps its files under int8/ in the repository; they go to diffusion_models/ and any quantization counts.
func TestViggleAndControlGroups(t *testing.T) {
	root := t.TempDir()
	os.MkdirAll(filepath.Join(root, "diffusion_models", "viggle"), 0o755)
	os.WriteFile(filepath.Join(root, "diffusion_models", "viggle", "viggle_remake_swap_pruned_int4.safetensors"), nil, 0o644)
	states := map[string]GroupState{}
	for _, g := range GroupStates(modeldirs.Dirs{Main: root}) {
		states[g.ID] = g
	}
	swap, edit, ctl := states["swap"], states["vedit"], states["control"]
	if !swap.Complete || swap.Files[0].Found != filepath.Join("viggle", "viggle_remake_swap_pruned_int4.safetensors") {
		t.Errorf("swap: %+v", swap)
	}
	if edit.Complete || ctl.Complete {
		t.Error("edit and control should be missing")
	}
	if u := edit.Files[0].URL; u != "https://huggingface.co/Viggle/Viggle-Remake/resolve/main/int8/viggle_remake_edit_pruned_int8_convrot.safetensors" {
		t.Errorf("edit url %s", u)
	}
	lift := states["lift"].Files[0]
	if lift.Folder() != "latent_upscale_models" || !strings.HasSuffix(lift.URL, "/resolve/main/minimax_h3_latent_upscaler_3d_conv_v1/minimax_h3_latent_upscaler_3d_conv_v1_bf16.safetensors") {
		t.Errorf("lift: %s %s", lift.Folder(), lift.URL)
	}
	if states["ideogram"].Note == "" || len(states["seedvr2"].Files) != 2 {
		t.Error("ideogram note / seedvr2 files")
	}
	if edit.Files[0].Folder() != "diffusion_models" || ctl.Files[0].Folder() != "model_patches" {
		t.Errorf("folders %s %s", edit.Files[0].Folder(), ctl.Files[0].Folder())
	}
}
