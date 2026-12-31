package llm

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"slices"
	"strings"
	"sync"
	"time"
)

// Thinking effort: how long a reasoning model thinks before it writes a prompt. The levels differ between
// models, so they are asked from the API when it says (the model lists of DeepSeek and OpenRouter, llama.cpp,
// Ollama); any other API gets the usual levels as reasoning_effort, and if it refuses one, the request goes
// again without. A level picked for another AI becomes the nearest one this AI has.

// EffortLevels are all the levels there are, lowest first; "" is what the provider does by itself.
var EffortLevels = []string{"none", "minimal", "low", "medium", "high", "xhigh", "max"}

// ValidEffort: "" or one of EffortLevels.
func ValidEffort(v string) bool { return v == "" || slices.Contains(EffortLevels, v) }

type effortKey struct{}

// WithEffort makes the Chat calls under ctx think this hard ("" = the provider's own default).
func WithEffort(ctx context.Context, level string) context.Context {
	if level == "" || !ValidEffort(level) {
		return ctx
	}
	return context.WithValue(ctx, effortKey{}, level)
}

func effortFrom(ctx context.Context) string {
	v, _ := ctx.Value(effortKey{}).(string)
	return v
}

// how the level is sent
const (
	sendEffort     = ""           // reasoning_effort
	sendOpenRouter = "openrouter" // reasoning.effort
	sendTemplate   = "template"   // llama.cpp: reasoning_effort + chat_template_kwargs.enable_thinking
)

const (
	noThinking   = "这个模型没有思考过程，或者思考强度不能调"
	alwaysThinks = "这个模型每次都会思考，思考强度不能调"
)

// Effort is what the AI in use can do.
type Effort struct {
	Levels  []string `json:"levels"`  // lowest first; empty = it has no such setting
	Default string   `json:"default"` // what it does by itself, "" = not known
	Switch  bool     `json:"switch"`  // only on ("high") and off ("none")
	Asked   bool     `json:"asked"`   // the API said so; false: the usual levels
	Why     string   `json:"why"`     // with no levels: why
	send    string
}

// usualLevels are the template for an API that does not say what it takes.
func usualLevels() Effort {
	return Effort{Levels: []string{"none", "low", "medium", "high"}}
}

// fields are the request fields for a level this AI has.
func (e Effort) fields(level string) map[string]any {
	switch e.send {
	case sendOpenRouter:
		return map[string]any{"reasoning": map[string]any{"effort": level}}
	case sendTemplate:
		out := map[string]any{"chat_template_kwargs": map[string]any{"enable_thinking": level != "none"}}
		if level == "none" || !e.Switch {
			out["reasoning_effort"] = level
		}
		return out
	}
	return map[string]any{"reasoning_effort": level}
}

// Nearest is the level closest to want among levels ("" when there are none). A tie goes to the lower one.
func Nearest(levels []string, want string) string {
	w := slices.Index(EffortLevels, want)
	best, dist := "", len(EffortLevels)+1
	if w < 0 {
		return ""
	}
	for _, l := range levels {
		if l == "none" && want != "none" && len(levels) > 1 { // asked to think: never turned off instead
			continue
		}
		d := slices.Index(EffortLevels, l) - w
		if d < 0 {
			d = -d
		}
		if d < dist {
			best, dist = l, d
		}
	}
	return best
}

// ---------------------------------------------------------------- asking the server

type effortMemo struct {
	sync.Mutex
	seen    map[string]effortSeen
	refused map[string]bool // "base model level": the API said no to it
}

type effortSeen struct {
	e  Effort
	at time.Time
}

const effortFresh = 10 * time.Minute

// EffortOf is what the active provider's model can do.
func (c *Client) EffortOf(ctx context.Context) (Effort, error) {
	base, key, model, _, err := c.endpoint()
	if err != nil {
		return Effort{}, err
	}
	return c.effortFor(ctx, base, key, model), nil
}

func (c *Client) effortFor(ctx context.Context, base, key, model string) Effort {
	id := base + " " + model
	c.efforts.Lock()
	s, ok := c.efforts.seen[id]
	c.efforts.Unlock()
	if !ok || time.Since(s.at) > effortFresh {
		s = effortSeen{at: time.Now()}
		s.e = askEffort(ctx, base, key, model)
		if ctx.Err() == nil {
			c.efforts.Lock()
			if c.efforts.seen == nil {
				c.efforts.seen = map[string]effortSeen{}
			}
			c.efforts.seen[id] = s
			c.efforts.Unlock()
		}
	}
	// levels this API refused before are not offered again
	e := s.e
	c.efforts.Lock()
	defer c.efforts.Unlock()
	e.Levels = []string{}
	for _, l := range s.e.Levels {
		if !c.efforts.refused[id+" "+l] {
			e.Levels = append(e.Levels, l)
		}
	}
	if len(e.Levels) == 0 && e.Why == "" {
		e.Why = "这个接口不接受思考强度，已改用它自己的默认"
	}
	return e
}

func (c *Client) refuseEffort(base, model, level string) {
	c.efforts.Lock()
	defer c.efforts.Unlock()
	if c.efforts.refused == nil {
		c.efforts.refused = map[string]bool{}
	}
	c.efforts.refused[base+" "+model+" "+level] = true
}

// askJSON is one short request to the provider; false when it does not answer with JSON.
func askJSON(ctx context.Context, method, addr, key string, body, out any) bool {
	ctx, cancel := context.WithTimeout(ctx, 4*time.Second)
	defer cancel()
	var rd io.Reader
	if body != nil {
		b, _ := json.Marshal(body)
		rd = bytes.NewReader(b)
	}
	req, err := http.NewRequestWithContext(ctx, method, addr, rd)
	if err != nil {
		return false
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if key != "" {
		req.Header.Set("Authorization", "Bearer "+key)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return false
	}
	defer resp.Body.Close()
	return resp.StatusCode == http.StatusOK && json.NewDecoder(io.LimitReader(resp.Body, 32<<20)).Decode(out) == nil
}

// modelEntry is what a model list may say about thinking: DeepSeek's effort, OpenRouter's reasoning.
type modelEntry struct {
	ID     string `json:"id"`
	Effort *struct {
		Levels  []string `json:"supported_levels"`
		Default string   `json:"default_level"`
	} `json:"effort"`
	Reasoning *struct {
		Efforts   json.RawMessage `json:"supported_efforts"`
		Default   string          `json:"default_effort"`
		Mandatory bool            `json:"mandatory"`
	} `json:"reasoning"`
}

// askEffort asks the API what a model can do: its model list, llama.cpp's /props, Ollama's /api/show.
func askEffort(ctx context.Context, base, key, model string) Effort {
	router := strings.Contains(base, "://openrouter.ai/")
	var list struct {
		Data []modelEntry `json:"data"`
	}
	if model != "" && askJSON(ctx, "GET", strings.TrimRight(base, "/")+"/models", key, nil, &list) {
		for _, m := range list.Data {
			if m.ID == model {
				if e, ok := listedEffort(m, router); ok {
					return e
				}
			}
		}
	}
	if router {
		e := usualLevels()
		e.send = sendOpenRouter
		return e
	}
	return probeServer(ctx, base, key, model)
}

// listedEffort reads a model's entry in the list; false when it says nothing about thinking.
func listedEffort(m modelEntry, router bool) (Effort, bool) {
	if m.Effort != nil { // DeepSeek: the levels with thinking on; "none" turns it off and is not listed
		l := ordered(append([]string{"none"}, m.Effort.Levels...))
		return Effort{Levels: l, Default: m.Effort.Default, Asked: true}, len(l) > 1
	}
	r := m.Reasoning
	if r == nil {
		return Effort{Levels: []string{}, Asked: true, Why: noThinking}, router
	}
	e := Effort{Asked: true, Default: r.Default, send: sendOpenRouter}
	var levels []string
	switch {
	case r.Efforts == nil: // it thinks, but the level is not for choosing
		levels = []string{"high"}
		e.Switch = true
	case string(r.Efforts) == "null": // every level
		levels = EffortLevels
	default:
		json.Unmarshal(r.Efforts, &levels)
	}
	levels = slices.DeleteFunc(slices.Clone(levels), func(l string) bool { return l == "none" })
	if !r.Mandatory {
		levels = append(levels, "none")
	}
	if e.Levels = ordered(levels); len(e.Levels) < 2 {
		return Effort{Levels: []string{}, Asked: true, Why: alwaysThinks}, true
	}
	return e, true
}

// probeServer asks a llama.cpp or Ollama server; anything else gets the usual levels.
func probeServer(ctx context.Context, base, key, model string) Effort {
	root := strings.TrimSuffix(strings.TrimRight(base, "/"), "/v1")

	var props struct {
		Template *string `json:"chat_template"`
		Caps     struct {
			Levels *[]string `json:"reasoning_effort_levels"`
		} `json:"chat_template_caps"`
	}
	if askJSON(ctx, "GET", root+"/props", key, nil, &props) && props.Template != nil {
		return templateEffort(*props.Template, props.Caps.Levels)
	}
	var show struct {
		Capabilities []string `json:"capabilities"`
		Thinking     *struct {
			Values  []any `json:"values"`
			Default any   `json:"default"`
		} `json:"thinking"`
	}
	if model != "" && askJSON(ctx, "POST", root+"/api/show", key, map[string]string{"model": model}, &show) &&
		(show.Capabilities != nil || show.Thinking != nil) {
		if show.Thinking != nil {
			return ollamaEffort(show.Thinking.Values, show.Thinking.Default)
		}
		if !slices.Contains(show.Capabilities, "thinking") {
			return Effort{Levels: []string{}, Asked: true, Why: noThinking}
		}
		return Effort{Levels: []string{"none", "high"}, Switch: true, Asked: true}
	}
	return usualLevels()
}

func ordered(levels []string) []string {
	out := []string{}
	for _, l := range EffortLevels {
		if slices.Contains(levels, l) {
			out = append(out, l)
		}
	}
	return out
}

// templateEffort reads a llama.cpp chat template: the levels it renders, else whether thinking can be turned off.
func templateEffort(template string, levels *[]string) Effort {
	canStop := strings.Contains(template, "enable_thinking")
	if levels != nil {
		if l := ordered(*levels); len(l) > 1 {
			if canStop && l[0] != "none" {
				l = append([]string{"none"}, l...)
			}
			return Effort{Levels: l, Asked: true, send: sendTemplate}
		}
	} else if strings.Contains(template, "reasoning_effort") {
		l := []string{"low", "medium", "high"}
		if canStop {
			l = append([]string{"none"}, l...)
		}
		return Effort{Levels: l, Asked: true, send: sendTemplate}
	}
	if canStop {
		return Effort{Levels: []string{"none", "high"}, Switch: true, Asked: true, send: sendTemplate}
	}
	return Effort{Levels: []string{}, Asked: true, Why: noThinking}
}

func ollamaEffort(values []any, def any) Effort {
	var names []string
	on, off := false, false
	for _, v := range values {
		switch x := v.(type) {
		case string:
			names = append(names, x)
		case bool:
			on, off = on || x, off || !x
		}
	}
	e := Effort{Asked: true}
	e.Default, _ = def.(string)
	if b, ok := def.(bool); ok {
		e.Default = map[bool]string{true: "high", false: "none"}[b]
	}
	switch l := ordered(names); {
	case len(l) > 0:
		if off && l[0] != "none" {
			l = append([]string{"none"}, l...)
		}
		e.Levels = l
	case on && off:
		e.Levels, e.Switch = []string{"none", "high"}, true
	default:
		e.Levels, e.Why = []string{}, noThinking
	}
	return e
}
