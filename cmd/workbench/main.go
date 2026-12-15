// Command workbench is the Tela studio. Run without a command (a double click, the app menu) it starts
// what is not running and opens the browser; `workbench web` serves the pages and API, `workbench runner`
// runs the render queue, `workbench start|stop|status` manage both. All read one install folder (--root,
// default: config.DefaultRoot).
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"net"
	"net/http"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"strconv"
	"syscall"
	"time"

	"github.com/moyuwangzi/tela-workbench/internal/config"
	"github.com/moyuwangzi/tela-workbench/internal/guides"
	"github.com/moyuwangzi/tela-workbench/internal/legacy"
	"github.com/moyuwangzi/tela-workbench/internal/model"
	"github.com/moyuwangzi/tela-workbench/internal/osutil"
	"github.com/moyuwangzi/tela-workbench/internal/runner"
	"github.com/moyuwangzi/tela-workbench/internal/store"
	"github.com/moyuwangzi/tela-workbench/internal/teleserve"
	"github.com/moyuwangzi/tela-workbench/internal/web"
)

// version is set at build time (-ldflags "-X main.version=…").
var version = "dev"

func usage() {
	fmt.Fprintf(os.Stderr, `usage: workbench [--root DIR] [command]

  (no command)          start what is not running, open the browser, show the tray icon (same as: open)
  start                 start the runner and the page in the background; print the addresses
  stop [web|runner|engine] [--force]
                        stop them (default: all three, and the tray icon)
  restart [web|runner] [--force]
                        restart them (default: both)
  status                what runs, the queue, the addresses
  log [web|runner|engine|tray] [lines]
  quit                  stop everything, with a desktop notification (the app menu's 「停止」)
  shortcut install [--desktop] | remove
                        the app-menu entry (and a desktop icon); 'open' adds the menu entry on first use

  web [--port N]        run the page and the API on 127.0.0.1 in the foreground
  runner                run the render queue (it starts and stops tela serve) in the foreground
  tela <args…>          run tela with this install's settings (directly or in the Apptainer image)
  fetch-guides          download MiniMax's official prompt guides (the page does it by itself when missing)
  migrate [--from DIR]  import the old workbench's JSON files (default DIR: <root>/var); they are left as they are
  queue [-n]            how many jobs are running and queued (-n: just the total)
  engine status|stop [--force]
  update [--check | --rollback]
                        install the latest release in place of this program and restart (refuses while jobs
                        are queued or running); --check only looks; --rollback goes back to the previous one
  version

Stopping or restarting the runner or the engine refuses while jobs are queued or running (a running job would
fail, queued ones would wait); --force does it anyway. Restarting only the page never touches a job.
The install folder: --root, else WORKBENCH_ROOT, else the folder above bin/ when the binary is in one, else
~/TelaWorkbench. Its local.env holds the settings (see local.env.example).
`)
}

func main() {
	root := flag.String("root", "", "install folder (default: WORKBENCH_ROOT, the folder above bin/, else ~/TelaWorkbench)")
	flag.Usage = usage
	flag.Parse()
	if *root == "" {
		*root = config.DefaultRoot()
	}
	if abs, err := filepath.Abs(*root); err == nil {
		*root = abs // child processes are found by their --root
	}
	args := flag.Args()
	if len(args) == 0 {
		args = []string{"open"}
	}
	rest := args[1:]
	switch args[0] {
	case "version":
		fmt.Println(version)
	case "open":
		os.Exit(runOpen(*root))
	case "tray":
		os.Exit(runTray(*root))
	case "quit":
		os.Exit(runQuit(*root))
	case "start", "stop", "restart", "status", "log":
		os.Exit(runCtl(*root, args[0], rest))
	case "shortcut":
		os.Exit(runShortcut(rest))
	case "tela":
		os.Exit(runTela(*root, rest))
	case "fetch-guides":
		os.Exit(runFetchGuides(*root))
	case "help", "-h", "--help":
		usage()
	case "web":
		os.Exit(runWeb(*root, rest))
	case "runner":
		os.Exit(runRunner(*root))
	case "migrate":
		os.Exit(runMigrate(*root, rest))
	case "queue":
		os.Exit(runQueue(*root, rest))
	case "engine":
		os.Exit(runEngine(*root, rest))
	case "update":
		os.Exit(runUpdate(*root, rest))
	default:
		usage()
		os.Exit(2)
	}
}

func runMigrate(root string, args []string) int {
	fs := flag.NewFlagSet("migrate", flag.ExitOnError)
	from := fs.String("from", "", "the old var/ folder (default: <root>/var)")
	fs.Parse(args)
	cfg, err := config.Load(root)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	if *from == "" {
		*from = cfg.Var
	}
	db, err := store.Open(cfg.DBPath)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	defer db.Close()
	rep, err := legacy.Import(*from, db)
	fmt.Print(rep)
	if err != nil {
		fmt.Fprintln(os.Stderr, "import stopped:", err)
		return 1
	}
	return 0
}

// openDB loads the config and opens the database, printing what went wrong.
func openDB(root string) (*config.Config, *store.DB, bool) {
	cfg, err := config.Load(root)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return nil, nil, false
	}
	db, err := store.Open(cfg.DBPath)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return nil, nil, false
	}
	return cfg, db, true
}

func runQueue(root string, args []string) int {
	fs := flag.NewFlagSet("queue", flag.ExitOnError)
	total := fs.Bool("n", false, "print only the number of running + queued jobs")
	fs.Parse(args)
	_, db, ok := openDB(root)
	if !ok {
		return 1
	}
	defer db.Close()
	running, err := db.JobsWithStatus(model.Running)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	queued, err := db.JobsWithStatus(model.Queued)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	if *total {
		fmt.Println(len(running) + len(queued))
	} else {
		fmt.Printf("%d running, %d queued\n", len(running), len(queued))
	}
	return 0
}

func runEngine(root string, args []string) int {
	fs := flag.NewFlagSet("engine", flag.ExitOnError)
	force := fs.Bool("force", false, "stop even while jobs are queued or running")
	if len(args) == 0 {
		fmt.Fprintln(os.Stderr, "usage: workbench engine status|stop [--force]")
		return 2
	}
	action := args[0]
	fs.Parse(args[1:])
	cfg, db, ok := openDB(root)
	if !ok {
		return 1
	}
	defer db.Close()
	m := &teleserve.Manager{Cfg: cfg, StopWait: 30 * time.Second}
	switch action {
	case "status":
		if pid := m.PID(); pid != 0 {
			fmt.Printf("running (pid %d, %s)\n", pid, cfg.TelaURL)
		} else {
			fmt.Println("not running")
		}
		return 0
	case "stop":
		if !m.Running() {
			fmt.Println("not running")
			return 0
		}
		if n, err := db.CountActive(); err != nil {
			fmt.Fprintln(os.Stderr, err)
			return 1
		} else if n > 0 && !*force {
			fmt.Fprintf(os.Stderr, "%d job(s) queued or running: not stopping the engine (wait, cancel them, or use --force)\n", n)
			return 1
		}
		stopEngine(cfg)
		fmt.Println("stopped")
		return 0
	}
	fmt.Fprintln(os.Stderr, "usage: workbench engine status|stop [--force]")
	return 2
}

// stopEngine stops tela serve through the runner (so it knows), directly when the runner is not running.
// It does not look at the queue: callers do.
func stopEngine(cfg *config.Config) {
	m := &teleserve.Manager{Cfg: cfg, StopWait: 30 * time.Second}
	if !m.Running() {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), m.StopWait+10*time.Second)
	defer cancel()
	if err := runner.NewClient(cfg.Socket).Engine(ctx, "stop"); err != nil {
		m.Stop()
	}
}

// runTela runs tela with this install's settings, as the runner would (in the foreground, same terminal).
func runTela(root string, args []string) int {
	cfg, err := config.Load(root)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	if why := cfg.TelaProblem(); why != "" {
		fmt.Fprintln(os.Stderr, why)
		return 127
	}
	cmd := cfg.TelaCommand(args...)
	path, err := exec.LookPath(cmd[0])
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 127
	}
	err = osutil.Replace(path, cmd, cfg.TelaEnv())
	fmt.Fprintln(os.Stderr, err)
	return 126
}

func runFetchGuides(root string) int {
	cfg, err := config.Load(root)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
	defer cancel()
	files, err := guides.Fetch(ctx, &http.Client{Timeout: time.Minute}, cfg.Guides)
	for _, f := range files {
		fmt.Println("ok ", f)
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	return 0
}

// fetchGuidesIfMissing downloads the prompt guides in the background when some are missing (once per start;
// WORKBENCH_FETCH_GUIDES=off skips it, e.g. on a machine without internet).
func fetchGuidesIfMissing(cfg *config.Config, logf func(string, ...any)) {
	if os.Getenv("WORKBENCH_FETCH_GUIDES") == "off" || !guides.Missing(cfg.Guides) {
		return
	}
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
		defer cancel()
		if files, err := guides.Fetch(ctx, &http.Client{Timeout: time.Minute}, cfg.Guides); err != nil {
			logf("prompt guides: download failed (%v); AI prompt writing for video needs them: run `workbench fetch-guides`", err)
		} else {
			logf("prompt guides: downloaded %d files into %s", len(files), cfg.Guides)
		}
	}()
}

func runWeb(root string, args []string) int {
	fs := flag.NewFlagSet("web", flag.ExitOnError)
	port := fs.Int("port", 0, "port (default: WORKBENCH_PORT, else 7860)")
	fs.Parse(args)
	cfg, err := config.Load(root)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	if *port != 0 {
		cfg.Port = *port
	}
	db, err := store.Open(cfg.DBPath)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	defer db.Close()
	srv := web.New(cfg, db, runner.NewClient(cfg.Socket))
	srv.Version = version
	srv.Exe = installExe
	// binds 127.0.0.1 only: reach it through an SSH tunnel or the Jupyter proxy
	ln, err := net.Listen("tcp", net.JoinHostPort("127.0.0.1", strconv.Itoa(cfg.Port)))
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	hs := &http.Server{Handler: srv.Handler(), ReadHeaderTimeout: 30 * time.Second}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	go func() {
		<-ctx.Done()
		sctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		hs.Shutdown(sctx)
		srv.Close()
	}()
	// the port actually used: `workbench open` may pick another one when the configured one is taken
	portLine := []byte(strconv.Itoa(cfg.Port))
	os.WriteFile(cfg.PortFile(), portLine, 0o644)
	defer func() {
		if b, err := os.ReadFile(cfg.PortFile()); err == nil && string(b) == string(portLine) {
			os.Remove(cfg.PortFile())
		}
	}()
	fetchGuidesIfMissing(cfg, srv.Log.Printf)
	srv.Log.Printf("listening on http://127.0.0.1:%d/ (version %s)", cfg.Port, version)
	if err := hs.Serve(ln); err != nil && !errors.Is(err, http.ErrServerClosed) {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	return 0
}

func runRunner(root string) int {
	cfg, err := config.Load(root)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	lock, err := runner.Lock(cfg)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	defer lock.Close()
	db, err := store.Open(cfg.DBPath)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	defer db.Close()
	r := runner.New(cfg, db)
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	go func() {
		if err := r.ServeControl(ctx, cfg.Socket); err != nil {
			r.Log.Printf("control socket: %v", err)
		}
	}()
	guard := "off"
	if cfg.MemLimitBytes > 0 {
		guard = strconv.FormatFloat(float64(cfg.MemLimitBytes)/(1<<30), 'f', 1, 64) + " GB"
	}
	r.Log.Printf("queue running (version %s, memory guard %s)", version, guard)
	if err := r.Run(ctx); err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	return 0
}
