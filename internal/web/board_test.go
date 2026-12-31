package web

import "testing"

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
