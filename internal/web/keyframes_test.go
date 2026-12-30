package web

import (
	"fmt"
	"image"
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/moyuwangzi/tela-workbench/internal/model"
)

// A shot's keyframes decide the recipe and land in the job as tela will need them.
func TestShotKeyframes(t *testing.T) {
	c := newTestServer(t)
	var a, b, m map[string]any
	c.upload(testMedia("pic_916.png"), "a.png", nil, &a)
	c.upload(testMedia("pic_169.jpg"), "b.jpg", nil, &b)
	third := filepath.Join(t.TempDir(), "m.png")
	f, _ := os.Create(third)
	png.Encode(f, image.NewRGBA(image.Rect(0, 0, 64, 36)))
	f.Close()
	c.upload(third, "m.png", nil, &m)
	ra, rb, rm := a["ref"].(string), b["ref"].(string), m["ref"].(string)
	var actor map[string]any
	c.do("POST", "/api/library/actor", map[string]any{"name": "小雨", "items": []map[string]string{{"src": ra}, {"src": rb}, {"src": rm}, {"src": ra, "label": "x"}}}, &actor)
	var items []any
	for _, it := range actor["items"].([]any) {
		items = append(items, it.(map[string]any)["id"])
	}

	var p map[string]any
	c.do("POST", "/api/projects", map[string]string{"title": "Film"}, &p)
	pid := p["id"].(string)
	key := func(src, pos string, at float64) map[string]any {
		return map[string]any{"src": src, "pos": pos, "at": at}
	}
	p["cast"] = map[string]any{"actor": []any{actor["id"]}}
	p["shots"] = []any{
		map[string]any{"id": "s1", "seconds": 4, "keys": []any{key(ra, "first", 0), key(rb, "last", 0), key(rm, "mid", 2), key(ra, "first", 0), key("u:missing.png", "mid", 1)}},
		map[string]any{"id": "s2", "seconds": 4, "keys": []any{key(ra, "first", 0), key(rb, "last", 0)}},
		map[string]any{"id": "s3", "link": "chain", "seconds": 4, "keys": []any{key(ra, "first", 0), key(rb, "last", 0)}},
		map[string]any{"id": "s4", "seconds": 4, "keys": []any{key(rb, "last", 0), key(rm, "mid", 9)}},
		map[string]any{"id": "s5", "seconds": 4, "refs": []any{map[string]any{"id": actor["id"], "items": items}}, "keys": []any{key(rm, "mid", 2)}},
		map[string]any{"id": "s6", "seconds": 4, "refs": []any{map[string]any{"id": actor["id"], "items": items[:2]}}, "keys": []any{key(rm, "mid", 1.5), key(rb, "last", 0)}},
	}
	var saved map[string]any
	if code := c.do("PUT", "/api/projects/"+pid, p, &saved); code != 200 {
		t.Fatalf("save %d %v", code, saved)
	}
	keys := func(i int) []any { return saved["shots"].([]any)[i].(map[string]any)["keys"].([]any) }
	if k := keys(0); len(k) != 3 { // a second first frame and a missing picture drop out
		t.Errorf("s1 keys %v", k)
	}
	if k := keys(3)[1].(map[string]any); k["at"] != 3.7 { // kept inside the shot
		t.Errorf("s4 mid %v", k)
	}

	render := func(sid string) (map[string]any, map[string]any) {
		t.Helper()
		var out []map[string]any
		var e map[string]any
		if code := c.do("POST", "/api/projects/"+pid+"/render", map[string]any{"shots": []string{sid}}, &out); code != 200 {
			c.do("POST", "/api/projects/"+pid+"/render", map[string]any{"shots": []string{sid}}, &e)
			return nil, e
		}
		return out[0], nil
	}
	j, _ := render("s1")
	ps := j["params"].(map[string]any)
	if j["recipe"] != "ref" || ps["first_frame_ref"] != ra || ps["last_frame_ref"] != rb ||
		len(ps["inputs"].(map[string]any)["refs"].([]any)) != 1 || ps["pin_at"].([]any)[0] != 2.0 {
		t.Errorf("s1 %v %v", j["recipe"], ps)
	}
	j, _ = render("s2")
	in := j["params"].(map[string]any)["inputs"].(map[string]any)
	if j["recipe"] != "fl2v" || in["first"].([]any)[0] != ra || in["last"].([]any)[0] != rb {
		t.Errorf("s2 %v %v", j["recipe"], in)
	}
	j, _ = render("s3") // 接上一镜: the opening comes from the shot before
	in = j["params"].(map[string]any)["inputs"].(map[string]any)
	if j["recipe"] != "fl2v" || in["first"] != nil || in["last"].([]any)[0] != rb {
		t.Errorf("s3 %v %v", j["recipe"], in)
	}
	j, _ = render("s4")
	if j["recipe"] != "ref" || j["params"].(map[string]any)["last_frame_ref"] != rb {
		t.Errorf("s4 %v %v", j["recipe"], j["params"])
	}
	if _, e := render("s5"); e == nil || !strings.Contains(e["detail"].(string), "最多 4 张") {
		t.Errorf("s5 %v", e)
	}
	j, _ = render("s6")
	ps = j["params"].(map[string]any)
	if pins := ps["pin_at"].([]any); j["recipe"] != "ref" || len(pins) != 3 || pins[0] != -1.0 || pins[2] != 1.5 || ps["last_frame_ref"] != rb {
		t.Errorf("s6 %v %v", j["recipe"], ps)
	}

	// pictures drawn for a keyframe: image jobs of the film, not takes of the shot
	var drawn []map[string]any
	if code := c.do("POST", "/api/projects/"+pid+"/shots/s6/keyframe", map[string]any{"idea": "她回头", "cast": true, "count": 2}, &drawn); code != 200 || len(drawn) != 2 {
		t.Fatalf("keyframe %d %v", code, drawn)
	}
	d := drawn[0]
	dp := d["params"].(map[string]any)
	if d["kind"] != "image" || d["project"] != pid || d["shot"] != nil || dp["keyframe_for"] != "s6" || len(dp["inputs"].(map[string]any)["refs"].([]any)) != 2 {
		t.Errorf("drawn %v", d)
	}
	var e map[string]any
	if code := c.do("POST", "/api/projects/"+pid+"/shots/s6/keyframe", map[string]any{"idea": " ", "count": 1}, &e); code != 422 && code != 400 {
		t.Errorf("empty idea %d %v", code, e)
	}

	// 重新配音 of a take: another take of the same shot, under the one it came from
	take := &model.Job{ID: "261230-100000-aaaa", Recipe: "ref", Kind: "video", Status: model.Done, Output: "261230-100000-aaaa.mp4",
		Project: model.OptStr(pid), Shot: "s6", Created: 1, Params: model.Params{}}
	if err := c.db.InsertJob(take); err != nil {
		t.Fatal(err)
	}
	var dubbed []map[string]any
	if code := c.do("POST", "/api/projects/"+pid+"/shots/s6/dub", map[string]any{"take": take.ID, "idea": "她轻声说：走吧", "count": 2}, &dubbed); code != 200 || len(dubbed) != 2 {
		t.Fatalf("dub %d %v", code, dubbed)
	}
	dp = dubbed[0]["params"].(map[string]any)
	if dubbed[0]["recipe"] != "dub" || dubbed[0]["parent"] != take.ID || dubbed[0]["shot"] != "s6" || dp["inputs"].(map[string]any)["video"].([]any)[0] != "o:"+take.Output {
		t.Errorf("dubbed %v", dubbed[0])
	}
	if code := c.do("POST", "/api/projects/"+pid+"/shots/s5/dub", map[string]any{"take": take.ID, "idea": "x", "count": 1}, &e); code == 200 {
		t.Errorf("dub of another shot's take: %d %v", code, e)
	}

	// the pictures count as used
	var rmv map[string]any
	c.do("POST", "/api/uploads/delete", map[string]any{"names": []string{strings.TrimPrefix(rm, "u:")}, "only_unused": true}, &rmv)
	if len(rmv["kept"].([]any)) != 1 {
		t.Errorf("delete unused %v", rmv)
	}
}

// A reference voice needs a picture: ticked under 出场, or a keyframe of the shot, which then goes as a reference too.
func TestVoiceWithKeyframe(t *testing.T) {
	c := newTestServer(t)
	var pic, last, voice, actor, p map[string]any
	c.upload(testMedia("pic_916.png"), "a.png", nil, &pic)
	c.upload(testMedia("pic_169.jpg"), "b.jpg", nil, &last)
	c.upload(testMedia("voice.wav"), "v.wav", nil, &voice)
	c.do("POST", "/api/library/actor", map[string]any{"name": "小雨", "items": []map[string]any{{"src": voice["ref"]}}}, &actor)
	c.do("POST", "/api/projects", map[string]string{"title": "Film"}, &p)
	shot := func(id, link string, keys ...any) map[string]any {
		return map[string]any{"id": id, "link": link, "seconds": 4, "keys": keys,
			"refs": []any{map[string]any{"id": actor["id"], "items": []any{actor["items"].([]any)[0].(map[string]any)["id"]}}}}
	}
	first := map[string]any{"src": pic["ref"], "pos": "first"}
	end := map[string]any{"src": last["ref"], "pos": "last"}
	p["cast"] = map[string]any{"actor": []any{actor["id"]}}
	p["shots"] = []any{shot("s1", "cut", first, end), shot("s2", "cut"), shot("s3", "chain", first), shot("s4", "chain", first, end), shot("s5", "extend", first)}
	pid := p["id"].(string)
	if code := c.do("PUT", "/api/projects/"+pid, p, nil); code != 200 {
		t.Fatal(code)
	}
	for _, w := range []struct{ sid, ref, first, err string }{
		{"s1", pic["ref"].(string), pic["ref"].(string), ""},
		{"s2", "", "", "或者加一张关键帧"},
		{"s3", "", "", ""}, // its opening comes from the shot before: the runner adds it as the reference
		{"s4", last["ref"].(string), "", ""},
		{"s5", "", "", ""},
	} {
		body := map[string]any{"shots": []string{w.sid}}
		if w.err != "" {
			var e map[string]any
			if code := c.do("POST", "/api/projects/"+pid+"/render", body, &e); code != 400 || !strings.Contains(e["detail"].(string), w.err) {
				t.Errorf("%s: %d %v", w.sid, code, e)
			}
			continue
		}
		var out []map[string]any
		if code := c.do("POST", "/api/projects/"+pid+"/render", body, &out); code != 200 || out[0]["recipe"] != "ref" {
			t.Fatalf("%s: %d %v", w.sid, code, out)
		}
		params := out[0]["params"].(map[string]any)
		in := params["inputs"].(map[string]any)
		refs, end := []any{}, any(nil)
		if w.ref != "" {
			refs, end = []any{w.ref}, last["ref"]
		}
		if fmt.Sprint(in["refs"]) != fmt.Sprint(refs) || len(in["audios"].([]any)) != 1 {
			t.Errorf("%s inputs %v", w.sid, in)
		}
		if f, _ := params["first_frame_ref"].(string); f != w.first || params["last_frame_ref"] != end {
			t.Errorf("%s keyframes %v", w.sid, params)
		}
	}
}
