package settings

import (
	"encoding/json"
	"path/filepath"
	"strings"
	"testing"

	"github.com/moyuwangzi/tela-workbench/internal/store"
)

func newStore(t *testing.T) Store {
	db, err := store.Open(filepath.Join(t.TempDir(), "wb.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	return Store{DB: db}
}

func ptr[T any](v T) *T { return &v }

func TestLLMFromLegacyFlat(t *testing.T) {
	l := LLMFromLegacy(map[string]any{"llm_provider": "custom", "llm_base_url": "https://api.deepseek.com/v1",
		"llm_api_key": "sk", "llm_model": "deepseek-chat", "llm_temperature": 0.5})
	if len(l.Profiles) != 2 || l.Profiles[0].ID != LocalProfileID {
		t.Fatalf("profiles: %+v", l.Profiles)
	}
	p := l.Profiles[1]
	if l.Active != p.ID || p.Name != "deepseek.com/v1" && p.Name != "deepseek.com" || p.APIKey != "sk" || p.Model != "deepseek-chat" || p.Temperature != 0.5 {
		t.Fatalf("custom profile: %+v active %s", p, l.Active)
	}
	local := LLMFromLegacy(map[string]any{"llm_provider": "local_llama", "llm_model": "qwen"})
	if len(local.Profiles) != 1 || local.Profiles[0].Model != "qwen" || local.Active != LocalProfileID {
		t.Fatalf("local: %+v", local)
	}
}

func TestLLMFromLegacyProfiles(t *testing.T) {
	var raw map[string]any
	json.Unmarshal([]byte(`{"llm_profiles":[{"id":"p1","name":"X","provider":"custom","base_url":"https://x/v1","api_key":"k","model":"m","temperature":0.2,"max_tokens":4096}],"llm_active":"gone"}`), &raw)
	l := LLMFromLegacy(raw)
	if len(l.Profiles) != 2 || l.Profiles[0].Provider != "local_llama" || l.Active != LocalProfileID {
		t.Fatalf("%+v", l)
	}
	if l.Profiles[1].MaxTokens != 4096 || l.Profiles[1].APIKey != "k" {
		t.Fatalf("%+v", l.Profiles[1])
	}
}

func TestProfiles(t *testing.T) {
	s := newStore(t)
	id, err := s.SaveProfile(ProfileChange{BaseURL: ptr(" https://api.example.com/v1/ "), APIKey: ptr("secret")}, true)
	if err != nil {
		t.Fatal(err)
	}
	p, _ := s.Profile(id)
	if p.BaseURL != "https://api.example.com/v1" || p.Name != "example.com" || p.APIKey != "secret" {
		t.Fatalf("%+v", p)
	}
	// an empty key keeps the saved one; clear removes it
	s.SaveProfile(ProfileChange{ID: id, APIKey: ptr(""), Model: ptr("m1")}, true)
	if p, _ := s.Profile(id); p.APIKey != "secret" || p.Model != "m1" {
		t.Fatalf("%+v", p)
	}
	pub, _ := s.Public()
	b, _ := json.Marshal(pub)
	if strings.Contains(string(b), "secret") {
		t.Fatal("key sent to the browser")
	}
	s.SaveProfile(ProfileChange{ID: id, ClearAPIKey: true}, false)
	if p, _ := s.Profile(id); p.APIKey != "" {
		t.Fatal("key not cleared")
	}
	if _, err := s.SaveProfile(ProfileChange{Provider: "local_llama"}, true); err == nil {
		t.Fatal("second local llama allowed")
	}
	if err := s.DeleteProfile(LocalProfileID); err == nil {
		t.Fatal("local llama deleted")
	}
	if err := s.ActivateProfile(LocalProfileID); err != nil {
		t.Fatal(err)
	}
	if err := s.DeleteProfile(id); err != nil {
		t.Fatal(err)
	}
	l, _ := s.LLM()
	if len(l.Profiles) != 1 || l.Active != LocalProfileID {
		t.Fatalf("%+v", l)
	}
}

func TestEngineFromRaw(t *testing.T) {
	old := EngineFromRaw(map[string]any{"checkpoint": "a.safetensors", "lora": ""})
	if old["fl2va"].Checkpoint != "a.safetensors" || old["ref2va"].Lora != "none" || old["image"].Checkpoint != "" {
		t.Fatalf("%+v", old)
	}
	var raw map[string]any
	json.Unmarshal([]byte(`{"fl2va":{"checkpoint":"","lora":"x.safetensors","styles":[{"file":"s.safetensors","strength":0.81234},{"file":""}],"steps":500},
		"image":{"checkpoint":"","styles":[{"file":"s.safetensors"}],"steps":12}}`), &raw)
	e := EngineFromRaw(raw)
	f := e["fl2va"]
	if f.Checkpoint != DefaultCheckpoint || len(f.Styles) != 1 || f.Styles[0].Strength != 0.812 || f.Steps != nil {
		t.Fatalf("%+v", f)
	}
	if len(e["image"].Styles) != 0 || *e["image"].Steps != 12 || e["image"].Lora != "none" {
		t.Fatalf("%+v", e["image"])
	}
	if e["ref2va"].Checkpoint != DefaultCheckpoint {
		t.Fatal("missing slot default")
	}
}

func TestSaveEngine(t *testing.T) {
	s := newStore(t)
	e, err := s.SaveEngine(map[string]*Slot{"image": {Checkpoint: "ideogram/x.safetensors", Styles: []Style{{File: "i.safetensors", Strength: 0.5}}}})
	if err != nil {
		t.Fatal(err)
	}
	if e["image"].Checkpoint != "ideogram/x.safetensors" || len(e["image"].Styles) != 1 || e["fl2va"].Checkpoint != DefaultCheckpoint {
		t.Fatalf("%+v", e)
	}
	again, _ := s.Engine()
	if again["image"].Styles[0].File != "i.safetensors" {
		t.Fatalf("%+v", again)
	}
	s.SetLoaded(Loaded{Slot: "fl2va", Checkpoint: "c", Lora: "none"})
	if l := s.Loaded(); l.Checkpoint != "c" {
		t.Fatalf("%+v", l)
	}
}
