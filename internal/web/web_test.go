package web

import (
	"bytes"
	"encoding/json"
	"image"
	"image/png"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/moyuwangzi/tela-workbench/internal/config"
	"github.com/moyuwangzi/tela-workbench/internal/runner"
	"github.com/moyuwangzi/tela-workbench/internal/settings"
	"github.com/moyuwangzi/tela-workbench/internal/store"
	"github.com/moyuwangzi/tela-workbench/internal/testutil"
)

type client struct {
	t   *testing.T
	srv *httptest.Server
	db  *store.DB
}

func newTestServer(t *testing.T) client {
	ffmpeg, err := exec.LookPath("ffprobe")
	if dir := os.Getenv("TEST_FFMPEG_DIR"); dir != "" {
		ffmpeg, err = filepath.Join(dir, "ffprobe"), nil
	}
	if err != nil {
		t.Skip("no ffprobe")
	}
	root := t.TempDir()
	t.Setenv("TELA_MODELS", testutil.Models(t))
	t.Setenv("COMFYUI_MODELS", "off")          // never this machine's ~/ComfyUI
	t.Setenv("TELA_URL", "http://127.0.0.1:9") // nothing listens: the engine is "stopped"
	t.Setenv("TELA_FFMPEG_DIR", filepath.Dir(ffmpeg))
	cfg, err := config.Load(root)
	if err != nil {
		t.Fatal(err)
	}
	cfg.FFmpegDir = filepath.Dir(ffmpeg)
	cfg.Frontend = filepath.Join(root, "page")
	os.MkdirAll(cfg.Frontend, 0o755)
	os.WriteFile(filepath.Join(cfg.Frontend, "index.html"), []byte("<html>page</html>"), 0o644)
	db, err := store.Open(cfg.DBPath)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	srv := httptest.NewServer(New(cfg, db, NoRunner{}).Handler())
	t.Cleanup(srv.Close)
	return client{t, srv, db}
}

// do sends a request (body: nil, []byte, or anything JSON) and decodes a JSON answer into out.
func (c client) do(method, path string, body any, out any) int {
	c.t.Helper()
	var rd io.Reader
	ct := ""
	switch b := body.(type) {
	case nil:
	case []byte:
		rd = bytes.NewReader(b)
	default:
		j, _ := json.Marshal(b)
		rd, ct = bytes.NewReader(j), "application/json"
	}
	req, _ := http.NewRequest(method, c.srv.URL+path, rd)
	if ct != "" {
		req.Header.Set("Content-Type", ct)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		c.t.Fatal(err)
	}
	defer resp.Body.Close()
	if out != nil {
		json.NewDecoder(resp.Body).Decode(out)
	}
	return resp.StatusCode
}

func (c client) upload(file, name string, fields map[string]string, out any) int {
	c.t.Helper()
	var buf bytes.Buffer
	mw := multipart.NewWriter(&buf)
	for k, v := range fields {
		mw.WriteField(k, v)
	}
	if file != "" {
		w, _ := mw.CreateFormFile("file", name)
		b, err := os.ReadFile(file)
		if err != nil {
			c.t.Fatal(err)
		}
		w.Write(b)
	}
	mw.Close()
	resp, err := http.Post(c.srv.URL+"/api/upload", mw.FormDataContentType(), &buf)
	if err != nil {
		c.t.Fatal(err)
	}
	defer resp.Body.Close()
	json.NewDecoder(resp.Body).Decode(out)
	return resp.StatusCode
}

func testMedia(name string) string {
	return filepath.Join(testutil.Testdata(), "parity", "media", name)
}

func TestHostCheckAndPage(t *testing.T) {
	c := newTestServer(t)
	req, _ := http.NewRequest("GET", c.srv.URL+"/api/status", nil)
	req.Host = "evil.example.com:7860"
	resp, _ := http.DefaultClient.Do(req)
	var e map[string]string
	json.NewDecoder(resp.Body).Decode(&e)
	if resp.StatusCode != 403 || !strings.Contains(e["detail"], "WORKBENCH_PUBLIC_URL") {
		t.Errorf("foreign host: %d %v", resp.StatusCode, e)
	}
	// a browser gets a page saying what to write in local.env
	req, _ = http.NewRequest("GET", c.srv.URL+"/", nil)
	req.Host = "jupyter.example.org"
	req.Header.Set("Accept", "text/html,application/xhtml+xml")
	resp, _ = http.DefaultClient.Do(req)
	b, _ := io.ReadAll(resp.Body)
	if resp.StatusCode != 403 || !strings.Contains(string(b), "WORKBENCH_PUBLIC_URL") || !strings.Contains(string(b), "<code>jupyter.example.org</code>") {
		t.Errorf("refused page: %d %s", resp.StatusCode, b)
	}
	// the host shown is escaped (Go's server already refuses such a Host header; this is the second guard)
	rec := httptest.NewRecorder()
	r := httptest.NewRequest("GET", "/", nil)
	r.Header.Set("Accept", "text/html")
	hostRefused(rec, r, `x"><script>evil()</script>`)
	if body := rec.Body.String(); strings.Contains(body, "<script>evil()") || !strings.Contains(body, "x&#34;&gt;&lt;script&gt;") {
		t.Errorf("host not escaped: %s", body)
	}
	resp, _ = http.Get(c.srv.URL + "/")
	b, _ = io.ReadAll(resp.Body)
	if string(b) != "<html>page</html>" || resp.Header.Get("Cache-Control") != "no-cache" {
		t.Errorf("page %q %v", b, resp.Header)
	}
	for _, p := range []string{"/files/uploads/", "/files/uploads/../../etc/passwd", "/static/x.js"} {
		var e map[string]string
		if code := c.do("GET", p, nil, &e); code != 404 {
			t.Errorf("%s: %d", p, code)
		}
	}
	var st map[string]any
	c.do("GET", "/api/status", nil, &st)
	if st["queue"] != 0.0 || st["engine"].(map[string]any)["state"] != "stopped" {
		t.Errorf("status %v", st)
	}
}

func TestUploadsLibraryProjects(t *testing.T) {
	c := newTestServer(t)
	var pic, clip, bad map[string]any
	if code := c.upload(testMedia("pic_916.png"), "a.png", nil, &pic); code != 200 || pic["width"] != 360.0 {
		t.Fatalf("upload: %d %v", code, pic)
	}
	if code := c.upload("", "", map[string]string{"filename": "x.png"}, &bad); code != 400 || bad["detail"] != "没有收到文件" {
		t.Errorf("no file: %d %v", code, bad)
	}
	// in pieces
	data, _ := os.ReadFile(testMedia("clip_5s.mp4"))
	cid := "00112233445566778899"
	var size map[string]int
	c.do("PUT", "/api/chunks/"+cid+"?offset=0", data[:100000], &size)
	if code := c.do("PUT", "/api/chunks/"+cid+"?offset=200000", data[100000:], nil); code != 409 {
		t.Errorf("gap: %d", code)
	}
	c.do("PUT", "/api/chunks/"+cid+"?offset=100000", data[100000:], &size)
	if size["size"] != len(data) {
		t.Errorf("size %v", size)
	}
	if code := c.upload("", "", map[string]string{"chunks": cid, "filename": "clip.mp4"}, &clip); code != 200 || clip["kind"] != "video" || clip["has_audio"] != true {
		t.Fatalf("chunked upload: %d %v", code, clip)
	}

	var actor map[string]any
	c.do("POST", "/api/library/actor", map[string]any{"name": "小雨", "items": []map[string]string{{"src": pic["ref"].(string)}}}, &actor)
	if actor["name"] != "小雨" || len(actor["items"].([]any)) != 1 {
		t.Fatalf("actor %v", actor)
	}
	var e map[string]string
	if code := c.do("POST", "/api/library/prop", map[string]any{"items": []map[string]string{{"src": clip["ref"].(string)}}}, &e); code != 400 || e["detail"] != "道具只能放图片" {
		t.Errorf("prop with video: %d %v", code, e)
	}

	var p map[string]any
	c.do("POST", "/api/projects", map[string]string{"title": "Film"}, &p)
	pid := p["id"].(string)
	item := actor["items"].([]any)[0].(map[string]any)["id"]
	p["cast"] = map[string]any{"actor": []any{actor["id"]}}
	p["shots"] = []any{map[string]any{"id": "s1", "link": "chain", "refs": []any{map[string]any{"id": actor["id"], "items": []any{item}}}}}
	var saved map[string]any
	if code := c.do("PUT", "/api/projects/"+pid, p, &saved); code != 200 || saved["rev"] != 2.0 {
		t.Fatalf("save %d %v", code, saved)
	}
	shot := saved["shots"].([]any)[0].(map[string]any)
	if shot["link"] != "cut" || len(shot["refs"].([]any)) != 1 {
		t.Errorf("shot %v", shot)
	}
	var lib map[string][]map[string]any
	c.do("GET", "/api/library", nil, &lib)
	if lib["actor"][0]["used"] != 1.0 {
		t.Errorf("used %v", lib["actor"][0])
	}

	var ups map[string]any
	c.do("GET", "/api/uploads", nil, &ups)
	items := ups["items"].([]any)
	if len(items) != 2 {
		t.Fatalf("uploads %v", ups)
	}
	var rm map[string]any
	c.do("POST", "/api/uploads/delete", map[string]any{"names": []string{strings.TrimPrefix(pic["ref"].(string), "u:"), strings.TrimPrefix(clip["ref"].(string), "u:")}, "only_unused": true}, &rm)
	if len(rm["deleted"].([]any)) != 1 || len(rm["kept"].([]any)) != 1 { // the picture is in the actor
		t.Errorf("delete unused %v", rm)
	}
}

func TestSettings(t *testing.T) {
	c := newTestServer(t)
	var out map[string]any
	if code := c.do("POST", "/api/settings/llm", map[string]any{"base_url": "https://api.example.com/v1/", "api_key": "secret"}, &out); code != 200 {
		t.Fatalf("%d %v", code, out)
	}
	b, _ := json.Marshal(out)
	if strings.Contains(string(b), "secret") || !strings.Contains(string(b), `"has_api_key":true`) {
		t.Errorf("key leaked or missing: %s", b)
	}
	if code := c.do("DELETE", "/api/settings/llm/local", nil, &out); code != 400 {
		t.Errorf("delete local: %d", code)
	}
	if code := c.do("POST", "/api/engine", map[string]any{"action": "start"}, &out); code != 409 {
		t.Errorf("engine without runner: %d %v", code, out)
	}
	// 空闲后释放显存: 30 minutes unless changed, one of the offered choices, shown on the 设置 page
	var eng map[string]any
	if code := c.do("GET", "/api/engine", nil, &eng); code != 200 || eng["idle_free"].(map[string]any)["minutes"] != 30.0 {
		t.Errorf("idle default: %d %v", code, eng["idle_free"])
	}
	if code := c.do("POST", "/api/engine", map[string]any{"action": "idle", "minutes": 10}, &eng); code != 200 || eng["idle_free"].(map[string]any)["minutes"] != 10.0 {
		t.Errorf("idle 10: %d %v", code, eng)
	}
	if code := c.do("POST", "/api/engine", map[string]any{"action": "idle", "minutes": 7}, nil); code != 422 {
		t.Errorf("idle 7: %d", code)
	}
	if m := (settings.Store{DB: c.db}).IdleFree(); m != 10 {
		t.Errorf("idle saved: %d", m)
	}
	// a live preview only while a render has one
	if code := c.do("GET", "/api/jobs/nope/preview", nil, nil); code != 404 {
		t.Errorf("preview of no job: %d", code)
	}
}

// The built app keeps its files under static/: hashed assets are cached for good, the rest revalidated.
func TestStaticLayout(t *testing.T) {
	root := t.TempDir()
	t.Setenv("TELA_MODELS", testutil.Models(t))
	t.Setenv("TELA_URL", "http://127.0.0.1:9")
	page := filepath.Join(root, "page")
	t.Setenv("WORKBENCH_FRONTEND", page)
	cfg, err := config.Load(root)
	if err != nil {
		t.Fatal(err)
	}
	os.MkdirAll(filepath.Join(page, "static", "assets"), 0o755)
	os.WriteFile(filepath.Join(page, "index.html"), []byte("<html>vue</html>"), 0o644)
	os.WriteFile(filepath.Join(page, "static", "assets", "app-1a2b.js"), []byte("js"), 0o644)
	os.WriteFile(filepath.Join(page, "static", "icon.svg"), []byte("<svg/>"), 0o644)
	os.WriteFile(filepath.Join(page, "old.css"), []byte("css"), 0o644)
	db, err := store.Open(cfg.DBPath)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	srv := httptest.NewServer(New(cfg, db, NoRunner{}).Handler())
	defer srv.Close()
	for _, tc := range []struct{ path, body, cache string }{
		{"/", "<html>vue</html>", "no-cache"},
		{"/static/assets/app-1a2b.js", "js", "public, max-age=31536000, immutable"},
		{"/static/icon.svg", "<svg/>", "no-cache"},
		{"/static/old.css", "css", "no-cache"}, // a page folder without static/ (the old frontend)
	} {
		resp, err := http.Get(srv.URL + tc.path)
		if err != nil {
			t.Fatal(err)
		}
		b, _ := io.ReadAll(resp.Body)
		resp.Body.Close()
		if resp.StatusCode != 200 || string(b) != tc.body || resp.Header.Get("Cache-Control") != tc.cache {
			t.Errorf("%s: %d %q %q", tc.path, resp.StatusCode, b, resp.Header.Get("Cache-Control"))
		}
	}
	for _, p := range []string{"/static/", "/static/assets", "/static/../index.html", "/static/nope.js"} {
		resp, _ := http.Get(srv.URL + p)
		resp.Body.Close()
		if resp.StatusCode != 404 {
			t.Errorf("%s: %d", p, resp.StatusCode)
		}
	}
}

// a page on another site cannot make the browser post to the workbench (the body is read as JSON whatever its type)
func TestCrossSitePostRefused(t *testing.T) {
	root := t.TempDir()
	t.Setenv("WORKBENCH_PUBLIC_URL", "https://hub.example.org/user/x/proxy/7860/")
	cfg, err := config.Load(root)
	if err != nil {
		t.Fatal(err)
	}
	db, err := store.Open(cfg.DBPath)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	h := New(cfg, db, runner.NewClient(cfg.Socket)).Handler()
	post := func(headers map[string]string) int {
		r := httptest.NewRequest("POST", "http://127.0.0.1:7860/api/projects", strings.NewReader(`{"title":"x"}`))
		r.Header.Set("Content-Type", "text/plain")
		for k, v := range headers {
			r.Header.Set(k, v)
		}
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		return w.Code
	}
	if c := post(map[string]string{"Sec-Fetch-Site": "cross-site", "Origin": "https://evil.example"}); c != 403 {
		t.Errorf("cross-site: %d", c)
	}
	if c := post(map[string]string{"Origin": "https://evil.example"}); c != 403 {
		t.Errorf("old browser, other origin: %d", c)
	}
	if c := post(map[string]string{"Sec-Fetch-Site": "same-origin", "Origin": "http://127.0.0.1:7860"}); c != 200 {
		t.Errorf("same origin: %d", c)
	}
	if c := post(map[string]string{"Origin": "https://hub.example.org"}); c != 200 {
		t.Errorf("through the proxy (old browser): %d", c)
	}
	if c := post(nil); c != 200 {
		t.Errorf("curl / scripts: %d", c)
	}
}

func TestCheckupEndpoints(t *testing.T) {
	c := newTestServer(t)
	var rep struct {
		Checks []struct{ ID, Status string }
		Groups []struct {
			ID       string
			Complete bool
		}
		Counts map[string]int
	}
	if code := c.do("GET", "/api/checkup?fresh=1", nil, &rep); code != 200 || len(rep.Checks) != 9 || len(rep.Groups) != 12 {
		t.Fatalf("report: %d %+v", code, rep)
	}
	var out map[string]any
	if code := c.do("POST", "/api/checkup/fix", map[string]string{"action": "bogus"}, &out); code != 422 {
		t.Errorf("bogus action: %d %v", code, out)
	}
	if code := c.do("POST", "/api/checkup/fix", map[string]string{"action": "models", "group": "nope"}, &out); code != 422 {
		t.Errorf("bogus group: %d %v", code, out)
	}
	if code := c.do("POST", "/api/checkup/fix", map[string]string{"action": "engine"}, &out); code != 200 {
		t.Errorf("engine: %d %v", code, out)
	}
	res, err := http.Get(c.srv.URL + "/api/checkup/diagnostics")
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	b, _ := io.ReadAll(res.Body)
	if res.StatusCode != 200 || res.Header.Get("Content-Type") != "application/zip" || !bytes.HasPrefix(b, []byte("PK")) ||
		!strings.Contains(res.Header.Get("Content-Disposition"), "tela-workbench-diagnostics-") {
		t.Errorf("diagnostics: %d %s %q", res.StatusCode, res.Header.Get("Content-Type"), b[:min(len(b), 20)])
	}
}

func TestUpdateEndpoints(t *testing.T) {
	gh := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !strings.HasPrefix(r.Header.Get("User-Agent"), "tela-workbench/") {
			t.Errorf("user agent %q", r.Header.Get("User-Agent"))
		}
		if strings.Contains(r.URL.Path, "/repos/sfumato-ai/tela/") {
			w.Write([]byte(`{"tag_name":"v0.5.22","html_url":"https://example.org/tela","assets":[]}`))
			return
		}
		w.Write([]byte(`{"tag_name":"v0.2.0","name":"v0.2.0","body":"- new things","html_url":"https://example.org/r","assets":[]}`))
	}))
	defer gh.Close()
	t.Setenv("WORKBENCH_UPDATE_API", gh.URL)
	fake := filepath.Join(t.TempDir(), "tela.sh") // stands in for tela: only --version is asked
	os.WriteFile(fake, []byte("#!/bin/sh\necho 'tela 0.5.20 (cu134)'\n"), 0o755)
	t.Setenv("TELA_WRAPPER", fake)
	c := newTestServer(t)
	var u struct {
		Current string
		Release *struct{ Tag, Notes string }
		Newer   bool
		Problem string
		Auto    bool
		Checked float64
		Tela    struct {
			Current, Latest, Command string
			Newer                    bool
		}
	}
	// a source build: told so, never offered the install
	if code := c.do("GET", "/api/update?check=1", nil, &u); code != 200 || u.Release == nil || u.Release.Tag != "v0.2.0" || u.Newer {
		t.Fatalf("check: %d %+v", code, u)
	}
	if u.Tela.Current != "v0.5.20" || u.Tela.Latest != "v0.5.22" || !u.Tela.Newer {
		t.Errorf("tela: %+v", u.Tela)
	}
	// 「设置 › 加速」: the defaults, and what this tela (0.5.20) does not have yet
	var sp struct {
		Settings struct {
			Liteca   bool
			Spectral string
		}
		Tela string
		Has  map[string]bool
	}
	if code := c.do("GET", "/api/settings/speed", nil, &sp); code != 200 || !sp.Settings.Liteca || sp.Settings.Spectral != "off" || sp.Tela != "0.5.20" || sp.Has["liteca"] || sp.Has["loras"] {
		t.Errorf("speed: %d %+v", code, sp)
	}
	if code := c.do("POST", "/api/settings/speed", map[string]any{"liteca": false, "spectral": "fast"}, nil); code != 422 {
		t.Errorf("bad spectral: %d", code)
	}
	if code := c.do("POST", "/api/settings/speed", map[string]any{"liteca": false, "spectral": "speed"}, &sp); code != 200 || sp.Settings.Liteca || sp.Settings.Spectral != "speed" {
		t.Errorf("save speed: %d %+v", code, sp)
	}
	var out map[string]any
	if code := c.do("POST", "/api/update", map[string]any{"action": "install"}, &out); code != 422 {
		t.Errorf("install on a source build: %d %v", code, out)
	}
	if code := c.do("POST", "/api/update", map[string]any{"action": "auto", "on": false}, &u); code != 200 || u.Auto {
		t.Errorf("auto off: %d %+v", code, u)
	}
	var st map[string]any
	if c.do("GET", "/api/status", nil, &st); st["version"] == nil {
		t.Errorf("status without version: %v", st)
	}
}

// 局部重绘: the painted mask is kept in derived/ and the job needs it; 改动幅度 is checked.
func TestMaskAndInpaint(t *testing.T) {
	c := newTestServer(t)
	settings.Store{DB: c.db}.PutEngine(settings.Engine{"image": {Checkpoint: "minimax_h3_image_int8.safetensors", Lora: "none"}})
	var buf bytes.Buffer
	img := image.NewGray(image.Rect(0, 0, 360, 640))
	img.Pix[0] = 255
	png.Encode(&buf, img)
	var m map[string]any
	if code := c.do("POST", "/api/masks", buf.Bytes(), &m); code != 200 || !strings.HasPrefix(m["ref"].(string), "d:mask_") || m["width"] != 360.0 {
		t.Fatalf("mask: %d %v", code, m)
	}
	if code := c.do("POST", "/api/masks", []byte("not a png"), nil); code != 422 {
		t.Errorf("not a png: %d", code)
	}
	var pic map[string]any
	c.upload(testMedia("pic_916.png"), "a.png", nil, &pic)
	job := map[string]any{"recipe": "inpaint", "prompt": "a cup of tea", "inputs": map[string]any{"source": []string{pic["ref"].(string)}}}
	var out map[string]any
	if code := c.do("POST", "/api/jobs", job, &out); code != 400 || out["detail"] != "先在原图上涂出要重画的地方" {
		t.Errorf("no mask: %d %v", code, out)
	}
	job["mask_ref"], job["edit_strength"] = m["ref"], 0.1
	if code := c.do("POST", "/api/jobs", job, &out); code != 422 {
		t.Errorf("edit_strength 0.1: %d %v", code, out)
	}
	job["edit_strength"] = 0.75
	var made []map[string]any
	if code := c.do("POST", "/api/jobs", job, &made); code != 200 || len(made) != 1 {
		t.Fatalf("inpaint: %d %v", code, made)
	}
	if p := made[0]["params"].(map[string]any); p["mask_ref"] != m["ref"] || p["edit_strength"] != 0.75 {
		t.Errorf("params %v", p)
	}
}
