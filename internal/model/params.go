package model

import (
	"encoding/json"
	"math"
	"strconv"
)

// Params are a job's settings as the browser sent them, plus what finishing passes and the director add
// (canvas_ref, upscale_src, extend_ref …). They stay a JSON object so a take's record round-trips exactly
// (复用参数 sends them back); the accessors read them with the defaults the code expects.
type Params map[string]any

// Clone copies the params (nested values are copied through JSON, so the copy is independent).
func (p Params) Clone() Params {
	if p == nil {
		return Params{}
	}
	b, _ := json.Marshal(p)
	var out Params
	json.Unmarshal(b, &out)
	return out
}

// Has reports whether a key is present and not null.
func (p Params) Has(k string) bool {
	v, ok := p[k]
	return ok && v != nil
}

// Str reads a string ("" when missing or not a string).
func (p Params) Str(k string) string {
	s, _ := p[k].(string)
	return s
}

// Num reads a number, with a default for missing / null / unreadable values.
func (p Params) Num(k string, def float64) float64 {
	return ToFloat(p[k], def)
}

// Int reads an integer, with a default.
func (p Params) Int(k string, def int) int {
	f := ToFloat(p[k], math.NaN())
	if math.IsNaN(f) {
		return def
	}
	return int(f)
}

// Bool reads a flag (Python truthiness: non-empty, non-zero).
func (p Params) Bool(k string) bool { return Truthy(p[k]) }

// Strs reads a list of strings, skipping anything else.
func (p Params) Strs(k string) []string { return ToStrs(p[k]) }

// Inputs reads the material slots: {"refs": ["u:…"], "video": ["o:…"]}.
func (p Params) Inputs() map[string][]string {
	out := map[string][]string{}
	m, _ := p["inputs"].(map[string]any)
	for k, v := range m {
		out[k] = ToStrs(v)
	}
	return out
}

// SetInputs replaces the material slots.
func (p Params) SetInputs(in map[string][]string) {
	m := map[string]any{}
	for k, v := range in {
		list := make([]any, len(v))
		for i, s := range v {
			list[i] = s
		}
		m[k] = list
	}
	p["inputs"] = m
}

// ToFloat reads a JSON number or numeric string.
func ToFloat(v any, def float64) float64 {
	switch x := v.(type) {
	case float64:
		return x
	case int:
		return float64(x)
	case int64:
		return float64(x)
	case json.Number:
		if f, err := x.Float64(); err == nil {
			return f
		}
	case string:
		if f, err := strconv.ParseFloat(x, 64); err == nil {
			return f
		}
	case bool:
		if x {
			return 1
		}
		return 0
	}
	return def
}

// ToStrs reads a list of strings.
func ToStrs(v any) []string {
	var out []string
	switch x := v.(type) {
	case []any:
		for _, e := range x {
			if s, ok := e.(string); ok {
				out = append(out, s)
			}
		}
	case []string:
		out = append(out, x...)
	}
	return out
}

// ToNums reads a list of numbers (anything else counts as -1).
func ToNums(v any) []float64 {
	var out []float64
	switch x := v.(type) {
	case []any:
		for _, e := range x {
			f, ok := e.(float64)
			if !ok {
				f = -1
			}
			out = append(out, f)
		}
	case []float64:
		out = append(out, x...)
	}
	return out
}

// Truthy is Python's truth test for decoded JSON.
func Truthy(v any) bool {
	switch x := v.(type) {
	case nil:
		return false
	case bool:
		return x
	case float64:
		return x != 0
	case int:
		return x != 0
	case string:
		return x != ""
	case []any:
		return len(x) > 0
	case map[string]any:
		return len(x) > 0
	}
	return true
}
