package web

import (
	"testing"

	"github.com/moyuwangzi/tela-workbench/internal/settings"
)

// 高级设置: a job keeps what was set, a wrong value is refused, a shot carries its own into the render.
func TestAdvancedSettings(t *testing.T) {
	c := newTestServer(t)
	settings.Store{DB: c.db}.PutEngine(settings.Engine{
		"fl2va":  {Checkpoint: "h3_turbo.safetensors", Lora: "none"},
		"ref2va": {Checkpoint: "h3_turbo.safetensors", Lora: "none"}})
	job := map[string]any{"recipe": "t2v", "prompt": "a street", "sampler": "euler", "shift": 6, "spark": "on",
		"spark_keep": 0.3, "ref_cache": "off", "effort": "low"}
	var made []map[string]any
	if code := c.do("POST", "/api/jobs", job, &made); code != 200 {
		t.Fatalf("create: %d", code)
	}
	p := made[0]["params"].(map[string]any)
	for k, want := range map[string]any{"sampler": "euler", "shift": 6.0, "spark": "on", "spark_keep": 0.3, "ref_cache": "off", "effort": "low"} {
		if p[k] != want {
			t.Errorf("%s = %v, want %v", k, p[k], want)
		}
	}
	for k, bad := range map[string]any{"sampler": "x", "shift": 99, "spark": "maybe", "spark_keep": 2, "effort": "ultra"} {
		if code := c.do("POST", "/api/jobs", map[string]any{"recipe": "t2v", "prompt": "a", k: bad}, nil); code != 422 {
			t.Errorf("%s=%v: %d", k, bad, code)
		}
	}
	var tun map[string]any
	if code := c.do("GET", "/api/tuning/t2v", nil, &tun); code != 200 || tun["steps"] != 8.0 || tun["tunable"] != true || tun["ref_cache"] != false {
		t.Errorf("tuning: %d %v", code, tun)
	}
	if code := c.do("GET", "/api/tuning/nope", nil, nil); code != 404 {
		t.Errorf("unknown recipe: %d", code)
	}

	var film map[string]any
	c.do("POST", "/api/projects", map[string]any{"title": "f"}, &film)
	pid := film["id"].(string)
	film["shots"] = []any{map[string]any{"id": "s1", "text": "a street", "seconds": 4, "prompt": "a street",
		"adv": map[string]any{"seed": 40, "steps": 12, "cfg": "", "sampler": "bad", "effort": "high", "spark": "on"}}}
	if code := c.do("PUT", "/api/projects/"+pid, film, nil); code != 200 {
		t.Fatalf("save film: %d", code)
	}
	if code := c.do("POST", "/api/projects/"+pid+"/render", map[string]any{"shots": []string{"s1"}, "count": 2}, &made); code != 200 {
		t.Fatalf("render: %d %v", code, made)
	}
	for i, j := range made {
		p := j["params"].(map[string]any)
		if p["seed"] != 40.0+float64(i) || p["steps"] != 12.0 || p["effort"] != "high" || p["spark"] != "on" || p["sampler"] != nil || p["cfg"] != nil {
			t.Errorf("take %d: %v", i, p)
		}
	}
}
