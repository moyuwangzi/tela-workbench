//go:build !windows

package osutil

import (
	"fmt"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"syscall"
)

// Detach makes cmd start in its own session: it outlives this process and its terminal, and Stop/KillGroup
// reach its children too.
func Detach(cmd *exec.Cmd) { cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true} }

// Terminate asks a process to stop (SIGTERM: it can finish cleanly).
func Terminate(pid int) error { return syscall.Kill(pid, syscall.SIGTERM) }

// Kill ends a process at once.
func Kill(pid int) error { return syscall.Kill(pid, syscall.SIGKILL) }

// TerminateGroup asks a process started with Detach, and everything it started, to stop.
func TerminateGroup(pid int) error {
	if syscall.Kill(-pid, syscall.SIGTERM) != nil {
		return syscall.Kill(pid, syscall.SIGTERM)
	}
	return nil
}

// KillGroup ends a process started with Detach and everything it started.
func KillGroup(pid int) {
	syscall.Kill(-pid, syscall.SIGKILL)
	syscall.Kill(pid, syscall.SIGKILL)
}

// Alive: the process exists and has not exited (a zombie has).
func Alive(pid int) bool {
	if syscall.Kill(pid, 0) != nil {
		return false
	}
	stat, err := os.ReadFile(fmt.Sprintf("/proc/%d/stat", pid))
	if err != nil {
		return true // no /proc: trust the signal
	}
	f := strings.Fields(string(stat[strings.LastIndexByte(string(stat), ')')+1:]))
	return len(f) == 0 || f[0] != "Z"
}

// CmdLine is a running process's arguments (ok false when they cannot be read).
func CmdLine(pid int) ([]string, bool) {
	b, err := os.ReadFile("/proc/" + strconv.Itoa(pid) + "/cmdline")
	if err != nil {
		return nil, false
	}
	return strings.Split(strings.TrimRight(string(b), "\x00"), "\x00"), true
}

// ImageName is the base name of a process's program ("" when unknown); used where CmdLine is not available.
func ImageName(pid int) string { return "" }

// FreeBytes is the space left for this user on the file system holding dir (-1 when unknown).
func FreeBytes(dir string) int64 {
	var st syscall.Statfs_t
	if syscall.Statfs(dir, &st) != nil {
		return -1
	}
	return int64(st.Bavail) * int64(st.Bsize)
}

// TotalRAM is the machine's memory in bytes (0 when unknown).
func TotalRAM() int64 {
	b, err := os.ReadFile("/proc/meminfo")
	if err != nil {
		return 0
	}
	for _, line := range strings.Split(string(b), "\n") {
		if v, ok := strings.CutPrefix(line, "MemTotal:"); ok {
			kb, _ := strconv.ParseInt(strings.TrimSuffix(strings.TrimSpace(v), " kB"), 10, 64)
			return kb * 1024
		}
	}
	return 0
}

// Lock takes an exclusive lock on an open file, without waiting (an error: someone else holds it).
func Lock(f *os.File) error { return syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB) }

// Replace runs path in place of this process (same pid), with args and env; it returns only on failure.
func Replace(path string, args, env []string) error { return syscall.Exec(path, args, env) }

// UILanguages are the user's preferred languages from the system ("" entries skipped), e.g. zh_CN.UTF-8.
func UILanguages() []string {
	var out []string
	for _, k := range []string{"LC_ALL", "LC_MESSAGES", "LANG"} {
		if v := os.Getenv(k); v != "" {
			out = append(out, v)
		}
	}
	return out
}
