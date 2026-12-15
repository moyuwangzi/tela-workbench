// Package settings keeps what the user sets in the browser: the prompt-AI providers and the engine slots.
package settings

import (
	"crypto/rand"
	"encoding/hex"
	"strings"

	"github.com/moyuwangzi/tela-workbench/internal/apperr"
	"github.com/moyuwangzi/tela-workbench/internal/model"
	"github.com/moyuwangzi/tela-workbench/internal/store"
)

// Saved providers ("profiles"), one of them active. Each keeps its own address, key, model, temperature and
// output length, so switching between the local llama and an API never loses what was typed.
//
//	provider "local_llama": host / port from LLAMA_ENDPOINT_FILE, key from LLAMA_KEY_FILE (one such profile)
//	provider "custom":      any OpenAI-compatible endpoint
const (
	LocalProfileID = "local"
	keyLLM         = "llm"
)

// Profile is one prompt-AI provider.
type Profile struct {
	ID          string  `json:"id"`
	Name        string  `json:"name"`
	Provider    string  `json:"provider"`
	BaseURL     string  `json:"base_url"`
	APIKey      string  `json:"api_key"`
	Model       string  `json:"model"`
	Temperature float64 `json:"temperature"`
	MaxTokens   int     `json:"max_tokens"`
}

// LLM is the stored provider list.
type LLM struct {
	Profiles []Profile `json:"llm_profiles"`
	Active   string    `json:"llm_active"`
}

func defaultProfile() Profile {
	return Profile{Provider: "custom", Temperature: 0.7, MaxTokens: 12288}
}

func localProfile() Profile {
	p := defaultProfile()
	p.ID, p.Name, p.Provider = LocalProfileID, "本地 llama", "local_llama"
	return p
}

func newID() string {
	b := make([]byte, 4)
	rand.Read(b)
	return "p" + hex.EncodeToString(b)
}

// HostName names a provider after its address ("api.deepseek.com/v1" → "deepseek.com").
func HostName(url string) string {
	host := url
	if i := strings.Index(host, "://"); i >= 0 {
		host = host[i+3:]
	}
	host, _, _ = strings.Cut(host, "/")
	host = strings.TrimPrefix(host, "api.")
	if host == "" {
		return "OpenAI 兼容接口"
	}
	return host
}

// fix makes a list usable: the local llama is always there and the active id exists.
func (l *LLM) fix() {
	hasLocal := false
	for _, p := range l.Profiles {
		if p.Provider == "local_llama" {
			hasLocal = true
		}
	}
	if !hasLocal {
		l.Profiles = append([]Profile{localProfile()}, l.Profiles...)
	}
	for _, p := range l.Profiles {
		if p.ID == l.Active {
			return
		}
	}
	l.Active = l.Profiles[0].ID
}

// LLMFromLegacy reads var/settings.json of the old workbench: the profile list, or the still older flat keys.
func LLMFromLegacy(raw map[string]any) LLM {
	var l LLM
	str := func(k string) string { s, _ := raw[k].(string); return s }
	num := func(k string, def float64) float64 { return model.ToFloat(raw[k], def) }
	if list, ok := raw["llm_profiles"].([]any); ok {
		for _, x := range list {
			m, ok := x.(map[string]any)
			if !ok || m["id"] == nil || m["id"] == "" {
				continue
			}
			p := defaultProfile()
			s := func(k, def string) string {
				if v, ok := m[k].(string); ok {
					return v
				}
				return def
			}
			p.ID, p.Name, p.Provider = s("id", ""), s("name", ""), s("provider", "custom")
			p.BaseURL, p.APIKey, p.Model = s("base_url", ""), s("api_key", ""), s("model", "")
			p.Temperature = model.ToFloat(m["temperature"], 0.7)
			p.MaxTokens = int(model.ToFloat(m["max_tokens"], 12288))
			l.Profiles = append(l.Profiles, p)
		}
		l.Active = str("llm_active")
	}
	if len(l.Profiles) == 0 { // the flat file
		flatCustom := str("llm_provider") == "custom"
		local := localProfile()
		if !flatCustom {
			local.Model = str("llm_model")
			local.Temperature = num("llm_temperature", 0.7)
			local.MaxTokens = int(num("llm_max_tokens", 12288))
		}
		l.Profiles = []Profile{local}
		l.Active = LocalProfileID
		if base := str("llm_base_url"); base != "" {
			p := defaultProfile()
			p.ID, p.Name, p.BaseURL, p.APIKey = newID(), HostName(base), base, str("llm_api_key")
			if flatCustom {
				p.Model = str("llm_model")
				p.Temperature = num("llm_temperature", 0.7)
				p.MaxTokens = int(num("llm_max_tokens", 12288))
				l.Active = p.ID
			}
			l.Profiles = append(l.Profiles, p)
		}
	}
	l.fix()
	return l
}

// Store reads and writes the settings in the database.
type Store struct{ DB *store.DB }

// LLM reads the provider list (a fresh install has just the local llama).
func (s Store) LLM() (LLM, error) {
	var l LLM
	if _, err := s.DB.GetSetting(keyLLM, &l); err != nil {
		return l, err
	}
	l.fix()
	return l, nil
}

// ActiveProfile is the provider the prompt AI uses.
func (s Store) ActiveProfile() (Profile, error) {
	l, err := s.LLM()
	if err != nil {
		return Profile{}, err
	}
	for _, p := range l.Profiles {
		if p.ID == l.Active {
			return p, nil
		}
	}
	return l.Profiles[0], nil
}

// Profile finds one provider by id.
func (s Store) Profile(id string) (Profile, bool) {
	l, err := s.LLM()
	if err != nil {
		return Profile{}, false
	}
	for _, p := range l.Profiles {
		if p.ID == id {
			return p, true
		}
	}
	return Profile{}, false
}

// ProfileChange is what the settings page sends; nil fields keep the saved value.
type ProfileChange struct {
	ID          string   `json:"id"`
	Provider    string   `json:"provider"`
	Name        *string  `json:"name"`
	BaseURL     *string  `json:"base_url"`
	APIKey      *string  `json:"api_key"` // empty = keep the saved key
	ClearAPIKey bool     `json:"clear_api_key"`
	Model       *string  `json:"model"`
	Temperature *float64 `json:"temperature"`
	MaxTokens   *int     `json:"max_tokens"`
	Activate    *bool    `json:"activate"`
}

// SaveProfile creates (no id) or updates a provider and returns its id.
func (s Store) SaveProfile(ch ProfileChange, activate bool) (string, error) {
	var id string
	var l LLM
	err := s.DB.UpdateSetting(keyLLM, &l, func(bool) error {
		l.fix()
		idx := -1
		for i, p := range l.Profiles {
			if p.ID == ch.ID && ch.ID != "" {
				idx = i
			}
		}
		if idx < 0 {
			if ch.Provider == "local_llama" {
				return apperr.User("本地 llama 只有一个，直接改它就行")
			}
			p := defaultProfile()
			p.ID = newID()
			l.Profiles = append(l.Profiles, p)
			idx = len(l.Profiles) - 1
		}
		cur := &l.Profiles[idx]
		keep := cur.APIKey
		if ch.Name != nil {
			cur.Name = *ch.Name
		}
		if ch.BaseURL != nil {
			cur.BaseURL = *ch.BaseURL
		}
		if ch.Model != nil {
			cur.Model = *ch.Model
		}
		if ch.Temperature != nil {
			cur.Temperature = *ch.Temperature
		}
		if ch.MaxTokens != nil {
			cur.MaxTokens = *ch.MaxTokens
		}
		if cur.Provider == "local_llama" {
			cur.BaseURL, cur.APIKey = "", ""
		} else {
			cur.BaseURL = strings.TrimRight(strings.TrimSpace(cur.BaseURL), "/")
			switch {
			case ch.ClearAPIKey:
				cur.APIKey = ""
			case ch.APIKey != nil && *ch.APIKey != "":
				cur.APIKey = *ch.APIKey
			default:
				cur.APIKey = keep
			}
			cur.Name = strings.TrimSpace(cur.Name)
			if cur.Name == "" {
				cur.Name = HostName(cur.BaseURL)
			}
		}
		id = cur.ID
		if activate {
			l.Active = cur.ID
		}
		return nil
	})
	return id, err
}

// ActivateProfile makes a provider the active one.
func (s Store) ActivateProfile(id string) error {
	var l LLM
	return s.DB.UpdateSetting(keyLLM, &l, func(bool) error {
		l.fix()
		for _, p := range l.Profiles {
			if p.ID == id {
				l.Active = id
				return nil
			}
		}
		return apperr.NotFound("没有这个供应商")
	})
}

// DeleteProfile removes a provider (never the local llama).
func (s Store) DeleteProfile(id string) error {
	var l LLM
	return s.DB.UpdateSetting(keyLLM, &l, func(bool) error {
		l.fix()
		out := l.Profiles[:0]
		for _, p := range l.Profiles {
			if p.ID == id {
				if p.Provider == "local_llama" {
					return apperr.User("本地 llama 不能删除")
				}
				continue
			}
			out = append(out, p)
		}
		l.Profiles = out
		l.fix()
		return nil
	})
}

// PublicProfile is a provider as the browser sees it: never the key, only whether one is saved.
type PublicProfile struct {
	ID          string  `json:"id"`
	Name        string  `json:"name"`
	Provider    string  `json:"provider"`
	BaseURL     string  `json:"base_url"`
	Model       string  `json:"model"`
	Temperature float64 `json:"temperature"`
	MaxTokens   int     `json:"max_tokens"`
	HasAPIKey   bool    `json:"has_api_key"`
}

// Public is the provider list safe to send to the browser.
func (s Store) Public() (map[string]any, error) {
	l, err := s.LLM()
	if err != nil {
		return nil, err
	}
	out := make([]PublicProfile, len(l.Profiles))
	for i, p := range l.Profiles {
		out[i] = PublicProfile{ID: p.ID, Name: p.Name, Provider: p.Provider, BaseURL: p.BaseURL, Model: p.Model,
			Temperature: p.Temperature, MaxTokens: p.MaxTokens, HasAPIKey: p.APIKey != ""}
	}
	return map[string]any{"active": l.Active, "profiles": out}, nil
}

// PutLLM replaces the provider list (the migration).
func (s Store) PutLLM(l LLM) error {
	l.fix()
	return s.DB.PutSetting(keyLLM, l)
}
