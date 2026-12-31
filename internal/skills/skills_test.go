package skills

import (
	"strings"
	"testing"
)

func TestBuiltin(t *testing.T) {
	if len(All()) < 2 {
		t.Fatal("skills missing")
	}
	for _, s := range All() {
		if s.About == "" || s.Fits == "" || s.Storyboard == "" || s.Sound == "" || len(s.Avoid) == 0 {
			t.Errorf("%s is incomplete", s.ID)
		}
		if c := s.Contradictions(s.Look + "\n" + s.Shot); len(c) > 0 {
			t.Errorf("%s contradicts itself: %v", s.ID, c)
		}
		if got, ok := Get(s.ID); !ok || got.Name != s.Name {
			t.Errorf("Get(%s)", s.ID)
		}
	}
	if _, ok := Get(""); ok {
		t.Error("no skill has no id")
	}
}

func TestContradictions(t *testing.T) {
	s, _ := Get("anime-flat")
	for text, want := range map[string]string{
		"The target video is live-action and cinematic.":                    "live-action",
		"Flat-color 2D anime, no gradients, no photorealistic shading.":     "",
		"Clean outlines without any film grain. A photorealistic room.":     "photorealistic",
		"A flat 2D anime look rather than live-action. She turns her head.": "",
	} {
		if got := strings.Join(s.Contradictions(text), ","); got != want {
			t.Errorf("%q: %q, want %q", text, got, want)
		}
	}
}

func TestParse(t *testing.T) {
	for _, bad := range []string{"", "name: x\n", "---\nname: x\n---\n## look\na\n", "---\nname: x\n---\n## look\na\n## shot\nb\n## other\nc\n"} {
		if _, err := Parse("x", bad); err == nil {
			t.Errorf("%q parsed", bad)
		}
	}
	if s, err := Parse("x", "---\r\nname: X\r\navoid: a, b\r\n---\r\n## look\r\nL\r\n\r\n## shot\r\nS\r\n"); err != nil || s.Look != "L" || s.Shot != "S" || len(s.Avoid) != 2 {
		t.Errorf("%+v %v", s, err)
	}
}

// A checkout on Windows has \r\n line ends in the embedded files.
func TestWindowsLineEnds(t *testing.T) {
	lf := strings.ReplaceAll(sketchBoard, "\r\n", "\n")
	if got := loadBoard(strings.ReplaceAll(lf, "\n", "\r\n")); got != loadBoard(lf) || got.Read == "" {
		t.Errorf("read %d, write %d characters", len(got.Read), len(got.Write))
	}
}
