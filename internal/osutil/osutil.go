// Package osutil holds what differs between Linux and Windows: starting a process that outlives this one,
// stopping it, telling whether a pid is still ours, free disk space, total memory, an exclusive file lock,
// program file names, and running another program in this one's place.
package osutil

import "runtime"

// Windows: running on Windows.
const Windows = runtime.GOOS == "windows"

// Exe is a program's file name on this system (tela → tela.exe on Windows).
func Exe(name string) string {
	if Windows {
		return name + ".exe"
	}
	return name
}
