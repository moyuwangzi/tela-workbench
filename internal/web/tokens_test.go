package web

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestDownloadTokens(t *testing.T) {
	c := newTestServer(t)
	var got map[string]any
	if code := c.do("POST", "/api/downloads/tokens", map[string]any{"hf": " hf_page_secret ", "civitai": "civ_page_secret"}, &got); code != 200 {
		t.Fatalf("save: %d %v", code, got)
	}
	if got["hf_token"] != "page" || got["civitai_token"] != "page" {
		t.Errorf("after saving: %v %v", got["hf_token"], got["civitai_token"])
	}
	if b, _ := json.Marshal(got); strings.Contains(string(b), "page_secret") {
		t.Errorf("the answer carries a token: %s", b)
	}
	c.do("GET", "/api/downloads", nil, &got)
	if b, _ := json.Marshal(got); strings.Contains(string(b), "page_secret") || got["hf_token"] != "page" {
		t.Errorf("listing: %s", b)
	}
	// leaving one out keeps it; "" removes it
	c.do("POST", "/api/downloads/tokens", map[string]any{"civitai": ""}, &got)
	if got["hf_token"] != "page" || got["civitai_token"] != "" {
		t.Errorf("after removing Civitai's: %v %v", got["hf_token"], got["civitai_token"])
	}
	if code := c.do("POST", "/api/downloads/tokens", map[string]any{"hf": "two words"}, nil); code != 422 {
		t.Errorf("a token with a space: %d, want 422", code)
	}
}
