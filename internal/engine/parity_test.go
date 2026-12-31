package engine

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/moyuwangzi/tela-workbench/internal/settings"
	"github.com/moyuwangzi/tela-workbench/internal/store"
	"github.com/moyuwangzi/tela-workbench/internal/testutil"

	"github.com/moyuwangzi/tela-workbench/internal/modeldirs"
)

// samplingMap is a Sampling as the Python code wrote it (None for what tela chooses).
func samplingMap(s Sampling) map[string]any {
	m := map[string]any{"sampler": nil, "steps": nil, "knots": s.Knots, "cfg": s.CFG, "auto": s.Auto, "label": s.Label}
	if s.Sampler != "" {
		m["sampler"] = s.Sampler
	}
	if s.Steps != 0 {
		m["steps"] = float64(s.Steps)
	}
	return m
}

// roundTrip turns a Go value into the generic JSON shape the fixture was decoded into.
func roundTrip(v any) any {
	b, _ := json.Marshal(v)
	for _, added := range []string{"分镜草稿、", `"board",`} { // a recipe the Python version does not have
		b = bytes.ReplaceAll(b, []byte(added), nil)
	}
	var out any
	json.Unmarshal(b, &out)
	return out
}

func profileMap(p Profile) map[string]any {
	m := roundTrip(p.Pair).(map[string]any)
	delete(m, "steps")
	for k, v := range samplingMap(p.Sampling) {
		m[k] = v
	}
	m["slot"] = p.Slot
	return m
}

type engineFixture struct {
	Role     map[string]string `json:"role"`
	Sampling []struct {
		Ck, Lora string
		Rec      map[string]any
	} `json:"sampling"`
	Pair []struct {
		Ck, Lora, Problem string
	} `json:"pair"`
	SlotProblem []struct {
		Slot, Ck, Lora, Problem string
	} `json:"slot_problem"`
	WithSteps []struct {
		Ck, Lora string
		Steps    *int
		Rec      map[string]any
	} `json:"with_steps"`
	LoraMode  map[string]string `json:"lora_mode"`
	Scenarios []struct {
		Name     string
		Config   map[string]any
		Engine   any
		Describe any
		Profiles map[string]map[string]any
		SlotFor  []struct {
			Recipe string
			Inputs map[string][]string
			Slot   string
		} `json:"slot_for"`
		Supports []struct {
			Recipe string
			Inputs map[string][]string
			OK     bool
		} `json:"supports"`
	} `json:"scenarios"`
	Available map[string]any `json:"available"`
}

func TestParityEngine(t *testing.T) {
	b, err := os.ReadFile(filepath.Join(testutil.Testdata(), "parity", "engine.json"))
	if err != nil {
		t.Fatal(err)
	}
	var f engineFixture
	if err := json.Unmarshal(b, &f); err != nil {
		t.Fatal(err)
	}
	for name, want := range f.Role {
		if got := RoleOf(name); got != want {
			t.Errorf("RoleOf(%q) = %q, want %q", name, got, want)
		}
	}
	// The Python version ran the 8-step LightX2V LoRAs at 25 steps: sampling_test.go says what is right.
	lightx2v := func(lora string) bool {
		return strings.Contains(lora, "lightx2v") || strings.Contains(lora, "h3_turbo")
	}
	for _, c := range f.Sampling {
		if lightx2v(c.Lora) {
			continue
		}
		if got := samplingMap(SamplingFor(c.Ck, c.Lora)); !reflect.DeepEqual(got, c.Rec) {
			t.Errorf("SamplingFor(%q, %q) = %v, want %v", c.Ck, c.Lora, got, c.Rec)
		}
	}
	for _, c := range f.Pair {
		if got := CheckPair(c.Ck, c.Lora); got != c.Problem {
			t.Errorf("CheckPair(%q, %q) = %q, want %q", c.Ck, c.Lora, got, c.Problem)
		}
	}
	for _, c := range f.SlotProblem {
		if got := SlotProblem(c.Slot, c.Ck, c.Lora); got != c.Problem {
			t.Errorf("SlotProblem(%q, %q, %q) = %q, want %q", c.Slot, c.Ck, c.Lora, got, c.Problem)
		}
	}
	for _, c := range f.WithSteps {
		if lightx2v(c.Lora) {
			continue
		}
		got := samplingMap(WithSteps(SamplingFor(c.Ck, c.Lora), c.Steps, c.Ck, c.Lora))
		if !reflect.DeepEqual(got, c.Rec) {
			t.Errorf("WithSteps(%q, %q, %v) = %v, want %v", c.Ck, c.Lora, c.Steps, got, c.Rec)
		}
	}

	models := testutil.Models(t)
	db, err := store.Open(filepath.Join(t.TempDir(), "wb.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	r := Rules{Models: modeldirs.Only(models), Settings: settings.Store{DB: db}}
	for name, want := range f.LoraMode {
		if got := r.LoraMode(name); got != want {
			t.Errorf("LoraMode(%q) = %q, want %q", name, got, want)
		}
	}
	av := roundTrip(r.Available()).(map[string]any)
	av["models_dir"] = ""
	delete(av, "comfy_dir") // not in the Python version
	if !reflect.DeepEqual(av, f.Available) {
		t.Errorf("Available\n got  %v\n want %v", av, f.Available)
	}

	for _, sc := range f.Scenarios {
		db.PutSetting("engine", sc.Config)
		eng := r.Engine()
		if got := roundTrip(eng); !reflect.DeepEqual(got, sc.Engine) {
			t.Errorf("%s: engine\n got  %v\n want %v", sc.Name, got, sc.Engine)
		}
		if got := roundTrip(r.Describe(eng)); !reflect.DeepEqual(got, sc.Describe) {
			t.Errorf("%s: describe\n got  %v\n want %v", sc.Name, got, sc.Describe)
		}
		for slot, want := range sc.Profiles {
			if got := roundTrip(profileMap(r.ProfileOf(slot, nil))); !reflect.DeepEqual(got, roundTrip(want)) {
				t.Errorf("%s: profile %s\n got  %v\n want %v", sc.Name, slot, got, want)
			}
		}
		for _, c := range sc.SlotFor {
			if got := r.SlotFor(c.Recipe, c.Inputs); got != c.Slot {
				t.Errorf("%s: SlotFor(%s, %v) = %s, want %s", sc.Name, c.Recipe, c.Inputs, got, c.Slot)
			}
		}
		for _, c := range sc.Supports {
			if got := r.Supports(c.Recipe, c.Inputs); got != c.OK {
				t.Errorf("%s: Supports(%s, %v) = %v, want %v", sc.Name, c.Recipe, c.Inputs, got, c.OK)
			}
		}
	}
}
