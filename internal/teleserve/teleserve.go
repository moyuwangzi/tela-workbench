// Package teleserve starts and stops the persistent `tela serve` (directly, or in the Apptainer image: see
// config.TelaCommand). It replaces the old scripts/tela_serve.sh.
//
// tela serve takes LoRAs only at start-up (the checkpoint can change per request), so switching to a slot
// with other LoRAs means a restart. The engine runs in its own process group and outlives the runner: a
// restarted runner finds it again through var/tela_serve.pid.
package teleserve

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/moyuwangzi/tela-workbench/internal/config"
	"github.com/moyuwangzi/tela-workbench/internal/media"
	"github.com/moyuwangzi/tela-workbench/internal/osutil"
	"github.com/moyuwangzi/tela-workbench/internal/settings"
)

// Pair is what the engine is started with.
type Pair struct {
	Checkpoint string
	Lora       string // "none" for no LoRA
	Styles     []settings.Style
	// IdleUnload: free the GPU after this many quiet seconds (tela reloads on the next request); 0 = never.
	// Only for a tela that has it (engine.TelaIdleUnload): an older one refuses the flag and does not start.
	IdleUnload int
}

// Manager runs one tela serve.
type Manager struct {
	Cfg *config.Config
	// StopWait is how long a stop waits for the engine to exit before killing it.
	StopWait time.Duration

	verMu  sync.Mutex
	ver    string
	verKey string
}

// Version is what `tela --version` says ("0.6.1"), "" when it cannot tell. It runs again only when the tela
// file changes (an update), so a start does not wait on it every time.
func (m *Manager) Version() string {
	m.verMu.Lock()
	defer m.verMu.Unlock()
	key := m.Cfg.TelaBin + "|" + m.Cfg.TelaWrapper
	if st, err := os.Stat(m.Cfg.TelaBin); err == nil {
		key += "|" + st.ModTime().String() + "|" + strconv.FormatInt(st.Size(), 10)
	}
	if key == m.verKey && m.ver != "" {
		return m.ver
	}
	if m.Cfg.TelaProblem() != "" {
		return ""
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	cmd := m.Cfg.TelaCommand("--version")
	x := exec.CommandContext(ctx, cmd[0], cmd[1:]...)
	x.Env = m.Cfg.TelaEnv()
	out, _ := x.Output()
	m.ver, m.verKey = "", key
	if v := reVersion.FindString(string(out)); v != "" {
		m.ver = v
	}
	return m.ver
}

var reVersion = regexp.MustCompile(`\b\d+\.\d+\.\d+\b`)

func (m *Manager) pidFile() string { return filepath.Join(m.Cfg.Var, "tela_serve.pid") }

// LogFile is where tela serve writes.
func (m *Manager) LogFile() string { return filepath.Join(m.Cfg.Var, "tela_serve.log") }

// PID is the running engine's process id, 0 when it is not running.
func (m *Manager) PID() int {
	b, err := os.ReadFile(m.pidFile())
	if err != nil {
		return 0
	}
	pid, err := strconv.Atoi(strings.TrimSpace(string(b)))
	if err != nil || pid <= 0 {
		return 0
	}
	if !osutil.Alive(pid) { // a zombie (exited, not yet reaped) is not running
		return 0
	}
	return pid
}

// Running reports whether the engine process is alive (cheap, no request).
func (m *Manager) Running() bool { return m.PID() != 0 }

// ensureKey writes the API key file on first start (tela needs one because local paths are allowed).
func (m *Manager) ensureKey() error {
	if st, err := os.Stat(m.Cfg.TelaKeyFile); err == nil && st.Size() > 0 {
		return nil
	}
	b := make([]byte, 24)
	rand.Read(b)
	key := strings.NewReplacer("/", "", "+", "", "=", "").Replace(base64.StdEncoding.EncodeToString(b))
	return os.WriteFile(m.Cfg.TelaKeyFile, []byte(key), 0o600)
}

func (m *Manager) loraPath(name string) string {
	if filepath.IsAbs(name) {
		return name
	}
	if p := m.Cfg.ModelDirs().Find("loras", name); p != "" {
		return p
	}
	return filepath.Join(m.Cfg.Models, "loras", name)
}

// findFirst is the alphabetically first file under dir (links followed) whose name matches one of the
// patterns, tried in order.
func findFirst(dir string, patterns ...string) string {
	var files []string
	var walk func(string, int)
	walk = func(d string, depth int) {
		if depth > 8 {
			return
		}
		entries, err := os.ReadDir(d)
		if err != nil {
			return
		}
		for _, e := range entries {
			p := filepath.Join(d, e.Name())
			st, err := os.Stat(p)
			if err != nil {
				continue
			}
			if st.IsDir() {
				walk(p, depth+1)
			} else {
				files = append(files, p)
			}
		}
	}
	walk(dir, 0)
	sort.Strings(files)
	for _, pat := range patterns {
		for _, f := range files {
			if ok, _ := filepath.Match(pat, filepath.Base(f)); ok {
				return f
			}
		}
	}
	return ""
}

// findFirstIn is findFirst over sub/ of each root in turn.
func findFirstIn(roots []string, sub string, patterns ...string) string {
	for _, r := range roots {
		if f := findFirst(filepath.Join(r, sub), patterns...); f != "" {
			return f
		}
	}
	return ""
}

// Args are the arguments of `tela serve` for a pair.
func (m *Manager) Args(p Pair) []string {
	ck := p.Checkpoint
	// tela finds bare names only at the top of each model folder: one kept in a subfolder goes by full path
	dirs := m.Cfg.ModelDirs()
	if strings.Contains(ck, "/") && !filepath.IsAbs(ck) {
		if p := dirs.Find("diffusion_models", ck); p != "" {
			ck = p
		} else {
			ck = filepath.Join(m.Cfg.Models, "diffusion_models", ck)
		}
	} else {
		ck = dirs.Ref("diffusion_models", ck) // only in the ComfyUI folder: by full path
	}
	args := []string{"serve", "--listen", "127.0.0.1:" + strconv.Itoa(m.Cfg.TelaPort), "--checkpoint", ck,
		"--allow-local-paths", "--api-key-file", m.Cfg.TelaKeyFile}
	var run []string
	if extra := os.Getenv("TELA_SERVE_ARGS"); extra != "" { // replaces the LoRA arguments (experiments by hand)
		run = strings.Fields(extra)
	} else {
		if p.Lora != "" && p.Lora != "none" {
			run = append(run, "--lora", m.loraPath(p.Lora)+":1.0")
		}
		for _, st := range p.Styles {
			if st.File != "" {
				run = append(run, "--lora", m.loraPath(st.File)+":"+media.G(st.Strength))
			}
		}
		if len(run) == 0 {
			run = []string{"--lora", "none"}
		}
	}
	// Ideogram 4.6 needs its own Qwen3-VL-8B text encoder and Flux.2 VAE; in a subfolder tela can't
	// discover them, so name them (INT8 text encoder preferred)
	if strings.Contains(strings.ToLower(p.Checkpoint), "ideogram") {
		if te := findFirstIn(dirs.Roots(), "text_encoders", "qwen3vl_8b*int8*.safetensors", "qwen3vl_8b*.safetensors"); te != "" {
			run = append(run, "--text-encoder", te)
		}
		if vae := findFirstIn(dirs.Roots(), "vae", "flux2-vae*.safetensors"); vae != "" {
			run = append(run, "--vae", vae)
		}
	}
	if p.IdleUnload > 0 {
		run = append(run, "--idle-unload-seconds", strconv.Itoa(p.IdleUnload))
	}
	return append(args, run...)
}

// Start launches the engine with a pair unless it is already running (then it says so and does nothing).
func (m *Manager) Start(p Pair) (started bool, err error) {
	if pid := m.PID(); pid != 0 {
		return false, nil
	}
	if why := m.Cfg.TelaProblem(); why != "" {
		return false, errors.New(why)
	}
	if err := m.ensureKey(); err != nil {
		return false, err
	}
	logf, err := os.Create(m.LogFile())
	if err != nil {
		return false, err
	}
	defer logf.Close()
	cmd := config.Pinned(m.Cfg.TelaCPUs, m.Cfg.TelaCommand(m.Args(p)...))
	c := exec.Command(cmd[0], cmd[1:]...)
	c.Stdout, c.Stderr = logf, logf
	c.Env = m.Cfg.TelaEnv()
	osutil.Detach(c) // its own session: outlives the runner, stops as a group
	if err := c.Start(); err != nil {
		return false, err
	}
	go c.Wait() // reap it if it exits while this runner lives
	if err := os.WriteFile(m.pidFile(), []byte(strconv.Itoa(c.Process.Pid)), 0o644); err != nil {
		return true, err
	}
	return true, nil
}

// Stop ends the engine (its whole process group): TERM, then KILL after StopWait. False when it was not running.
func (m *Manager) Stop() bool {
	pid := m.PID()
	defer os.Remove(m.pidFile())
	if pid == 0 {
		return false
	}
	osutil.TerminateGroup(pid)
	wait := m.StopWait
	if wait == 0 {
		wait = 30 * time.Second
	}
	for deadline := time.Now().Add(wait); time.Now().Before(deadline); time.Sleep(200 * time.Millisecond) {
		if m.PID() == 0 {
			return true
		}
	}
	osutil.KillGroup(pid)
	return true
}

// LogTail is the last n lines of the engine's log.
func (m *Manager) LogTail(n int) string {
	b, err := os.ReadFile(m.LogFile())
	if err != nil {
		return ""
	}
	lines := strings.Split(strings.TrimRight(string(b), "\n"), "\n")
	if len(lines) > n {
		lines = lines[len(lines)-n:]
	}
	return strings.Join(lines, "\n")
}
