package media

import "testing"

// MiniMax-H3's own sizes: its 768p and 2K samples are 1344×768 and 2560×1440 at 16:9.
func TestSizeShort(t *testing.T) {
	for _, c := range []struct {
		aw, ah       float64
		short        int
		wantW, wantH int
	}{
		{16, 9, 768, 1344, 768}, {9, 16, 768, 768, 1344}, {1, 1, 768, 768, 768}, {4, 3, 768, 1024, 768},
		{21, 9, 768, 1792, 768}, {16, 9, 1440, 2560, 1440}, {3, 4, 1440, 1440, 1920}, {21, 9, 1440, 3360, 1440},
		{1000, 999, 768, 768, 768},
	} {
		if w, h := SizeShort(c.aw, c.ah, c.short); w != c.wantW || h != c.wantH {
			t.Errorf("%v:%v at %d: %d×%d, want %d×%d", c.aw, c.ah, c.short, w, h, c.wantW, c.wantH)
		}
	}
}
