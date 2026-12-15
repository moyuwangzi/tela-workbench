package main

import (
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"path/filepath"
	"strconv"
	"time"

	"github.com/moyuwangzi/tela-workbench/internal/config"
	"github.com/moyuwangzi/tela-workbench/internal/daemon"
	"github.com/moyuwangzi/tela-workbench/internal/model"
	"github.com/moyuwangzi/tela-workbench/internal/store"
	"github.com/moyuwangzi/tela-workbench/internal/teleserve"
)

// stopWait is how long a stop waits for web / runner before killing them (the runner fails a running job
// cleanly within this).
const stopWait = 30 * time.Second

// ctl starts, stops and watches one install's background processes (what scripts/run.sh did).
type ctl struct {
	cfg               *config.Config
	web, runner, tray *daemon.Proc
	force             bool
	out               io.Writer
}

func newCtl(root string) (*ctl, error) {
	cfg, err := config.Load(root)
	if err != nil {
		return nil, err
	}
	c := &ctl{cfg: cfg, out: os.Stdout,
		web:    daemon.New(cfg.Root, cfg.Var, "web"),
		runner: daemon.New(cfg.Root, cfg.Var, "runner"),
		tray:   daemon.New(cfg.Root, cfg.Var, "tray")}
	for _, p := range []*daemon.Proc{c.web, c.runner, c.tray} {
		p.Exe = installExe // after an update: the new program at the same path, not this one
	}
	return c, nil
}

// restartMarker exists while a restart runs: the tray does not take the moment both are down for a quit.
func (c *ctl) restartMarker() string { return filepath.Join(c.cfg.Var, "restarting") }

// restarting: a restart is under way (a marker older than 2 minutes is a restart that died).
func (c *ctl) restarting() bool {
	st, err := os.Stat(c.restartMarker())
	return err == nil && time.Since(st.ModTime()) < 2*time.Minute
}

func (c *ctl) say(format string, args ...any) { fmt.Fprintf(c.out, format+"\n", args...) }

// jobs counts running and queued jobs, from the database (whether or not the processes run).
func (c *ctl) jobs() (running, queued int, err error) {
	db, err := store.Open(c.cfg.DBPath)
	if err != nil {
		return 0, 0, err
	}
	defer db.Close()
	r, err := db.JobsWithStatus(model.Running)
	if err != nil {
		return 0, 0, err
	}
	q, err := db.JobsWithStatus(model.Queued)
	return len(r), len(q), err
}

// errBusy: jobs are queued or running and --force was not given.
var errBusy = errors.New("jobs queued or running")

// checkQueue refuses to touch the runner or the engine while there is work, unless --force.
func (c *ctl) checkQueue(what string) error {
	running, queued, err := c.jobs()
	if err != nil {
		return fmt.Errorf("could not read the queue: %w", err)
	}
	if running+queued > 0 && !c.force {
		fmt.Fprintf(os.Stderr, "%d job(s) queued or running (%d running, %d queued): not stopping the %s.\n"+
			"Wait for them, cancel them in the page, or add --force.\n", running+queued, running, queued, what)
		return errBusy
	}
	return nil
}

func (c *ctl) engine() *teleserve.Manager {
	return &teleserve.Manager{Cfg: c.cfg, StopWait: 30 * time.Second}
}

// startRunner starts the runner and checks it did not exit at once (another runner, a broken database).
func (c *ctl) startRunner() error {
	pid, already, err := c.runner.Start()
	if err != nil {
		return err
	}
	if already {
		c.say("runner: already running (pid %d)", pid)
		return nil
	}
	if !c.runner.Alive(500 * time.Millisecond) {
		return fmt.Errorf("runner: exited right away. Last lines of %s:\n%s", c.runner.LogFile(), c.runner.LogTail(15))
	}
	c.say("runner: started (pid %d)", pid)
	return nil
}

// startWeb starts the page on port and waits until it answers.
func (c *ctl) startWeb(port int) error {
	pid, already, err := c.web.Start("--port", strconv.Itoa(port))
	if err != nil {
		return err
	}
	if already {
		c.say("web: already running (pid %d)", pid)
		return nil
	}
	c.say("web: started (pid %d)", pid)
	if !c.web.WaitHTTP(fmt.Sprintf("http://127.0.0.1:%d/api/status", port), 30*time.Second) {
		return fmt.Errorf("web: not answering on port %d. Last lines of %s:\n%s", port, c.web.LogFile(), c.web.LogTail(15))
	}
	return nil
}

func (c *ctl) stopProc(p *daemon.Proc) {
	switch was, killed := p.Stop(stopWait); {
	case !was:
		c.say("%s: not running", p.Name)
	case killed:
		c.say("%s: killed (did not stop in %s)", p.Name, stopWait)
	default:
		c.say("%s: stopped", p.Name)
	}
}

// stopTray ends the tray icon unless this process is the tray (it quits by itself then).
func (c *ctl) stopTray() {
	if pid := c.tray.PID(); pid != 0 && pid != os.Getpid() {
		c.tray.Stop(5 * time.Second)
	}
}

// stopAll stops the tray, the page, the runner and the engine, after the queue check.
func (c *ctl) stopAll() error {
	if c.runner.PID() != 0 || c.engine().Running() {
		if err := c.checkQueue("runner and the engine"); err != nil {
			return err
		}
	}
	c.stopTray() // first: it would restart what stops next
	c.stopProc(c.web)
	c.stopProc(c.runner)
	if c.engine().Running() {
		stopEngine(c.cfg)
		c.say("engine: stopped")
	}
	return nil
}

func (c *ctl) urls(port int) {
	c.say("  local:   http://127.0.0.1:%d/", port)
	if c.cfg.PublicURL != "" {
		c.say("  remote:  %s", c.cfg.PublicURL)
	}
}

func (c *ctl) status() {
	if pid := c.web.PID(); pid != 0 {
		c.say("web:     running (pid %d), port %d", pid, c.cfg.LivePort())
	} else {
		c.say("web:     not running")
	}
	if pid := c.runner.PID(); pid != 0 {
		c.say("runner:  running (pid %d)", pid)
	} else {
		c.say("runner:  not running")
	}
	if pid := c.engine().PID(); pid != 0 {
		c.say("engine:  running (pid %d, %s)", pid, c.cfg.TelaURL)
	} else {
		c.say("engine:  not running")
	}
	if running, queued, err := c.jobs(); err == nil {
		c.say("queue:   %d running, %d queued", running, queued)
	}
	if pid := c.tray.PID(); pid != 0 {
		c.say("tray:    running (pid %d)", pid)
	}
	c.say("data:    %s", c.cfg.Root)
	if c.web.PID() != 0 {
		c.urls(c.cfg.LivePort())
	}
}

// portFree reports whether nothing listens on 127.0.0.1:port.
func portFree(port int) bool {
	ln, err := net.Listen("tcp", net.JoinHostPort("127.0.0.1", strconv.Itoa(port)))
	if err != nil {
		return false
	}
	ln.Close()
	return true
}

// choosePort is the port for a new page: the configured one, or (only when WORKBENCH_PORT was not set and
// that one is taken by some other program) the next free one.
func (c *ctl) choosePort() int {
	if portFree(c.cfg.Port) {
		return c.cfg.Port
	}
	if _, set := os.LookupEnv("WORKBENCH_PORT"); set {
		return c.cfg.Port // the user asked for it: fail with the reason rather than move
	}
	for p := c.cfg.Port + 1; p < c.cfg.Port+50; p++ {
		if portFree(p) {
			return p
		}
	}
	return c.cfg.Port
}

func runCtl(root, cmd string, args []string) int {
	c, err := newCtl(root)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	var pos []string
	for _, a := range args {
		if a == "--force" {
			c.force = true
		} else {
			pos = append(pos, a)
		}
	}
	what := "all"
	if len(pos) > 0 {
		what = pos[0]
	}
	fail := func(err error) int {
		if !errors.Is(err, errBusy) {
			fmt.Fprintln(os.Stderr, err)
		}
		return 1
	}
	switch cmd {
	case "status":
		c.status()
	case "start":
		if err := c.startRunner(); err != nil {
			return fail(err)
		}
		port := c.cfg.LivePort()
		if c.web.PID() == 0 {
			port = c.cfg.Port
		}
		if err := c.startWeb(port); err != nil {
			return fail(err)
		}
		c.urls(port)
	case "stop":
		switch what {
		case "web":
			c.stopProc(c.web)
		case "runner":
			if c.runner.PID() != 0 {
				if err := c.checkQueue("runner"); err != nil {
					return fail(err)
				}
			}
			c.stopProc(c.runner)
		case "engine":
			if !c.engine().Running() {
				c.say("engine: not running")
				return 0
			}
			if err := c.checkQueue("engine"); err != nil {
				return fail(err)
			}
			stopEngine(c.cfg)
			c.say("engine: stopped")
		case "all":
			if err := c.stopAll(); err != nil {
				return fail(err)
			}
		default:
			fmt.Fprintln(os.Stderr, "usage: workbench stop [web|runner|engine] [--force]")
			return 2
		}
	case "restart":
		os.WriteFile(c.restartMarker(), nil, 0o644)
		defer os.Remove(c.restartMarker())
		port := c.cfg.LivePort()
		if c.web.PID() == 0 {
			port = c.cfg.Port
		}
		if what == "runner" || what == "all" {
			if c.runner.PID() != 0 {
				if err := c.checkQueue("runner"); err != nil {
					return fail(err)
				}
			}
		}
		switch what {
		case "web":
			c.stopProc(c.web)
			if err := c.startWeb(port); err != nil {
				return fail(err)
			}
			c.urls(port)
		case "runner":
			c.stopProc(c.runner)
			if err := c.startRunner(); err != nil {
				return fail(err)
			}
		case "all":
			c.stopProc(c.web)
			c.stopProc(c.runner)
			if err := c.startRunner(); err != nil {
				return fail(err)
			}
			if err := c.startWeb(port); err != nil {
				return fail(err)
			}
			c.urls(port)
		default:
			fmt.Fprintln(os.Stderr, "usage: workbench restart [web|runner] [--force]")
			return 2
		}
	case "log":
		n := 50
		if len(pos) > 1 {
			if v, err := strconv.Atoi(pos[1]); err == nil && v > 0 {
				n = v
			}
		}
		var path string
		switch what {
		case "all", "web":
			path = c.web.LogFile()
		case "runner":
			path = c.runner.LogFile()
		case "tray":
			path = c.tray.LogFile()
		case "engine":
			path = filepath.Join(c.cfg.Var, "tela_serve.log")
		default:
			fmt.Fprintln(os.Stderr, "usage: workbench log [web|runner|engine|tray] [lines]")
			return 2
		}
		if t := daemon.Tail(path, n); t != "" {
			fmt.Println(t)
		} else {
			fmt.Fprintf(os.Stderr, "no log yet (%s)\n", path)
		}
	}
	return 0
}
