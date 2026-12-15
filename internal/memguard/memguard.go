// Package memguard watches the session's memory. On a shared node the batch system holds (and kills) the whole
// session once it passes its memory request, taking every process with it; the runner uses this to stop a job
// before that happens.
//
// Usage is read from the session's cgroup (v2): memory.current minus the page cache the kernel can drop at
// once (inactive_file in memory.stat), which is what the batch system's accounting comes close to.
package memguard

import (
	"bufio"
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

// Guard reads one cgroup.
type Guard struct {
	Dir   string // the cgroup folder; "" = this process's own
	Limit int64  // bytes; 0 = never over
}

// SelfCgroup is this process's cgroup v2 folder ("" when there is none).
func SelfCgroup() string {
	b, err := os.ReadFile("/proc/self/cgroup")
	if err != nil {
		return ""
	}
	for _, line := range strings.Split(string(b), "\n") {
		if rest, ok := strings.CutPrefix(line, "0::"); ok {
			dir := filepath.Join("/sys/fs/cgroup", rest)
			if _, err := os.Stat(filepath.Join(dir, "memory.current")); err == nil {
				return dir
			}
		}
	}
	return ""
}

func readInt(path string) (int64, bool) {
	b, err := os.ReadFile(path)
	if err != nil {
		return 0, false
	}
	n, err := strconv.ParseInt(strings.TrimSpace(string(b)), 10, 64)
	return n, err == nil
}

// Used is the memory in use, in bytes (false when it cannot be read).
func (g Guard) Used() (int64, bool) {
	dir := g.Dir
	if dir == "" {
		dir = SelfCgroup()
	}
	if dir == "" {
		return 0, false
	}
	cur, ok := readInt(filepath.Join(dir, "memory.current"))
	if !ok {
		return 0, false
	}
	if f, err := os.Open(filepath.Join(dir, "memory.stat")); err == nil {
		defer f.Close()
		sc := bufio.NewScanner(f)
		for sc.Scan() {
			if v, ok := strings.CutPrefix(sc.Text(), "inactive_file "); ok {
				if n, err := strconv.ParseInt(v, 10, 64); err == nil && n < cur {
					cur -= n
				}
			}
		}
	}
	return cur, true
}

// Over reports whether usage is past the limit, with the usage.
func (g Guard) Over() (bool, int64) {
	if g.Limit <= 0 {
		return false, 0
	}
	used, ok := g.Used()
	return ok && used > g.Limit, used
}

// GB formats bytes as gigabytes with one decimal.
func GB(n int64) string { return strconv.FormatFloat(float64(n)/(1<<30), 'f', 1, 64) }
