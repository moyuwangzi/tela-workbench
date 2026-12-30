// Package daemon starts, finds and stops the workbench's background processes (`workbench web`,
// `workbench runner`): each runs in its own session, writes var/<name>.log and is found again through
// var/<name>.pid. It replaces the old scripts/run.sh.
package daemon

import (
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/moyuwangzi/tela-workbench/internal/osutil"
)

// Proc is one background process of an install.
type Proc struct {
	Root string // the install folder, passed as --root
	Var  string // where the pid and log files go
	Name string // "web" or "runner": the subcommand
	Exe  string // the binary to start ("" = this one)
}

// New describes the process name of the install at root (var/ under it).
func New(root, varDir, name string) *Proc { return &Proc{Root: root, Var: varDir, Name: name} }

// PidFile is var/<name>.pid.
func (p *Proc) PidFile() string { return filepath.Join(p.Var, p.Name+".pid") }

// LogFile is var/<name>.log.
func (p *Proc) LogFile() string { return filepath.Join(p.Var, p.Name+".log") }

// PID is the running process's id, 0 when it is not running. A pid reused by another program does not
// count: the process must be this install's `--root <root> <name>`.
func (p *Proc) PID() int {
	b, err := os.ReadFile(p.PidFile())
	if err != nil {
		return 0
	}
	pid, err := strconv.Atoi(strings.TrimSpace(string(b)))
	if err != nil || pid <= 0 || !osutil.Alive(pid) {
		return 0
	}
	if argv, ok := osutil.CmdLine(pid); ok {
		if !IsOurs(argv, p.Root, p.Name) {
			return 0
		}
		return pid
	}
	// Windows: the command line of another process is not readable; the program must at least be ours
	if !strings.EqualFold(osutil.ImageName(pid), filepath.Base(p.exe())) {
		return 0
	}
	return pid
}

// IsOurs reports whether a command line is `… --root <root> <name> …`.
func IsOurs(argv []string, root, name string) bool {
	for i := 1; i+2 < len(argv); i++ {
		if argv[i] == "--root" && argv[i+1] == root {
			return argv[i+2] == name
		}
	}
	return false
}

// Crashed reports a process that was started and not stopped (its pid file is still there) but is gone.
func (p *Proc) Crashed() bool {
	_, err := os.Stat(p.PidFile())
	return err == nil && p.PID() == 0
}

// Start runs `<exe> --root <root> <name> <args…>` in its own session unless it is already running.
// The previous log is kept as <name>.log.1 (a crash stays readable one start longer).
func (p *Proc) Start(args ...string) (pid int, already bool, err error) {
	if pid := p.PID(); pid != 0 {
		return pid, true, nil
	}
	exe := p.exe()
	if err := os.MkdirAll(p.Var, 0o755); err != nil {
		return 0, false, err
	}
	log := p.LogFile()
	if _, err := os.Stat(log); err == nil {
		os.Rename(log, log+".1")
	}
	f, err := os.OpenFile(log, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o644)
	if err != nil {
		return 0, false, err
	}
	defer f.Close()
	devnull, err := os.Open(os.DevNull)
	if err != nil {
		return 0, false, err
	}
	defer devnull.Close()
	c := exec.Command(exe, append([]string{"--root", p.Root, p.Name}, args...)...)
	c.Stdin, c.Stdout, c.Stderr = devnull, f, f
	c.Dir = p.Root
	osutil.Detach(c) // outlives this command, its terminal and a closed tray
	if err := c.Start(); err != nil {
		return 0, false, err
	}
	pid = c.Process.Pid
	go c.Wait() // reaped if it exits while this process lives (the tray restarting it)
	if err := os.WriteFile(p.PidFile(), []byte(strconv.Itoa(pid)), 0o644); err != nil {
		return pid, false, err
	}
	// for a moment after the start the system still shows no command line for it (or this program's), and PID
	// would call it dead: wait until it is recognised, or gone
	for i := 0; i < 100 && osutil.Alive(pid) && p.PID() == 0; i++ {
		time.Sleep(10 * time.Millisecond)
	}
	return pid, false, nil
}

// Stop sends TERM and waits up to wait, then KILL. was: it was running; killed: it had to be killed.
// The pid file goes first, so a watcher (the tray) never takes the exit for a crash.
func (p *Proc) Stop(wait time.Duration) (was, killed bool) {
	pid := p.PID()
	os.Remove(p.PidFile())
	if pid == 0 {
		return false, false
	}
	osutil.Terminate(pid)
	for deadline := time.Now().Add(wait); time.Now().Before(deadline); time.Sleep(100 * time.Millisecond) {
		if !osutil.Alive(pid) {
			return true, false
		}
	}
	osutil.Kill(pid)
	return true, true
}

// exe is the program started for this process: Exe, else this one.
func (p *Proc) exe() string {
	if p.Exe != "" {
		return p.Exe
	}
	exe, _ := os.Executable()
	return exe
}

// Alive waits up to d for a process just started to still be running (one that cannot start, e.g. a second
// runner or a broken database, exits at once).
func (p *Proc) Alive(d time.Duration) bool {
	time.Sleep(d)
	return p.PID() != 0
}

// LogTail is the last n lines of the log.
func (p *Proc) LogTail(n int) string { return Tail(p.LogFile(), n) }

// Tail is the last n lines of a file ("" when it cannot be read).
func Tail(path string, n int) string {
	b, err := os.ReadFile(path)
	if err != nil {
		return ""
	}
	lines := strings.Split(strings.TrimRight(string(b), "\n"), "\n")
	if len(lines) > n {
		lines = lines[len(lines)-n:]
	}
	return strings.Join(lines, "\n")
}

// WaitHTTP polls url until it answers 2xx, the process dies, or timeout passes.
func (p *Proc) WaitHTTP(url string, timeout time.Duration) bool {
	client := &http.Client{Timeout: 2 * time.Second}
	for deadline := time.Now().Add(timeout); time.Now().Before(deadline); time.Sleep(300 * time.Millisecond) {
		if r, err := client.Get(url); err == nil {
			r.Body.Close()
			if r.StatusCode < 300 {
				return true
			}
		}
		if p.PID() == 0 {
			return false
		}
	}
	return false
}
