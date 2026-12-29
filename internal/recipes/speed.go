package recipes

import (
	"strings"

	"github.com/moyuwangzi/tela-workbench/internal/engine"
	"github.com/moyuwangzi/tela-workbench/internal/model"
)

// Speed is what the running engine can do and what 「设置 › 加速」 asks for.
type Speed struct {
	Tela     string // the running tela's version; "" (unknown) uses nothing new
	LiteCa   bool
	Spectral string // off, on, speed
}

// samplers LiteCa extrapolates (deterministic, single stage) and the ones Spectral Tracing supports.
var (
	litecaSamplers   = map[string]bool{"euler": true, "piflow": true, "res_multistep": true, "dpmpp_2m": true}
	spectralSamplers = map[string]bool{"lcm": true, "euler": true, "piflow": true, "res_multistep": true, "dpmpp_2m": true}
)

// speedOptions adds tela's speed-ups to a video request on MiniMax-H3 when the engine has them and the job
// can take them: LiteCa on 10+ deterministic steps (never with a ControlNet, which tela refuses outright),
// Spectral Tracing only on plain renders (tela refuses it with Remake, dubbing, extending, guidance, a
// canvas, a ControlNet, a latent upscaler or a held keyframe).
func (pl Planner) speedOptions(r *Recipe, plan *Plan, p model.Params, body map[string]any, opts []string, ideo bool) []string {
	if pl.Speed == nil || r.Kind != "video" || ideo {
		return opts
	}
	sp := pl.Speed()
	sampler, _ := body["sampler"].(string)
	steps, _ := body["steps"].(int)
	for _, o := range opts {
		if k, ok := strings.CutPrefix(o, "knots="); ok { // a sigma curve: one step fewer than knots
			steps = len(strings.Split(k, ",")) - 1
		}
	}
	if sp.LiteCa && engine.TelaAtLeast(sp.Tela, engine.TelaLiteCa) && steps >= 10 && litecaSamplers[sampler] && !r.Control {
		opts = append(opts, "step-cache=liteca")
	}
	opts = carryNoise(sp.Tela, opts)
	want := map[string]string{"on": engine.TelaSpectral, "speed": engine.TelaSpectralSpeed}[sp.Spectral]
	if want == "" || !engine.TelaAtLeast(sp.Tela, want) || !spectralSamplers[sampler] {
		return opts
	}
	if r.Control || r.Dub || r.Extend || r.Remake != "" || plan.Lift || p.Bool("extend_ref") || p.Str("canvas_ref") != "" {
		return opts
	}
	if _, held := body["keyframe_until"]; held {
		return opts
	}
	for _, o := range opts {
		for _, no := range []string{"guidance=", "slg=", "latent-upscaler=", "canvas=", "dub=", "extend=", "controlnet="} {
			if strings.HasPrefix(o, no) {
				return opts
			}
		}
	}
	return append(opts, "spectral="+sp.Spectral)
}

// CarryNoise is how much noise a 续拍 puts on the frames it carries over from the clip (prefix-noise-aug,
// tela 0.6.0): a little lets the new part move on from them instead of copying their pixels stiffly, so the
// seam shows less. tela's own advice is 0.05-0.10.
const CarryNoise = "0.05"

// carryNoise adds it to an extension (extend=…), unless the request also paints over a canvas: tela refuses
// prefix-noise-aug with --canvas, --mask, --facefix and --dub.
func carryNoise(tela string, opts []string) []string {
	if !engine.TelaAtLeast(tela, engine.TelaPrefixNoiseAug) {
		return opts
	}
	extends := false
	for _, o := range opts {
		for _, no := range []string{"canvas=", "mask=", "facefix=", "dub=", "prefix-noise-aug="} {
			if strings.HasPrefix(o, no) {
				return opts
			}
		}
		extends = extends || strings.HasPrefix(o, "extend=")
	}
	if !extends {
		return opts
	}
	return append(opts, "prefix-noise-aug="+CarryNoise)
}
