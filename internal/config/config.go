// Package config holds the paths and machine settings of one workbench install.
//
// Settings come from the environment; local.env (in the install folder, never in git) fills any variable
// that is not already set: KEY=VALUE lines, ~ and $VARS expanded, a variable given on the command line
// always wins.
package config

import (
	"bufio"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"

	"github.com/moyuwangzi/tela-workbench/internal/modeldirs"
	"github.com/moyuwangzi/tela-workbench/internal/osutil"
)

// Config is everything the processes need to know about this machine. It is built once at start-up and
// never changed afterwards; user-editable settings (engine slots, AI providers) live in the database.
type Config struct {
	Root     string // the install folder (local.env, var/, outputs/)
	Var      string // var/: database, uploads, derived files, logs
	Outputs  string // outputs/: finished takes with their .json records
	Uploads  string // var/uploads: content-addressed materials
	Derived  string // var/derived: trimmed guides, frames, contact sheets
	Tmp      string // var/tmp: upload pieces, import work folders
	Guides   string // var/prompt_guides: MiniMax's official prompt guides
	ToolsDir string // var/tools: programs the workbench downloads itself (ffmpeg/)
	DBPath   string // var/workbench.db
	Socket   string // var/runner.sock: the runner's control API
	Projects string // var/projects: legacy project files (read by the migration only)
	Frontend string // a built web page on disk (WORKBENCH_FRONTEND); empty = the one embedded in the binary

	Port         int
	PublicURL    string
	AllowedHosts map[string]bool

	// UpdateCheck: look for a new release by itself (once a day, from the page); WORKBENCH_UPDATE_CHECK=off
	// stops that (checking by hand still works). UpdateAPI: where releases are looked up (tests).
	UpdateCheck bool
	UpdateAPI   string

	TelaURL     string
	TelaPort    int
	TelaKeyFile string
	TelaBin     string
	TelaWrapper string // TELA_WRAPPER: a command that stands in for tela (tests, special setups); "" = TelaCommand decides
	SIF         string
	Container   bool   // run tela inside the Apptainer image
	FFmpegDir   string // folder with ffmpeg and ffprobe; "" = use the image
	Models      string // TELA_MODELS: the main model folder (downloads go here)
	ComfyEnv    string // COMFYUI_MODELS as given: a ComfyUI models folder read too, "off", or "" = discover
	// ComfySetting reads the ComfyUI folder chosen in the page ("" = follow COMFYUI_MODELS, "off", or a
	// folder); set once the database is open, nil before
	ComfySetting func() string
	CPUs         string // taskset list for helper processes (upscaling); "" = every core
	TelaCPUs     string // taskset list for tela serve

	UpscalePython string // Python with requirements-upscale.txt, for the upscale.py the runner writes out

	LlamaURL          string
	LlamaEndpointFile string
	LlamaKeyFile      string

	HFToken      string
	CivitaiToken string

	// MemLimitBytes: the runner stops a job whose processes push the session past this (0 = no guard).
	MemLimitBytes int64
}

var envLine = regexp.MustCompile(`^\s*(?:export\s+)?([A-Za-z_][A-Za-z0-9_]*)=(.*)$`)

// LoadLocalEnv applies a local.env file to the process environment without overriding anything set.
func LoadLocalEnv(path string) error {
	f, err := os.Open(path)
	if err != nil {
		if os.IsNotExist(err) {
			return nil
		}
		return err
	}
	defer f.Close()
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		m := envLine.FindStringSubmatch(sc.Text())
		if m == nil {
			continue
		}
		if _, set := os.LookupEnv(m[1]); set {
			continue
		}
		os.Setenv(m[1], expand(parseValue(m[2])))
	}
	return sc.Err()
}

func parseValue(raw string) string {
	v := strings.TrimSpace(raw)
	if len(v) >= 2 && v[0] == v[len(v)-1] && (v[0] == '"' || v[0] == '\'') {
		return v[1 : len(v)-1]
	}
	if i := strings.Index(v, " #"); i >= 0 {
		v = strings.TrimRight(v[:i], " \t")
	}
	return v
}

func expand(v string) string {
	v = os.ExpandEnv(v)
	return ExpandHome(v)
}

// ExpandHome turns a leading ~ into the home folder.
func ExpandHome(p string) string {
	if p == "~" || strings.HasPrefix(p, "~/") {
		if home, err := os.UserHomeDir(); err == nil {
			return filepath.Join(home, strings.TrimPrefix(p, "~"))
		}
	}
	return p
}

func env(key, def string) string {
	if v, ok := os.LookupEnv(key); ok && strings.TrimSpace(v) != "" {
		return strings.TrimSpace(v)
	}
	return def
}

func isFile(p string) bool {
	st, err := os.Stat(p)
	return err == nil && st.Mode().IsRegular()
}

func executable(p string) bool {
	st, err := os.Stat(p)
	return err == nil && !st.IsDir() && (osutil.Windows || st.Mode()&0o111 != 0) // Windows has no exec bits
}

// Load reads local.env under root and builds the Config. It creates the data folders.
func Load(root string) (*Config, error) {
	root, err := filepath.Abs(root)
	if err != nil {
		return nil, err
	}
	if err := LoadLocalEnv(filepath.Join(root, "local.env")); err != nil {
		return nil, fmt.Errorf("local.env: %w", err)
	}
	home, _ := os.UserHomeDir()
	c := &Config{Root: root}
	c.Var = filepath.Join(root, "var")
	c.Outputs = filepath.Join(root, "outputs")
	c.Uploads = filepath.Join(c.Var, "uploads")
	c.Derived = filepath.Join(c.Var, "derived")
	c.Tmp = filepath.Join(c.Var, "tmp")
	c.Guides = filepath.Join(c.Var, "prompt_guides")
	c.ToolsDir = filepath.Join(c.Var, "tools")
	c.Projects = filepath.Join(c.Var, "projects")
	c.Frontend = ExpandHome(env("WORKBENCH_FRONTEND", ""))
	c.DBPath = env("WORKBENCH_DB", filepath.Join(c.Var, "workbench.db"))
	c.Socket = filepath.Join(c.Var, "runner.sock")
	for _, d := range []string{c.Var, c.Outputs, c.Uploads, c.Derived, c.Tmp, c.Guides} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			return nil, err
		}
	}

	c.Port, _ = strconv.Atoi(env("WORKBENCH_PORT", "7860"))
	if c.Port == 0 {
		c.Port = 7860
	}
	c.PublicURL = env("WORKBENCH_PUBLIC_URL", "")
	c.UpdateCheck = env("WORKBENCH_UPDATE_CHECK", "on") != "off"
	c.UpdateAPI = env("WORKBENCH_UPDATE_API", "")
	c.AllowedHosts = map[string]bool{}
	for _, h := range strings.Split(env("WORKBENCH_ALLOWED_HOSTS", "127.0.0.1,localhost"), ",") {
		if h = strings.TrimSpace(h); h != "" {
			c.AllowedHosts[h] = true
		}
	}
	if c.PublicURL != "" {
		c.AllowedHosts[HostOf(c.PublicURL)] = true
	}

	c.TelaPort, _ = strconv.Atoi(env("TELA_PORT", "8765"))
	c.TelaURL = strings.TrimRight(env("TELA_URL", fmt.Sprintf("http://127.0.0.1:%d", c.TelaPort)), "/")
	c.TelaKeyFile = env("TELA_KEY_FILE", filepath.Join(c.Var, "tela_api_key"))
	c.TelaWrapper = ExpandHome(env("TELA_WRAPPER", ""))
	c.TelaBin = env("TELA_BIN", "")
	if c.TelaBin == "" {
		if p, err := exec.LookPath("tela"); err == nil {
			c.TelaBin = p
		} else if osutil.Windows { // where tela's install.ps1 puts it
			c.TelaBin = filepath.Join(os.Getenv("LOCALAPPDATA"), "tela", "bin", "tela.exe")
		} else {
			c.TelaBin = filepath.Join(home, ".local/bin/tela")
		}
	}
	c.SIF = env("TELA_SIF", filepath.Join(home, ".local/share/tela/tela-ffmpeg.sif"))
	switch env("TELA_CONTAINER", "auto") {
	case "on":
		c.Container = true
	case "off":
		c.Container = false
	default:
		_, err := exec.LookPath("apptainer")
		c.Container = err == nil && isFile(c.SIF)
	}
	c.FFmpegDir = ffmpegDir(c.FFmpegManaged())
	c.Models = ExpandHome(env("TELA_MODELS", filepath.Join(home, ".tela", "models"))) // tela's own default
	c.ComfyEnv = env("COMFYUI_MODELS", "")
	c.CPUs = env("WORKBENCH_CPUS", "")
	c.TelaCPUs = env("TELA_CPUS", "")
	c.UpscalePython = env("WORKBENCH_PYTHON", map[bool]string{false: "python3", true: "python"}[osutil.Windows])

	c.LlamaURL = strings.TrimRight(env("LLAMA_URL", "http://127.0.0.1:8080/v1"), "/")
	c.LlamaEndpointFile = ExpandHome(env("LLAMA_ENDPOINT_FILE", ""))
	c.LlamaKeyFile = ExpandHome(env("LLAMA_KEY_FILE", filepath.Join(home, ".config/llama/api_key")))
	c.HFToken = env("HF_TOKEN", "")
	c.CivitaiToken = env("CIVITAI_TOKEN", "")

	if gb, err := strconv.ParseFloat(env("WORKBENCH_MEM_LIMIT_GB", "0"), 64); err == nil && gb > 0 {
		c.MemLimitBytes = int64(gb * (1 << 30))
	}
	return c, nil
}

// FFmpegManaged is where the 体检 page downloads ffmpeg and ffprobe.
func (c *Config) FFmpegManaged() string { return filepath.Join(c.ToolsDir, "ffmpeg") }

// ffmpegDir finds a host folder with both ffmpeg and ffprobe: TELA_FFMPEG_DIR first ("container" forces the
// Apptainer image), then PATH, then the one the workbench downloaded. Starting them directly takes ~0.05 s,
// through the image ~0.6 s per call.
func ffmpegDir(managed string) string {
	want := env("TELA_FFMPEG_DIR", "")
	if want == "container" {
		return ""
	}
	var cands []string
	if want != "" {
		cands = append(cands, ExpandHome(want))
	}
	if p, err := exec.LookPath("ffmpeg"); err == nil {
		cands = append(cands, filepath.Dir(p))
	}
	cands = append(cands, managed)
	for _, d := range cands {
		if executable(filepath.Join(d, osutil.Exe("ffmpeg"))) && executable(filepath.Join(d, osutil.Exe("ffprobe"))) {
			return d
		}
	}
	return ""
}

// HostOf returns the host name of a URL, without port.
func HostOf(u string) string {
	if i := strings.Index(u, "://"); i >= 0 {
		u = u[i+3:]
	}
	if i := strings.IndexByte(u, '/'); i >= 0 {
		u = u[:i]
	}
	if i := strings.LastIndexByte(u, ':'); i >= 0 && !strings.HasSuffix(u, "]") {
		u = u[:i]
	}
	return strings.Trim(u, "[]")
}

// ContainerOK reports whether the Apptainer image can stand in for host tools (ffmpeg).
func (c *Config) ContainerOK() bool {
	_, err := exec.LookPath("apptainer")
	return err == nil && isFile(c.SIF)
}

// TelaAPIKey is read lazily: the runner writes the key the first time it starts tela serve.
func (c *Config) TelaAPIKey() string {
	if v := os.Getenv("TELA_API_KEY"); v != "" {
		return v
	}
	b, err := os.ReadFile(c.TelaKeyFile)
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(b))
}

// TelaEnv is the environment for tela: this process's, plus what Load decided about tela (binary, image,
// container on / off, model folder), so tela and a TELA_WRAPPER see the same values as the runner.
func (c *Config) TelaEnv() []string {
	container := "off"
	if c.Container {
		container = "on"
	}
	return append(os.Environ(), "TELA_BIN="+c.TelaBin, "TELA_SIF="+c.SIF, "TELA_CONTAINER="+container,
		"TELA_MODELS="+c.Models, "COMFYUI_MODELS="+c.comfyForTela())
}

// Comfy is the ComfyUI models folder read besides the main one, and where that choice came from.
func (c *Config) Comfy() modeldirs.Choice {
	setting := ""
	if c.ComfySetting != nil {
		setting = c.ComfySetting()
	}
	return modeldirs.Resolve(setting, c.ComfyEnv)
}

// ModelDirs are the model roots: the main folder, then the ComfyUI one.
func (c *Config) ModelDirs() modeldirs.Dirs {
	return modeldirs.Dirs{Main: c.Models, Extra: func() string { return c.Comfy().Path }}
}

// comfyForTela is COMFYUI_MODELS for tela: the folder in use, or "off" so tela does not find another one
// by itself that the page does not show.
func (c *Config) comfyForTela() string {
	if p := c.ModelDirs().Comfy(); p != "" {
		return p
	}
	return "off"
}

// TelaVars is what TelaEnv adds to an environment (for helpers that start from ChildEnv).
func (c *Config) TelaVars() []string { return c.TelaEnv()[len(os.Environ()):] }

// TelaCommand is the command line that runs tela with args: TELA_WRAPPER when it is set, else the binary
// inside the Apptainer image (Container on), else the binary itself.
func (c *Config) TelaCommand(args ...string) []string {
	var cmd []string
	switch {
	case c.TelaWrapper != "":
		cmd = []string{c.TelaWrapper}
	case c.Container:
		cmd = []string{"apptainer", "exec", "--nv", "-B", c.Models, "--env", "TELA_MODELS=" + c.Models}
		if p := c.ModelDirs().Comfy(); p != "" {
			cmd = append(cmd, "-B", p)
		}
		for _, d := range c.ContainerBinds() { // upscaling reads and writes works directly
			cmd = append(cmd, "-B", d)
		}
		cmd = append(cmd, "--env", "COMFYUI_MODELS="+c.comfyForTela(), c.SIF, c.TelaBin)
	default:
		cmd = []string{c.TelaBin}
	}
	return append(cmd, args...)
}

// ContainerBinds are the workbench's own folders a program in the Apptainer image must see: the works
// folder and var/ (uploads, trimmed guides, frames), when they are outside the home folder, which Apptainer
// mounts by itself (a works folder chosen in 设置 › 作品文件夹 is often elsewhere). Only folders that exist:
// a missing one would stop the container.
func (c *Config) ContainerBinds() []string {
	home, _ := os.UserHomeDir()
	if home != "" {
		home = realPath(home)
	}
	var out []string
	for _, d := range []string{c.Outputs, c.Var} {
		if st, err := os.Stat(d); err != nil || !st.IsDir() {
			continue
		}
		r := realPath(d)
		if home != "" && inside(r, home) {
			continue
		}
		dup := false
		for _, o := range out {
			dup = dup || inside(r, realPath(o))
		}
		if !dup {
			out = append(out, d)
		}
	}
	return out
}

func realPath(p string) string {
	if r, err := filepath.EvalSymlinks(p); err == nil {
		return r
	}
	return filepath.Clean(p)
}

// inside: p is dir or below it.
func inside(p, dir string) bool {
	rel, err := filepath.Rel(dir, p)
	return err == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator))
}

// TelaProblem says why tela cannot be started with these settings, "" when nothing is missing.
func (c *Config) TelaProblem() string {
	switch {
	case c.TelaWrapper != "":
		return ""
	case c.Container:
		if _, err := exec.LookPath("apptainer"); err != nil {
			return "TELA_CONTAINER=on，但这台电脑上没有 apptainer"
		}
		if !isFile(c.SIF) {
			return fmt.Sprintf("没找到 tela 的容器镜像 %s：在 local.env 里设置 TELA_SIF", c.SIF)
		}
	case !executable(c.TelaBin):
		return fmt.Sprintf("没找到 tela（%s）：先安装 tela，或在 local.env 里设置 TELA_BIN", c.TelaBin)
	}
	return ""
}

// DefaultRoot is the install folder when none is given: WORKBENCH_ROOT, else the folder above the binary's
// bin/ (a source checkout), else ~/TelaWorkbench (a downloaded binary keeps its data in one place, wherever
// the binary itself is kept or replaced).
func DefaultRoot() string {
	if r := strings.TrimSpace(os.Getenv("WORKBENCH_ROOT")); r != "" {
		return ExpandHome(r)
	}
	if exe, err := os.Executable(); err == nil {
		if exe, err := filepath.EvalSymlinks(exe); err == nil && filepath.Base(filepath.Dir(exe)) == "bin" {
			return filepath.Dir(filepath.Dir(exe))
		}
	}
	if home, err := os.UserHomeDir(); err == nil {
		return filepath.Join(home, "TelaWorkbench")
	}
	wd, _ := os.Getwd()
	return wd
}

// PortFile holds the port the running web process listens on (it may differ from Port: see `workbench open`).
func (c *Config) PortFile() string { return filepath.Join(c.Var, "web.port") }

// LivePort is the running web process's port, from PortFile, else the configured one.
func (c *Config) LivePort() int {
	if b, err := os.ReadFile(c.PortFile()); err == nil {
		if p, err := strconv.Atoi(strings.TrimSpace(string(b))); err == nil && p > 0 {
			return p
		}
	}
	return c.Port
}

// Pinned prefixes a command with taskset when a CPU list is given and taskset exists.
func Pinned(cpus string, cmd []string) []string {
	if cpus == "" {
		return cmd
	}
	if _, err := exec.LookPath("taskset"); err != nil {
		return cmd
	}
	return append([]string{"taskset", "-c", cpus}, cmd...)
}

// CPUCount is how many cores a taskset list names ("0-3,6" → 5); 0 for an empty list.
func CPUCount(cpus string) int {
	n := 0
	for _, part := range strings.Split(cpus, ",") {
		part = strings.TrimSpace(part)
		if part == "" {
			continue
		}
		a, b, found := strings.Cut(part, "-")
		if !found {
			n++
			continue
		}
		lo, err1 := strconv.Atoi(a)
		hi, err2 := strconv.Atoi(b)
		if err1 == nil && err2 == nil && hi >= lo {
			n += hi - lo + 1
		}
	}
	return n
}

// ChildEnv is the environment for heavy helpers: as many OpenMP threads as pinned cores.
func ChildEnv(cpus string) []string {
	out := make([]string, 0, len(os.Environ())+1)
	for _, kv := range os.Environ() {
		if !strings.HasPrefix(kv, "OMP_NUM_THREADS=") {
			out = append(out, kv)
		}
	}
	if n := CPUCount(cpus); n > 0 {
		out = append(out, fmt.Sprintf("OMP_NUM_THREADS=%d", n))
	}
	return out
}

// DefaultOutputs is the works folder when none is chosen: outputs/ in the install folder.
func (c *Config) DefaultOutputs() string { return filepath.Join(c.Root, "outputs") }

// UseOutputs points the works folder at the one chosen in the settings ("" keeps the default). Both
// processes call it at start-up, before anything reads Outputs.
func (c *Config) UseOutputs(dir string) {
	if dir == "" {
		return
	}
	c.Outputs = dir
	os.MkdirAll(dir, 0o755)
}
