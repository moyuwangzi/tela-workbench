// Package desktop is what `workbench open` needs from the desktop: open the browser, show a notification, an
// app-menu entry, and whether a tray is there (desktop_unix.go: a Linux desktop over D-Bus; desktop_windows.go).
// Everything degrades quietly: on a server without a desktop the caller prints the address instead.
package desktop

import (
	"bytes"
	_ "embed"
	"encoding/binary"
	"errors"
)

// IconPNG is the tray icon; IconSVG the app-menu icon.
var (
	//go:embed icon.png
	IconPNG []byte
	//go:embed icon.svg
	IconSVG []byte
)

// ErrNoDesktop: nothing here can open a browser.
var ErrNoDesktop = errors.New("no desktop to open a browser on")

// IconICO is the tray icon as a Windows .ico (one 64×64 PNG image inside).
func IconICO() []byte {
	var b bytes.Buffer
	binary.Write(&b, binary.LittleEndian, [3]uint16{0, 1, 1}) // reserved, type icon, one image
	b.Write([]byte{64, 64, 0, 0})                             // width, height, colors, reserved
	binary.Write(&b, binary.LittleEndian, []uint16{1, 32})    // planes, bits per pixel
	binary.Write(&b, binary.LittleEndian, []uint32{uint32(len(IconPNG)), 22})
	b.Write(IconPNG)
	return b.Bytes()
}
