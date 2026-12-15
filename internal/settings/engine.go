package settings

import (
	"math"

	"github.com/moyuwangzi/tela-workbench/internal/model"
)

// tela serve takes the LoRA only at startup (the checkpoint can change per request), so each slot keeps its
// own pair:
//
//	fl2va  — text / image / first-last-frame to video (and pictures without references)
//	ref2va — full reference, motion transfer, the director (and pictures with references)
//	image  — pictures; checkpoint "" = follow the two video slots, or a native MiniMax-H3-Image / Ideogram
//
// The video slots may also stack any number of extra (style) LoRAs, each with its own strength.
var Slots = []string{"fl2va", "ref2va", "image"}

const (
	// DefaultCheckpoint is the 10Eros hybrid: one model for every video recipe.
	DefaultCheckpoint = "10Eros_Max_8stepTurbo_v1.0_hybrid-int8_HQ.safetensors"
	// MaxSteps bounds a slot's own step count.
	MaxSteps  = 100
	keyEngine = "engine"
	keyLoaded = "engine_loaded"
)

// Style is an extra LoRA stacked on top of a slot's own.
type Style struct {
	File     string  `json:"file"`
	Strength float64 `json:"strength"`
}

// Slot is one engine slot's model pair.
type Slot struct {
	Checkpoint string  `json:"checkpoint"`
	Lora       string  `json:"lora"`
	Styles     []Style `json:"styles"`
	Steps      *int    `json:"steps"` // nil = what the model family calls for
}

// Engine is the three slots.
type Engine map[string]Slot

// Loaded is what tela serve currently runs.
type Loaded struct {
	Slot       string  `json:"slot,omitempty"`
	Checkpoint string  `json:"checkpoint,omitempty"`
	Lora       string  `json:"lora,omitempty"`
	Styles     []Style `json:"styles,omitempty"`
}

func round3(f float64) float64 { return math.Round(f*1000) / 1000 }

func styles(raw any) []Style {
	out := []Style{}
	list, _ := raw.([]any)
	for _, x := range list {
		m, ok := x.(map[string]any)
		if !ok {
			continue
		}
		file, _ := m["file"].(string)
		if file == "" {
			continue
		}
		out = append(out, Style{File: file, Strength: round3(model.ToFloat(m["strength"], 1.0))})
	}
	return out
}

func steps(raw any) *int {
	f := model.ToFloat(raw, math.NaN())
	if math.IsNaN(f) {
		return nil
	}
	n := int(f)
	if n < 1 || n > MaxSteps {
		return nil
	}
	return &n
}

// EngineFromRaw normalizes a decoded engine document: the old single-model file, missing slots, bad values.
func EngineFromRaw(raw map[string]any) Engine {
	if ck, ok := raw["checkpoint"]; ok { // older single-model file: the same pair in both video slots
		lora, _ := raw["lora"].(string)
		if lora == "" {
			lora = "none"
		}
		slot := map[string]any{"checkpoint": ck, "lora": lora}
		raw = map[string]any{"fl2va": slot, "ref2va": slot}
	}
	out := Engine{}
	for _, s := range Slots {
		d, _ := raw[s].(map[string]any)
		ck, _ := d["checkpoint"].(string)
		lora, _ := d["lora"].(string)
		slot := Slot{Checkpoint: ck, Lora: lora, Styles: []Style{}, Steps: steps(d["steps"])}
		if s == "image" {
			slot.Lora = "none"
			if ck != "" {
				slot.Styles = styles(d["styles"]) // the image slot's style LoRAs only apply to its own model
			}
		} else {
			if slot.Checkpoint == "" {
				slot.Checkpoint = DefaultCheckpoint
			}
			if slot.Lora == "" {
				slot.Lora = "none"
			}
			slot.Styles = styles(d["styles"])
		}
		out[s] = slot
	}
	return out
}

// Engine reads the slots.
func (s Store) Engine() (Engine, error) {
	var raw map[string]any
	if _, err := s.DB.GetSetting(keyEngine, &raw); err != nil {
		return nil, err
	}
	return EngineFromRaw(raw), nil
}

// SaveEngine replaces the given slots (nil = keep) and returns all three.
func (s Store) SaveEngine(slots map[string]*Slot) (Engine, error) {
	var raw map[string]any
	var out Engine
	err := s.DB.UpdateSetting(keyEngine, &raw, func(bool) error {
		merged := EngineFromRaw(raw)
		for _, name := range Slots {
			sl := slots[name]
			if sl == nil {
				continue
			}
			n := Slot{Checkpoint: sl.Checkpoint, Lora: sl.Lora, Styles: []Style{}, Steps: sl.Steps}
			if n.Lora == "" {
				n.Lora = "none"
			}
			if name != "image" || n.Checkpoint != "" {
				for _, st := range sl.Styles {
					if st.File != "" {
						n.Styles = append(n.Styles, Style{File: st.File, Strength: round3(st.Strength)})
					}
				}
			}
			if n.Steps != nil && (*n.Steps < 1 || *n.Steps > MaxSteps) {
				n.Steps = nil
			}
			merged[name] = n
		}
		out = merged
		raw = toRaw(merged)
		return nil
	})
	return out, err
}

func toRaw(e Engine) map[string]any {
	raw := map[string]any{}
	for k, v := range e {
		styles := make([]any, len(v.Styles))
		for i, st := range v.Styles {
			styles[i] = map[string]any{"file": st.File, "strength": st.Strength}
		}
		var stp any
		if v.Steps != nil {
			stp = float64(*v.Steps)
		}
		raw[k] = map[string]any{"checkpoint": v.Checkpoint, "lora": v.Lora, "styles": styles, "steps": stp}
	}
	return raw
}

// PutEngine replaces all slots (the migration).
func (s Store) PutEngine(e Engine) error { return s.DB.PutSetting(keyEngine, toRaw(e)) }

// Loaded reads what tela serve runs (empty when it never started).
func (s Store) Loaded() Loaded {
	var l Loaded
	s.DB.GetSetting(keyLoaded, &l)
	return l
}

// SetLoaded records what tela serve runs: at start, and when a request switches the checkpoint.
func (s Store) SetLoaded(l Loaded) error { return s.DB.PutSetting(keyLoaded, l) }
