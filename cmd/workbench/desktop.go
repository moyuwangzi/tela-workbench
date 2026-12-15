package main

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"time"

	"github.com/moyuwangzi/tela-workbench/internal/daemon"
	"github.com/moyuwangzi/tela-workbench/internal/desktop"
	"github.com/moyuwangzi/tela-workbench/internal/model"
	"github.com/moyuwangzi/tela-workbench/internal/osutil"
	"github.com/moyuwangzi/tela-workbench/internal/store"
)

// installExe is where this program was started from, read once at start: an update renames a new program onto
// this path, and the processes started after it (restarts, crash restarts) must run that one.
var installExe = selfExe()

// selfExe is this binary's real path (what an app-menu entry should start).
func selfExe() string {
	exe, err := os.Executable()
	if err != nil {
		return ""
	}
	if real, err := filepath.EvalSymlinks(exe); err == nil {
		return real
	}
	return exe
}

// alert prints an error at start and shows it where it cannot be missed (Windows: a message box; the console
// window of a double-clicked program closes at once).
func alert(title, body string) {
	tell(title, body)
	if osutil.Windows {
		desktop.Alert(title, body)
	}
}

// tell prints a message and shows it as a desktop notification when there is a desktop.
func tell(title, body string) {
	if body != "" {
		fmt.Println(title + ": " + body)
	} else {
		fmt.Println(title)
	}
	if desktop.Has() {
		desktop.Notify(title, body)
	}
}

// runOpen is the double click: start what is not running (choosing another port when the usual one is taken
// by some other program), open the browser, add the app-menu entry the first time, show the tray icon.
func runOpen(root string) int {
	c, err := newCtl(root)
	if err != nil {
		alert(desktop.T("没有启动：%s", err.Error()), "")
		return 1
	}
	port := c.cfg.LivePort()
	if c.web.PID() == 0 {
		port = c.choosePort()
	}
	if err := c.startRunner(); err != nil {
		alert(desktop.T("没有启动：%s", ""), err.Error())
		return 1
	}
	if err := c.startWeb(port); err != nil {
		alert(desktop.T("没有启动：%s", ""), err.Error())
		return 1
	}
	url := fmt.Sprintf("http://127.0.0.1:%d/", port)
	if err := desktop.OpenURL(url); err != nil {
		fmt.Println(desktop.T("在浏览器里打开 %s", url))
		if c.cfg.PublicURL != "" {
			fmt.Println("  remote:  " + c.cfg.PublicURL)
		}
	}
	if !desktop.Has() {
		return 0 // a server: the processes run on, `workbench stop` ends them
	}
	menuEntry(c)
	if c.tray.PID() != 0 {
		return 0
	}
	if desktop.TrayHost() {
		if _, _, err := c.tray.Start(); err != nil {
			fmt.Fprintln(os.Stderr, "tray:", err)
		}
		return 0
	}
	// no tray here (plain GNOME without the AppIndicator extension): say how to close it
	tell(desktop.T("已启动"), desktop.T("关闭：在应用菜单里右键 Tela 片场，选「停止」。"))
	return 0
}

// menuEntry adds the app-menu entry the first time (once: removing it is respected), and keeps an existing
// one pointing at this binary when it was moved or replaced.
func menuEntry(c *ctl) {
	exe := selfExe()
	if exe == "" || desktop.WSL() || osutil.Windows { // Windows: the user pins workbench.exe
		return
	}
	marker := filepath.Join(c.cfg.Var, "menu_entry_added")
	_, err := os.Stat(marker)
	switch {
	case errors.Is(err, os.ErrNotExist):
		if _, err := desktop.InstallEntry(exe, false); err == nil {
			os.WriteFile(marker, []byte(exe+"\n"), 0o644)
			desktop.Notify(desktop.T("Tela 片场"), desktop.T("已添加到应用菜单。以后从菜单打开；右键它可以「停止」。"))
		}
	case desktop.EntryExe() != "" && !desktop.EntryCurrent(exe):
		desktop.InstallEntry(exe, false)
	}
}

// trayApp is what the tray icon shows and does.
type trayApp struct {
	c        *ctl
	db       *store.DB
	restarts map[string][]time.Time
	givenUp  map[string]bool
	exe      os.FileInfo // the program file when the tray started: replaced = updated
}

func (a *trayApp) Status() (running, queued int, engine bool) {
	if r, err := a.db.JobsWithStatus(model.Running); err == nil {
		running = len(r)
	}
	if q, err := a.db.JobsWithStatus(model.Queued); err == nil {
		queued = len(q)
	}
	return running, queued, a.c.engine().Running()
}

func (a *trayApp) Open() {
	desktop.OpenURL(fmt.Sprintf("http://127.0.0.1:%d/", a.c.cfg.LivePort()))
}

func (a *trayApp) StopEngine() {
	if running, queued, _ := a.Status(); running+queued > 0 {
		desktop.Notify(desktop.T("Tela 片场"), desktop.T("还有 %d 个任务在排队或渲染，没有停止。", running+queued))
		return
	}
	stopEngine(a.c.cfg)
	desktop.Notify(desktop.T("Tela 片场"), desktop.T("引擎已停止，显存已释放"))
}

func (a *trayApp) Quit(force bool) bool {
	if running, queued, _ := a.Status(); running+queued > 0 && !force {
		desktop.Notify(desktop.T("Tela 片场"), desktop.T("还有 %d 个任务在排队或渲染。等它们做完再退出，或者选「中断任务并退出」。", running+queued))
		return false
	}
	a.c.force = force
	if err := a.c.stopAll(); err != nil {
		return false
	}
	desktop.Notify(desktop.T("Tela 片场"), desktop.T("已停止"))
	return true
}

// Tick restarts a page or runner that crashed (at most 3 times in 5 minutes each), and reports the
// workbench gone when both were stopped from elsewhere.
func (a *trayApp) Tick() bool {
	if a.c.restarting() {
		return false
	}
	// updated: run the new program (Linux: in this process, same pid; Windows: a new tray, this one quits)
	if st, err := os.Stat(installExe); err == nil && a.exe != nil && !os.SameFile(st, a.exe) && (osutil.Windows || st.Mode()&0o111 != 0) {
		if osutil.Windows {
			os.Remove(a.c.tray.PidFile())
			if _, _, err := a.c.tray.Start(); err == nil {
				return true
			}
		}
		a.db.Close()
		err := osutil.Replace(installExe, os.Args, os.Environ())
		fmt.Fprintln(os.Stderr, "tray: could not run the updated program:", err)
		a.exe = st
		if a.db, err = store.Open(a.c.cfg.DBPath); err != nil {
			return true
		}
	}
	if _, err := os.Stat(a.c.web.PidFile()); err != nil {
		if _, err := os.Stat(a.c.runner.PidFile()); err != nil {
			return true
		}
	}
	for _, p := range []*daemon.Proc{a.c.web, a.c.runner} {
		if !p.Crashed() || a.givenUp[p.Name] {
			continue
		}
		name := desktop.T(map[string]string{"web": "网页", "runner": "后台任务进程"}[p.Name])
		var recent []time.Time
		for _, t := range a.restarts[p.Name] {
			if time.Since(t) < 5*time.Minute {
				recent = append(recent, t)
			}
		}
		if len(recent) >= 3 {
			a.givenUp[p.Name] = true
			desktop.Notify(desktop.T("Tela 片场"), desktop.T("%s反复退出，没有再重启。日志：%s", name, p.LogFile()))
			continue
		}
		a.restarts[p.Name] = append(recent, time.Now())
		var err error
		if p == a.c.web {
			err = a.c.startWeb(a.c.cfg.LivePort())
		} else {
			err = a.c.startRunner()
		}
		if err == nil {
			desktop.Notify(desktop.T("Tela 片场"), desktop.T("%s意外退出，已重新启动", name))
		}
	}
	return false
}

// runTray is the tray icon's own process (started by open, in the background).
func runTray(root string) int {
	c, err := newCtl(root)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	if pid := c.tray.PID(); pid != 0 && pid != os.Getpid() {
		return 0 // one tray icon per install
	}
	os.WriteFile(c.tray.PidFile(), []byte(fmt.Sprint(os.Getpid())), 0o644) // when run by hand
	defer func() {
		if c.tray.PID() == os.Getpid() {
			os.Remove(c.tray.PidFile())
		}
	}()
	db, err := store.Open(c.cfg.DBPath)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	defer db.Close()
	app := &trayApp{c: c, db: db, restarts: map[string][]time.Time{}, givenUp: map[string]bool{}}
	app.exe, _ = os.Stat(installExe)
	desktop.RunTray(app, 3*time.Second)
	return 0
}

// runQuit is the app menu's 「停止」: stop everything unless jobs are queued or running, and say so.
func runQuit(root string) int {
	c, err := newCtl(root)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	if running, queued, err := c.jobs(); err == nil && running+queued > 0 {
		tell(desktop.T("Tela 片场"), desktop.T("还有 %d 个任务在排队或渲染，没有停止。", running+queued))
		return 1
	}
	if err := c.stopAll(); err != nil {
		return 1
	}
	tell(desktop.T("Tela 片场"), desktop.T("已停止"))
	return 0
}

func runShortcut(args []string) int {
	what := ""
	if len(args) > 0 {
		what = args[0]
	}
	switch what {
	case "install":
		files, err := desktop.InstallEntry(selfExe(), len(args) > 1 && args[1] == "--desktop")
		for _, f := range files {
			fmt.Println("wrote", f)
		}
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			return 1
		}
	case "remove":
		for _, f := range desktop.RemoveEntry() {
			fmt.Println("removed", f)
		}
	default:
		fmt.Fprintln(os.Stderr, "usage: workbench shortcut install [--desktop] | remove")
		return 2
	}
	return 0
}
