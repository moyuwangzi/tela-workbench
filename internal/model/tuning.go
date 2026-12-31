package model

import (
	"math"
	"slices"
)

// Samplers are the ones a job may ask for (tela's names) besides the one its model is made for.
var Samplers = []string{"euler", "lcm", "res_multistep", "dpmpp_2m", "dpmpp_2m_sde", "er_sde", "res_2s"}

// Bounds of the numbers in 「高级设置」.
const (
	ShiftMin, ShiftMax     = 1.0, 20.0
	SparkKeepMin           = 0.05
	SparkKeepMax           = 0.8
	StepsMax, CFGMax       = 60, 15.0
	negativeMax, dialsKeep = 2000, 4
)

// Tuning is what 「高级设置」 adds to a job besides its steps, CFG and negative prompt. Nothing set = the
// model's own sampling and what 「设置 › 加速」 says.
type Tuning struct {
	Sampler   string   `json:"sampler,omitempty"`
	Shift     *float64 `json:"shift,omitempty"`      // the picture's timestep shift (the sound's stays 3)
	Spark     string   `json:"spark,omitempty"`      // on | off, "" = as in the settings
	SparkKeep *float64 `json:"spark_keep,omitempty"` // how much of the attention Spark keeps (tela: spark-topk)
	RefCache  string   `json:"ref_cache,omitempty"`  // on | off, "" = as in the settings
	Effort    string   `json:"effort,omitempty"`     // how hard the AI thinks about the prompt (internal/llm)
}

// Problem says which field is wrong ("" = none).
func (t Tuning) Problem() string {
	onOff := func(v string) bool { return v == "" || v == "on" || v == "off" }
	switch {
	case t.Sampler != "" && !slices.Contains(Samplers, t.Sampler):
		return "sampler 不认识"
	case t.Shift != nil && !(*t.Shift >= ShiftMin && *t.Shift <= ShiftMax):
		return "shift 要在 1 到 20 之间"
	case !onOff(t.Spark):
		return "spark 只能是 on / off"
	case t.SparkKeep != nil && !(*t.SparkKeep >= SparkKeepMin && *t.SparkKeep <= SparkKeepMax):
		return "spark_keep 要在 0.05 到 0.8 之间"
	case !onOff(t.RefCache):
		return "ref_cache 只能是 on / off"
	case t.Effort != "" && !slices.Contains(efforts, t.Effort):
		return "effort 不认识"
	}
	return ""
}

var efforts = []string{"none", "minimal", "low", "medium", "high", "xhigh", "max"}

// ShotAdv is a storyboard shot's 「高级设置」.
type ShotAdv struct {
	Seed     *int64   `json:"seed,omitempty"`
	Steps    *int     `json:"steps,omitempty"`
	CFG      *float64 `json:"cfg,omitempty"`
	Negative string   `json:"negative,omitempty"`
	Guidance bool     `json:"guidance,omitempty"`
	SLG      bool     `json:"slg,omitempty"`
	Dials    []Dial   `json:"dials,omitempty"`
	Tuning
}

// Dial is one steering vector with its strength.
type Dial struct {
	Name     string  `json:"name"`
	Strength float64 `json:"strength"`
}

// CleanShotAdv reads a shot's advanced settings from what the page sends, dropping what does not fit; nil =
// nothing set.
func CleanShotAdv(raw any) *ShotAdv {
	m, _ := raw.(map[string]any)
	var a ShotAdv
	set := false
	num := func(k string, lo, hi float64) *float64 {
		v, ok := m[k].(float64)
		if !ok || math.IsNaN(v) || v < lo || v > hi {
			return nil
		}
		set = true
		return &v
	}
	pick := func(k string, from []string) string {
		v, _ := m[k].(string)
		if v == "" || !slices.Contains(from, v) {
			return ""
		}
		set = true
		return v
	}
	if v := num("seed", 0, 1<<53); v != nil {
		n := int64(*v)
		a.Seed = &n
	}
	if v := num("steps", 1, StepsMax); v != nil {
		n := int(*v)
		a.Steps = &n
	}
	a.CFG = num("cfg", 0, CFGMax)
	a.Shift = num("shift", ShiftMin, ShiftMax)
	a.SparkKeep = num("spark_keep", SparkKeepMin, SparkKeepMax)
	a.Sampler = pick("sampler", Samplers)
	a.Spark, a.RefCache = pick("spark", []string{"on", "off"}), pick("ref_cache", []string{"on", "off"})
	a.Effort = pick("effort", efforts)
	if s, _ := m["negative"].(string); s != "" {
		if r := []rune(s); len(r) > negativeMax {
			s = string(r[:negativeMax])
		}
		a.Negative, set = s, true
	}
	a.Guidance, a.SLG = Truthy(m["guidance"]), Truthy(m["slg"])
	set = set || a.Guidance || a.SLG
	list, _ := m["dials"].([]any)
	for _, x := range list {
		d, _ := x.(map[string]any)
		name, _ := d["name"].(string)
		if name == "" || len(name) > 200 || len(a.Dials) >= dialsKeep {
			continue
		}
		a.Dials = append(a.Dials, Dial{Name: name, Strength: math.Max(-3, math.Min(3, ToFloat(d["strength"], 1)))})
		set = true
	}
	if !set {
		return nil
	}
	return &a
}
