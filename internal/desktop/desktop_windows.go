//go:build windows

package desktop

import (
	"errors"
	"os"
	"os/exec"

	"github.com/moyuwangzi/tela-workbench/internal/osutil"
	"golang.org/x/sys/windows"
)

// Has: Windows always has a desktop for the workbench.
func Has() bool { return true }

// WSL is false: this is Windows itself.
func WSL() bool { return false }

// OpenURL opens url in the default browser (WORKBENCH_BROWSER, a program, when set).
func OpenURL(url string) error {
	cmd := exec.Command("rundll32", "url.dll,FileProtocolHandler", url)
	if b := lookBrowser(); b != "" {
		cmd = exec.Command(b, url)
	}
	osutil.Detach(cmd)
	if err := cmd.Start(); err != nil {
		return err
	}
	go cmd.Wait()
	return nil
}

func lookBrowser() string {
	if b := os.Getenv("WORKBENCH_BROWSER"); b != "" {
		if p, err := exec.LookPath(b); err == nil {
			return p
		}
	}
	return ""
}

// Notify: no notification service is used on Windows (the tray menu shows the state).
func Notify(title, body string) bool { return false }

// Alert shows a message box (a double-clicked program's console window closes before it can be read).
func Alert(title, body string) {
	t, _ := windows.UTF16PtrFromString(title)
	b, _ := windows.UTF16PtrFromString(body)
	windows.MessageBox(0, b, t, windows.MB_OK|windows.MB_ICONINFORMATION)
}

// TrayHost: the Windows taskbar always has a notification area.
func TrayHost() bool { return true }

// TrayIcon is the icon the tray takes on this system (Windows wants .ico).
func TrayIcon() []byte { return IconICO() }

var errNoEntry = errors.New("Windows 上没有自动的开始菜单项：右键 workbench.exe，选「固定到开始屏幕」或「固定到任务栏」")

// EntryExe: no app-menu entry is written on Windows.
func EntryExe() string { return "" }

// EntryCurrent: no app-menu entry is written on Windows.
func EntryCurrent(exe string) bool { return true }

// InstallEntry is not available on Windows (pin workbench.exe instead).
func InstallEntry(exe string, onDesktop bool) ([]string, error) { return nil, errNoEntry }

// RemoveEntry: nothing to remove on Windows.
func RemoveEntry() []string { return nil }
