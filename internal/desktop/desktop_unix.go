//go:build !windows

package desktop

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"github.com/godbus/dbus/v5"
	"github.com/moyuwangzi/tela-workbench/internal/osutil"
)

// TrayIcon is the icon the tray takes on this system.
func TrayIcon() []byte { return IconPNG }

// Alert tells the user something that must not be missed (an error at start): a notification here.
func Alert(title, body string) { Notify(title, body) }

// Has reports a graphical session (X11 or Wayland).
func Has() bool { return os.Getenv("DISPLAY") != "" || os.Getenv("WAYLAND_DISPLAY") != "" }

// WSL reports Windows Subsystem for Linux (the browser is a Windows one).
func WSL() bool {
	b, _ := os.ReadFile("/proc/sys/kernel/osrelease")
	return strings.Contains(strings.ToLower(string(b)), "microsoft")
}

// OpenURL opens url in the default browser: WORKBENCH_BROWSER (a command) when set, on WSL the Windows
// browser, else xdg-open / gio. It does not wait for the browser.
func OpenURL(url string) error {
	var cands [][]string
	if b := strings.TrimSpace(os.Getenv("WORKBENCH_BROWSER")); b != "" {
		cands = append(cands, append(strings.Fields(b), url))
	}
	if WSL() {
		cands = append(cands, []string{"wslview", url}, []string{"explorer.exe", url})
	}
	if Has() {
		cands = append(cands, []string{"xdg-open", url}, []string{"gio", "open", url})
	}
	for _, c := range cands {
		if _, err := exec.LookPath(c[0]); err != nil {
			continue
		}
		cmd := exec.Command(c[0], c[1:]...)
		osutil.Detach(cmd)
		if err := cmd.Start(); err == nil {
			go cmd.Wait()
			return nil
		}
	}
	return ErrNoDesktop
}

func sessionBus() (*dbus.Conn, error) {
	if os.Getenv("DBUS_SESSION_BUS_ADDRESS") == "" && !Has() {
		return nil, errors.New("no session bus")
	}
	return dbus.ConnectSessionBus()
}

// Notify shows a desktop notification; false when there is no notification service.
func Notify(title, body string) bool {
	conn, err := sessionBus()
	if err != nil {
		return false
	}
	defer conn.Close()
	icon := ""
	if _, err := os.Stat(IconPath()); err == nil {
		icon = IconPath()
	}
	obj := conn.Object("org.freedesktop.Notifications", "/org/freedesktop/Notifications")
	call := obj.Call("org.freedesktop.Notifications.Notify", 0, T("Tela 片场"), uint32(0), icon, title, body,
		[]string{}, map[string]dbus.Variant{}, int32(-1))
	return call.Err == nil
}

// TrayHost reports whether a tray that shows StatusNotifierItems is running (KDE, XFCE, Cinnamon, Ubuntu's
// GNOME; plain GNOME needs the AppIndicator extension).
func TrayHost() bool {
	conn, err := sessionBus()
	if err != nil {
		return false
	}
	defer conn.Close()
	var has bool
	err = conn.BusObject().Call("org.freedesktop.DBus.NameHasOwner", 0, "org.kde.StatusNotifierWatcher").Store(&has)
	return err == nil && has
}

func dataHome() string {
	if d := os.Getenv("XDG_DATA_HOME"); d != "" {
		return d
	}
	home, _ := os.UserHomeDir()
	return filepath.Join(home, ".local", "share")
}

// EntryPath is the app-menu entry; IconPath its icon.
func EntryPath() string { return filepath.Join(dataHome(), "applications", "tela-workbench.desktop") }

// IconPath is where the app-menu icon is written.
func IconPath() string {
	return filepath.Join(dataHome(), "icons", "hicolor", "scalable", "apps", "tela-workbench.svg")
}

func desktopDir() string {
	if out, err := exec.Command("xdg-user-dir", "DESKTOP").Output(); err == nil {
		if d := strings.TrimSpace(string(out)); d != "" {
			return d
		}
	}
	home, _ := os.UserHomeDir()
	return filepath.Join(home, "Desktop")
}

// execArg quotes a path for an Exec= line (desktop entry spec: quoted argument, then string escaping).
func execArg(s string) string {
	s = strings.NewReplacer(`\`, `\\`, `"`, `\"`, "`", "\\`", `$`, `\$`).Replace(s)
	s = strings.ReplaceAll(s, `\`, `\\`)
	return `"` + strings.ReplaceAll(s, "%", "%%") + `"`
}

// EntryText is the .desktop file for the binary exe: clicking it runs `workbench` (start if needed, open
// the browser); its 「停止」 action runs `workbench quit`.
func EntryText(exe string) string {
	q := execArg(exe)
	return `[Desktop Entry]
Type=Application
Version=1.0
Name=Tela 片场
Name[en]=Tela Studio
Name[es]=Tela Estudio
Comment=打开 Tela 片场（需要时先启动）
Comment[en]=Open Tela Studio (starts it if needed)
Comment[es]=Abrir Tela Estudio (lo inicia si hace falta)
Exec=` + q + `
Icon=` + IconPath() + `
Terminal=false
Categories=AudioVideo;Video;
StartupNotify=false
Actions=stop;

[Desktop Action stop]
Name=停止
Name[en]=Stop
Name[es]=Detener
Exec=` + q + ` quit
`
}

// EntryExe is the binary the installed app-menu entry starts ("" when there is no entry).
func EntryExe() string {
	b, err := os.ReadFile(EntryPath())
	if err != nil {
		return ""
	}
	for _, line := range strings.Split(string(b), "\n") {
		if v, ok := strings.CutPrefix(line, "Exec="); ok {
			return v
		}
	}
	return ""
}

// EntryCurrent reports whether the installed entry starts exe.
func EntryCurrent(exe string) bool { return EntryExe() == execArg(exe) }

// InstallEntry writes the icon and the app-menu entry (and a copy on the desktop when onDesktop); it returns
// the files written.
func InstallEntry(exe string, onDesktop bool) ([]string, error) {
	if err := os.MkdirAll(filepath.Dir(IconPath()), 0o755); err != nil {
		return nil, err
	}
	if err := os.WriteFile(IconPath(), IconSVG, 0o644); err != nil {
		return nil, err
	}
	paths := []string{EntryPath()}
	if onDesktop {
		paths = append(paths, filepath.Join(desktopDir(), "tela-workbench.desktop"))
	}
	for _, p := range paths {
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			return nil, err
		}
		if err := os.WriteFile(p, []byte(EntryText(exe)), 0o755); err != nil {
			return nil, err
		}
	}
	if onDesktop {
		exec.Command("gio", "set", paths[1], "metadata::trusted", "true").Run() // GNOME runs only trusted ones
	}
	exec.Command("update-desktop-database", filepath.Dir(EntryPath())).Run()
	return append([]string{IconPath()}, paths...), nil
}

// RemoveEntry deletes the entry, its desktop copy and the icon; it returns what was there.
func RemoveEntry() []string {
	var gone []string
	for _, p := range []string{EntryPath(), filepath.Join(desktopDir(), "tela-workbench.desktop"), IconPath()} {
		if os.Remove(p) == nil {
			gone = append(gone, p)
		}
	}
	return gone
}
