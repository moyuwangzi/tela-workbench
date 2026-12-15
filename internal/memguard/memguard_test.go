package memguard

import (
	"os"
	"path/filepath"
	"testing"
)

func TestUsed(t *testing.T) {
	dir := t.TempDir()
	os.WriteFile(filepath.Join(dir, "memory.current"), []byte("10737418240\n"), 0o644)
	os.WriteFile(filepath.Join(dir, "memory.stat"), []byte("anon 1\nfile 9\nactive_file 5\ninactive_file 2147483648\n"), 0o644)
	g := Guard{Dir: dir, Limit: 9 << 30}
	used, ok := g.Used()
	if !ok || used != 8<<30 {
		t.Fatalf("used %d %v", used, ok)
	}
	if over, _ := g.Over(); over {
		t.Error("8 GB is not over 9 GB")
	}
	g.Limit = 7 << 30
	if over, n := g.Over(); !over || GB(n) != "8.0" {
		t.Errorf("over %v %s", over, GB(n))
	}
	if over, _ := (Guard{Dir: filepath.Join(dir, "none"), Limit: 1}).Over(); over {
		t.Error("unreadable counts as over")
	}
	if _, ok := (Guard{}).Used(); !ok && SelfCgroup() != "" {
		t.Error("own cgroup unreadable")
	}
}
