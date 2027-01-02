package web

import (
	"strings"
	"testing"
)

// A film keeps its sketched storyboard; a picture that is gone or not a picture drops out, and 素材 shows its use.
func TestFilmBoard(t *testing.T) {
	c := newTestServer(t)
	var pic, clip, p map[string]any
	c.upload(testMedia("pic_916.png"), "board.png", nil, &pic)
	c.upload(testMedia("clip_5s.mp4"), "clip.mp4", nil, &clip)
	c.do("POST", "/api/projects", map[string]string{"title": "Film"}, &p)
	url := "/api/projects/" + p["id"].(string)
	for _, v := range []struct{ send, want any }{{pic["ref"], pic["ref"]}, {nil, pic["ref"]}, {"u:missing.png", ""}, {clip["ref"], ""}, {pic["ref"], pic["ref"]}, {"", ""}, {pic["ref"], pic["ref"]}} {
		p["board"] = v.send
		if v.send == nil { // a page that does not know the field leaves it alone
			delete(p, "board")
		}
		var saved map[string]any
		if code := c.do("PUT", url, p, &saved); code != 200 {
			t.Fatalf("save %v: %d %v", v.send, code, saved)
		}
		if saved["board"] != v.want {
			t.Errorf("sent %v: kept %v, want %v", v.send, saved["board"], v.want)
		}
	}
	var list map[string]any
	c.do("GET", "/api/uploads", nil, &list)
	for _, it := range list["items"].([]any) {
		m := it.(map[string]any)
		if m["ref"] == pic["ref"] {
			if use, _ := m["projects"].([]any); len(use) != 1 {
				t.Errorf("use %v", m)
			}
		}
	}
}

// A shot's own sketch is a reference picture after the cast and before the keyframes, and counts as one of the four.
func TestShotBoard(t *testing.T) {
	c := newTestServer(t)
	var a, b map[string]any
	c.upload(testMedia("pic_916.png"), "a.png", nil, &a)
	c.upload(testMedia("pic_169.jpg"), "board.jpg", nil, &b)
	ra, rb := a["ref"].(string), b["ref"].(string)
	var actor, p map[string]any
	c.do("POST", "/api/library/actor", map[string]any{"name": "小雨", "items": []map[string]string{{"src": ra}, {"src": ra, "label": "x"}}}, &actor)
	var items []any
	for _, it := range actor["items"].([]any) {
		items = append(items, it.(map[string]any)["id"])
	}
	c.do("POST", "/api/projects", map[string]string{"title": "Film"}, &p)
	pid := p["id"].(string)
	refs := []any{map[string]any{"id": actor["id"], "items": items}}
	mid := func(at float64) map[string]any { return map[string]any{"src": ra, "pos": "mid", "at": at} }
	p["cast"] = map[string]any{"actor": []any{actor["id"]}}
	p["shots"] = []any{
		map[string]any{"id": "s1", "seconds": 4, "board": rb},
		map[string]any{"id": "s2", "seconds": 4, "board": rb, "refs": refs, "keys": []any{mid(2), map[string]any{"src": ra, "pos": "first"}}},
		map[string]any{"id": "s3", "seconds": 4, "board": rb, "refs": refs, "keys": []any{mid(1), mid(2)}},
		map[string]any{"id": "s4", "seconds": 4, "board": "u:missing.png"},
	}
	var saved map[string]any
	if code := c.do("PUT", "/api/projects/"+pid, p, &saved); code != 200 {
		t.Fatalf("save %d %v", code, saved)
	}
	if got := saved["shots"].([]any)[3].(map[string]any)["board"]; got != nil {
		t.Errorf("a missing sketch was kept: %v", got)
	}
	render := func(sid string) (string, map[string]any) {
		t.Helper()
		var out []map[string]any
		if code := c.do("POST", "/api/projects/"+pid+"/render", map[string]any{"shots": []string{sid}}, &out); code != 200 || len(out) != 1 {
			t.Fatalf("%s: %d", sid, code)
		}
		return out[0]["recipe"].(string), out[0]["params"].(map[string]any)
	}
	recipe, ps := render("s1")
	if r := ps["inputs"].(map[string]any)["refs"].([]any); recipe != "ref" || len(r) != 1 || r[0] != rb {
		t.Errorf("s1 %s %v", recipe, ps)
	}
	recipe, ps = render("s2")
	r, pins := ps["inputs"].(map[string]any)["refs"].([]any), ps["pin_at"].([]any)
	if recipe != "ref" || len(r) != 4 || r[2] != rb || pins[2] != -1.0 || pins[3] != 2.0 || ps["first_frame_ref"] != ra {
		t.Errorf("s2 %s %v", recipe, ps)
	}
	if recipe, _ = render("s4"); recipe != "t2v" {
		t.Errorf("s4 %s", recipe)
	}
	var e map[string]any
	if code := c.do("POST", "/api/projects/"+pid+"/render", map[string]any{"shots": []string{"s3"}}, &e); code != 400 || !strings.Contains(e["detail"].(string), "最多 4 张") {
		t.Errorf("s3: two cast pictures, a sketch and two frames passed: %d %v", code, e)
	}
}
