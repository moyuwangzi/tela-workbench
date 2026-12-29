package web

import (
	"archive/zip"
	"bytes"
	"encoding/json"
	"io"
	"mime/multipart"
	"net/http"
	"os"
	"strings"
	"testing"
)

// importZip posts a zip to the library's import, as the page does.
func (c client) importZip(data []byte, out any) int {
	c.t.Helper()
	var buf bytes.Buffer
	mw := multipart.NewWriter(&buf)
	w, _ := mw.CreateFormFile("file", "cards.zip")
	w.Write(data)
	mw.Close()
	resp, err := http.Post(c.srv.URL+"/api/library/import", mw.FormDataContentType(), &buf)
	if err != nil {
		c.t.Fatal(err)
	}
	defer resp.Body.Close()
	json.NewDecoder(resp.Body).Decode(out)
	return resp.StatusCode
}

func (c client) get(path string) (int, http.Header, []byte) {
	c.t.Helper()
	resp, err := http.Get(c.srv.URL + path)
	if err != nil {
		c.t.Fatal(err)
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(resp.Body)
	return resp.StatusCode, resp.Header, b
}

// 演员 / 场景 cards go out as a zip (library.json + files) and come back in, on this workbench or another;
// a card that is already here is not added twice.
func TestLibraryExportImport(t *testing.T) {
	c := newTestServer(t)
	var pic, voice, wide map[string]any
	c.upload(testMedia("pic_916.png"), "a.png", nil, &pic)
	c.upload(testMedia("voice.wav"), "v.wav", nil, &voice)
	c.upload(testMedia("pic_169.jpg"), "s.jpg", nil, &wide)
	var a1, a2, sc map[string]any
	c.do("POST", "/api/library/actor", map[string]any{"name": "小雨", "note": "短发", "items": []map[string]string{
		{"src": pic["ref"].(string), "label": "正面"}, {"src": voice["ref"].(string), "label": "声音"}}}, &a1)
	c.do("POST", "/api/library/actor", map[string]any{"name": "阿杰/A", "items": []map[string]string{{"src": wide["ref"].(string)}}}, &a2)
	c.do("POST", "/api/library/scene", map[string]any{"name": "咖啡馆", "items": []map[string]string{{"src": wide["ref"].(string)}}}, &sc)

	// one card
	code, hdr, one := c.get("/api/library/actor/export?ids=" + a1["id"].(string))
	if code != 200 || !strings.Contains(hdr.Get("Content-Disposition"), "zip") {
		t.Fatalf("export one: %d %s", code, one)
	}
	zr, err := zip.NewReader(bytes.NewReader(one), int64(len(one)))
	if err != nil {
		t.Fatal(err)
	}
	names := []string{}
	for _, f := range zr.File {
		names = append(names, f.Name)
	}
	if strings.Join(names, " ") != "library.json 小雨/01.png 小雨/02.wav" {
		t.Errorf("zip of one card: %v", names)
	}
	// every actor: a name with a slash still gives a safe folder
	code, _, all := c.get("/api/library/actor/export")
	zr, _ = zip.NewReader(bytes.NewReader(all), int64(len(all)))
	if code != 200 || len(zr.File) != 4 || zr.File[3].Name != "阿杰_A/01.jpg" {
		t.Errorf("export all: %d %d files", code, len(zr.File))
	}
	if code, _, _ := c.get("/api/library/prop/export"); code != 400 {
		t.Errorf("no props to export: %d", code)
	}
	if code, _, _ := c.get("/api/library/robot/export"); code != 400 {
		t.Errorf("unknown kind: %d", code)
	}

	// importing what is already here adds nothing
	var got map[string]any
	if code := c.importZip(all, &got); code != 200 || got["skipped"] != 2.0 || len(got["added"].(map[string]any)) != 0 {
		t.Fatalf("import again: %d %v", code, got)
	}
	// after deleting a card, it comes back with its name, note, labels and files
	c.do("DELETE", "/api/library/actor/"+a1["id"].(string), nil, nil)
	if code := c.importZip(one, &got); code != 200 || got["added"].(map[string]any)["actor"] != 1.0 || len(got["problems"].([]any)) != 0 {
		t.Fatalf("import: %d %v", code, got)
	}
	var lib map[string][]map[string]any
	c.do("GET", "/api/library", nil, &lib)
	back := lib["actor"][len(lib["actor"])-1]
	items := back["items"].([]any)
	if back["name"] != "小雨" || back["note"] != "短发" || len(items) != 2 ||
		items[0].(map[string]any)["src"] != pic["ref"] || items[1].(map[string]any)["label"] != "声音" {
		t.Errorf("imported card: %v", back)
	}

	// a zip with cards of several kinds: each goes to its own kind; a missing file is reported, not fatal
	pack := map[string]any{"format": "tela-workbench-library", "version": 1, "entries": []any{
		map[string]any{"kind": "scene", "name": "海边", "items": []any{map[string]any{"type": "image", "file": "x/01.png"}}},
		map[string]any{"kind": "prop", "name": "伞", "items": []any{map[string]any{"type": "image", "file": "gone.png"}}},
		map[string]any{"kind": "robot", "name": "?"},
	}}
	if code := c.importZip(zipOf(t, pack, map[string]string{"x/01.png": testMedia("pic_916.png")}), &got); code != 200 ||
		got["added"].(map[string]any)["scene"] != 1.0 || got["added"].(map[string]any)["prop"] != 1.0 || len(got["problems"].([]any)) != 2 {
		t.Errorf("mixed import: %d %v", code, got)
	}
	// not a card file
	var bad map[string]any
	if code := c.importZip([]byte("not a zip"), &bad); code != 400 {
		t.Errorf("not a zip: %d %v", code, bad)
	}
	if code := c.importZip(zipOf(t, nil, map[string]string{"a.png": testMedia("pic_916.png")}), &bad); code != 400 || !strings.Contains(bad["detail"].(string), "library.json") {
		t.Errorf("zip without library.json: %d %v", code, bad)
	}
	newer := map[string]any{"format": "tela-workbench-library", "version": 99, "entries": []any{}}
	if code := c.importZip(zipOf(t, newer, nil), &bad); code != 400 || !strings.Contains(bad["detail"].(string), "更新") {
		t.Errorf("newer format: %d %v", code, bad)
	}
}

// zipOf builds a zip with library.json (unless pack is nil) and files (name in the zip → file on disk).
func zipOf(t *testing.T, pack any, files map[string]string) []byte {
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	if pack != nil {
		w, _ := zw.Create("library.json")
		json.NewEncoder(w).Encode(pack)
	}
	for name, src := range files {
		w, _ := zw.Create(name)
		b, err := os.ReadFile(src)
		if err != nil {
			t.Fatal(err)
		}
		w.Write(b)
	}
	zw.Close()
	return buf.Bytes()
}
