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
