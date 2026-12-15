package desktop

import (
	"time"

	"fyne.io/systray"
)

// App is what the tray shows and does; the workbench command implements it.
type App interface {
	// Status: jobs running and queued, and whether the engine is loaded.
	Status() (running, queued int, engine bool)
	Open()
	StopEngine()
	// Quit stops everything (refusing while jobs are queued or running unless force); true when stopped.
	Quit(force bool) bool
	// Tick runs every few seconds (restarting a crashed process); true when the workbench was stopped from
	// elsewhere (`workbench stop`, the app menu's 「停止」), so the tray should go too.
	Tick() (gone bool)
}

// RunTray shows the tray icon and blocks until Quit or the workbench is gone.
func RunTray(app App, every time.Duration) {
	systray.Run(func() { onReady(app, every) }, func() {})
}

func onReady(app App, every time.Duration) {
	systray.SetIcon(TrayIcon())
	systray.SetTitle(T("Tela 片场"))
	systray.SetTooltip(T("Tela 片场"))
	systray.SetOnTapped(app.Open) // a left click where the tray supports it (KDE); GNOME shows the menu
	open := systray.AddMenuItem(T("打开 Tela 片场"), "")
	jobs := systray.AddMenuItem(T("空闲"), "")
	jobs.Disable()
	engine := systray.AddMenuItem(T("引擎没有运行"), "")
	engine.Disable()
	systray.AddSeparator()
	stopEngine := systray.AddMenuItem(T("停止引擎（释放显存）"), "")
	quit := systray.AddMenuItem(T("退出"), "")
	force := systray.AddMenuItem(T("中断任务并退出"), "")
	force.Hide()

	refresh := func() {
		running, queued, eng := app.Status()
		if running+queued == 0 {
			jobs.SetTitle(T("空闲"))
			force.Hide()
		} else {
			jobs.SetTitle(T("渲染中 %d 个，排队 %d 个", running, queued))
			force.Show()
		}
		if eng {
			engine.SetTitle(T("引擎已加载（占用显存）"))
		} else {
			engine.SetTitle(T("引擎没有运行"))
		}
		if eng && running+queued == 0 {
			stopEngine.Enable()
		} else {
			stopEngine.Disable()
		}
	}
	refresh()
	go func() {
		tick := time.NewTicker(every)
		defer tick.Stop()
		for {
			select {
			case <-open.ClickedCh:
				app.Open()
			case <-stopEngine.ClickedCh:
				app.StopEngine()
				refresh()
			case <-quit.ClickedCh:
				if app.Quit(false) {
					systray.Quit()
					return
				}
			case <-force.ClickedCh:
				if app.Quit(true) {
					systray.Quit()
					return
				}
			case <-tick.C:
				if app.Tick() {
					systray.Quit()
					return
				}
				refresh()
			}
		}
	}()
}
