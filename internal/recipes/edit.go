package recipes

import (
	"github.com/moyuwangzi/tela-workbench/internal/model"
)

// maskSpec: the painted mask grows a little past the brush and fades out, so the redrawn part blends in
// (a soft edge also turns on tela's Differential Diffusion).
const maskSpec = ":grow=6:feather=12"

// editOptions lays the original under the render for 改图 with a 改动幅度 below 1 and for 局部重绘: canvas = the
// original, denoise = how much may change, mask = where (white = redraw, the rest is kept pixel for pixel),
// facefix = render the masked part close up and paste it back (faces, hands, small text). The result has
// the original's size. A refine pass has its own canvas and is left alone.
func (pl Planner) editOptions(r *Recipe, plan *Plan, p model.Params, body map[string]any, opts []string) ([]string, error) {
	if (r.ID != "imgedit" && r.ID != "inpaint") || p.Str("canvas_ref") != "" {
		return opts, nil
	}
	strength := p.Num("edit_strength", 1)
	if strength <= 0 || strength > 1 {
		strength = 1
	}
	var mask string
	if r.ID == "inpaint" {
		path, err := pl.Refs.Resolve(p.Str("mask_ref"))
		if err != nil {
			return nil, err
		}
		mask = path
	}
	if strength >= 1 && mask == "" {
		return opts, nil // 改图 as before: the original as a reference only
	}
	var source string
	for _, m := range plan.Materials {
		if m.Slot == "source" {
			source = m.Path
			break
		}
	}
	opts = append(opts, "canvas="+source)
	if mask != "" {
		opts = append(opts, "mask="+mask+maskSpec)
		if p.Bool("facefix") {
			opts = append(opts, "facefix=on")
		}
	}
	if strength < 1 {
		opts = append(opts, "denoise="+f2(strength))
	}
	delete(body, "size") // the canvas sets it: the original's size
	return opts, nil
}
