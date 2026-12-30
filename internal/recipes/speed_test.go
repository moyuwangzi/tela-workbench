package recipes

import (
	"strings"
	"testing"

	"github.com/moyuwangzi/tela-workbench/internal/model"
)

func TestSpeedOptions(t *testing.T) {
	pl := Planner{}
	video := &Recipe{Kind: "video"}
	run := func(sp Speed, r *Recipe, plan *Plan, p model.Params, body map[string]any, opts ...string) string {
		pl.Speed = func() Speed { return sp }
		return strings.Join(pl.speedOptions(r, plan, p, body, opts, false), " ")
	}
	euler25 := func() map[string]any { return map[string]any{"sampler": "euler", "steps": 25} }
	all := Speed{Tela: "0.5.25", LiteCa: true, Spectral: "speed"}

	if got := run(all, video, &Plan{}, model.Params{}, euler25()); got != "step-cache=liteca spectral=speed" {
		t.Errorf("plain 25 steps: %q", got)
	}
	if got := run(all, video, &Plan{}, model.Params{}, map[string]any{"sampler": "lcm"}, "knots=1,0.9,0.7,0.5,0.3,0.1,0"); got != "knots=1,0.9,0.7,0.5,0.3,0.1,0 spectral=speed" {
		t.Errorf("6-step LCM: no LiteCa, Spectral still: %q", got)
	}
	if got := run(Speed{Tela: "0.5.23", LiteCa: true, Spectral: "speed"}, video, &Plan{}, model.Params{}, euler25()); got != "" {
		t.Errorf("tela 0.5.23 has neither: %q", got)
	}
	if got := run(Speed{Tela: "0.5.23", Spectral: "on"}, video, &Plan{}, model.Params{}, euler25()); got != "spectral=on" {
		t.Errorf("spectral on from 0.5.23: %q", got)
	}
	if got := run(Speed{LiteCa: true, Spectral: "on"}, video, &Plan{}, model.Params{}, euler25()); got != "" {
		t.Errorf("unknown tela: %q", got)
	}
	// ControlNet: tela refuses step caches and Spectral there
	if got := run(all, &Recipe{Kind: "video", Control: true}, &Plan{}, model.Params{}, euler25(), "controlnet=x"); got != "controlnet=x" {
		t.Errorf("control: %q", got)
	}
	// LiteCa yes, Spectral no: extend, dub, Remake, 超清, a refine canvas, guidance, a held keyframe
	for name, c := range map[string]struct {
		r    *Recipe
		plan *Plan
		p    model.Params
		body map[string]any
		opts []string
	}{
		"extend":   {&Recipe{Kind: "video", Extend: true}, &Plan{}, model.Params{}, euler25(), nil},
		"dub":      {&Recipe{Kind: "video", Dub: true}, &Plan{}, model.Params{}, euler25(), nil},
		"remake":   {&Recipe{Kind: "video", Remake: "swap"}, &Plan{}, model.Params{}, euler25(), nil},
		"ultra":    {video, &Plan{Lift: true}, model.Params{}, euler25(), nil},
		"refine":   {video, &Plan{}, model.Params{"canvas_ref": "o:x.mp4"}, euler25(), nil},
		"guidance": {video, &Plan{}, model.Params{}, euler25(), []string{"guidance=zero-star,tcfg"}},
		"keyframe": {video, &Plan{}, model.Params{}, map[string]any{"sampler": "euler", "steps": 25, "keyframe_until": 0.9}, nil},
	} {
		got := run(all, c.r, c.plan, c.p, c.body, c.opts...)
		if !strings.Contains(got, "step-cache=liteca") || strings.Contains(got, "spectral") {
			t.Errorf("%s: %q", name, got)
		}
	}
	// stills and Ideogram are left alone
	if got := run(all, &Recipe{Kind: "image"}, &Plan{}, model.Params{}, euler25()); got != "" {
		t.Errorf("image: %q", got)
	}
}

// 续拍 on tela 0.6.0: a little noise on the carried-over frames, never with what tela refuses it beside.
func TestCarryNoise(t *testing.T) {
	ext := "extend=/d/x_tail.mp4:39"
	for _, c := range []struct {
		tela string
		opts []string
		want string
	}{
		{"0.6.1", []string{ext}, ext + " prefix-noise-aug=" + CarryNoise},
		{"0.5.26", []string{ext}, ext},
		{"", []string{ext}, ext},
		{"0.6.1", nil, ""},
		{"0.6.1", []string{ext, "dub=/d/a.mp4"}, ext + " dub=/d/a.mp4"},
		{"0.6.1", []string{"canvas=/d/c.mp4", ext}, "canvas=/d/c.mp4 " + ext},
		{"0.6.1", []string{ext, "prefix-noise-aug=0.1"}, ext + " prefix-noise-aug=0.1"},
	} {
		if got := strings.Join(carryNoise(c.tela, c.opts), " "); got != c.want {
			t.Errorf("tela %q %v: %q, want %q", c.tela, c.opts, got, c.want)
		}
	}
	// through speedOptions, which every video request goes through
	pl := Planner{Speed: func() Speed { return Speed{Tela: "0.6.1"} }}
	got := pl.speedOptions(&Recipe{Kind: "video", Extend: true}, &Plan{}, model.Params{}, map[string]any{"sampler": "euler", "steps": 8}, []string{ext}, false)
	if strings.Join(got, " ") != ext+" prefix-noise-aug="+CarryNoise {
		t.Errorf("extend recipe: %v", got)
	}
}

func TestPinList(t *testing.T) {
	for _, c := range []struct {
		at     []float64
		n      int
		frames int
		want   string
	}{
		{[]float64{-1, -1, 2}, 3, 97, "none,none,48"},
		{[]float64{0, 9}, 2, 97, "1,95"},      // never on the first or last frame
		{[]float64{2, 2}, 2, 97, "48,49"},     // never twice the same
		{[]float64{2}, 3, 97, "48,none,none"}, // pictures without a time stay free
	} {
		if got := pinList(c.at, c.n, c.frames); got != c.want {
			t.Errorf("pinList(%v, %d, %d) = %q, want %q", c.at, c.n, c.frames, got, c.want)
		}
	}
}
