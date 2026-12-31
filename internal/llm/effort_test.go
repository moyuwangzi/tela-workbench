package llm

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/moyuwangzi/tela-workbench/internal/config"
	"github.com/moyuwangzi/tela-workbench/internal/settings"
	"github.com/moyuwangzi/tela-workbench/internal/store"
)

func TestNearest(t *testing.T) {
	ds := []string{"none", "low", "high", "max"}
	for _, c := range []struct{ want, got string }{{"medium", "low"}, {"minimal", "low"}, {"xhigh", "high"}, {"none", "none"}, {"max", "max"}} {
		if got := Nearest(ds, c.want); got != c.got {
			t.Errorf("Nearest(%s) = %s, want %s", c.want, got, c.got)
		}
	}
	if got := Nearest([]string{"low", "high"}, "none"); got != "low" {
		t.Errorf("a model that always thinks: %q", got)
	}
	if got := Nearest([]string{"none", "high"}, "minimal"); got != "high" {
		t.Errorf("asked to think: %q", got)
	}
	if got := Nearest(nil, "high"); got != "" {
		t.Errorf("no levels: %q", got)
	}
}

func TestEffortFields(t *testing.T) {
	for _, c := range []struct {
		e           Effort
		level, want string
	}{
		{usualLevels(), "none", `{"reasoning_effort":"none"}`},
		{Effort{send: sendOpenRouter}, "low", `{"reasoning":{"effort":"low"}}`},
		{Effort{send: sendTemplate, Switch: true}, "high", `{"chat_template_kwargs":{"enable_thinking":true}}`},
		{Effort{send: sendTemplate}, "none", `{"chat_template_kwargs":{"enable_thinking":false},"reasoning_effort":"none"}`},
	} {
		if b, _ := json.Marshal(c.e.fields(c.level)); string(b) != c.want {
			t.Errorf("got %s, want %s", b, c.want)
		}
	}
}

// fakeAPI is a provider; routes answer a path with JSON, chat sees each chat body and returns a status.
func fakeAPI(t *testing.T, routes map[string]string, chat func(map[string]any) int) (*Client, *[]map[string]any) {
	var calls []map[string]any
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, "/chat/completions") {
			var b map[string]any
			json.NewDecoder(r.Body).Decode(&b)
			calls = append(calls, b)
			w.WriteHeader(chat(b))
			w.Write([]byte(`{"choices":[{"message":{"content":"ok"}}]}`))
			return
		}
		if a, ok := routes[r.URL.Path]; ok {
			w.Write([]byte(a))
			return
		}
		http.NotFound(w, r)
	}))
	t.Cleanup(srv.Close)
	db, err := store.Open(filepath.Join(t.TempDir(), "wb.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	set := settings.Store{DB: db}
	url, model := srv.URL+"/v1", "some-model"
	if _, err := set.SaveProfile(settings.ProfileChange{Provider: "custom", BaseURL: &url, Model: &model}, true); err != nil {
		t.Fatal(err)
	}
	return &Client{Cfg: &config.Config{}, Settings: set}, &calls
}

func say(t *testing.T, c *Client, level string) {
	t.Helper()
	if out, err := c.Chat(WithEffort(context.Background(), level), "", []Part{Text("hi")}, nil, nil); err != nil || out != "ok" {
		t.Fatalf("%s: %q %v", level, out, err)
	}
}

func TestProbes(t *testing.T) {
	ok := func(map[string]any) int { return 200 }
	for name, c := range map[string]struct {
		routes map[string]string
		levels []string
		sw     bool
	}{
		"llama.cpp with levels": {map[string]string{"/props": `{"chat_template":"{% if enable_thinking %}","chat_template_caps":{"reasoning_effort_levels":["low","high","xhigh"]}}`},
			[]string{"none", "low", "high", "xhigh"}, false},
		"llama.cpp on and off": {map[string]string{"/props": `{"chat_template":"{% if enable_thinking %}","chat_template_caps":{"reasoning_effort_levels":[]}}`}, []string{"none", "high"}, true},
		"llama.cpp plain":      {map[string]string{"/props": `{"chat_template":"{{ messages }}"}`}, []string{}, false},
		"ollama levels":        {map[string]string{"/api/show": `{"thinking":{"values":["low","medium","high"],"default":"medium"}}`}, []string{"low", "medium", "high"}, false},
		"ollama switch":        {map[string]string{"/api/show": `{"thinking":{"values":[true,false],"default":true}}`}, []string{"none", "high"}, true},
		"ollama never":         {map[string]string{"/api/show": `{"capabilities":["completion"]}`}, []string{}, false},
		"unknown":              {nil, []string{"none", "low", "medium", "high"}, false},
	} {
		cl, _ := fakeAPI(t, c.routes, ok)
		e, err := cl.EffortOf(context.Background())
		if err != nil || !reflect.DeepEqual(e.Levels, c.levels) || e.Switch != c.sw {
			t.Errorf("%s: %+v %v", name, e, err)
		}
	}
}

func TestModelList(t *testing.T) {
	for _, c := range []struct {
		entry  string
		router bool
		ok     bool
		levels string
	}{
		{`{"effort":{"supported_levels":["low","high","max"],"default_level":"high"}}`, false, true, "none low high max"},
		{`{"effort":{"supported_levels":[]}}`, false, false, "none"},
		{`{"id":"plain"}`, false, false, ""},
		{`{"id":"plain"}`, true, true, ""},
		{`{"reasoning":{"supported_efforts":["high","low"],"mandatory":true}}`, true, true, "low high"},
		{`{"reasoning":{"supported_efforts":["xhigh","high","low","none"]}}`, true, true, "none low high xhigh"},
		{`{"reasoning":{"mandatory":true}}`, true, true, ""},
		{`{"reasoning":{}}`, true, true, "none high"},
	} {
		var m modelEntry
		json.Unmarshal([]byte(c.entry), &m)
		e, ok := listedEffort(m, c.router)
		if got := strings.Join(e.Levels, " "); ok != c.ok || got != c.levels {
			t.Errorf("%s: %q %v, want %q %v", c.entry, got, ok, c.levels, c.ok)
		}
	}
	// asked over HTTP, before anything else
	cl, _ := fakeAPI(t, map[string]string{"/v1/models": `{"data":[{"id":"some-model","effort":{"supported_levels":["low","max"],"default_level":"low"}}]}`},
		func(map[string]any) int { return 200 })
	if e, _ := cl.EffortOf(context.Background()); !e.Asked || e.Default != "low" || strings.Join(e.Levels, " ") != "none low max" {
		t.Errorf("model list: %+v", e)
	}
}

func TestChatSendsEffort(t *testing.T) {
	c, calls := fakeAPI(t, nil, func(map[string]any) int { return 200 })
	say(t, c, "")
	say(t, c, "high")
	if _, has := (*calls)[0]["reasoning_effort"]; has {
		t.Error("the default must send nothing")
	}
	if (*calls)[1]["reasoning_effort"] != "high" {
		t.Errorf("sent %v", (*calls)[1])
	}
}

// An API that refuses the level: the prompt is still written, and that level is not tried or offered again.
func TestRefusedEffort(t *testing.T) {
	c, calls := fakeAPI(t, nil, func(b map[string]any) int {
		if b["reasoning_effort"] == "none" {
			return 400
		}
		return 200
	})
	say(t, c, "none")
	if n := len(*calls); n != 2 {
		t.Fatalf("%d requests, want 2", n)
	}
	e, _ := c.EffortOf(context.Background())
	if strings.Join(e.Levels, " ") != "low medium high" {
		t.Errorf("levels after the refusal: %v", e.Levels)
	}
	say(t, c, "none") // now the lowest it takes
	if last := (*calls)[len(*calls)-1]; len(*calls) != 3 || last["reasoning_effort"] != "low" {
		t.Errorf("third request: %v", last)
	}
}
