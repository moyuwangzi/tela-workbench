package engine

import "testing"

func TestTelaAtLeast(t *testing.T) {
	for _, c := range []struct {
		v, want string
		ok      bool
	}{{"0.5.25", "0.5.24", true}, {"v0.5.24", "0.5.24", true}, {"tela 0.5.23 (abc)", "0.5.24", false},
		{"0.6.0", "0.5.24", true}, {"0.5.100", "0.5.24", true}, {"", "0.5.23", false}, {"dev", "0.5.23", false}} {
		if got := TelaAtLeast(c.v, c.want); got != c.ok {
			t.Errorf("TelaAtLeast(%q, %q) = %v", c.v, c.want, got)
		}
	}
}
