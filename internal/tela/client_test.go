package tela

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/moyuwangzi/tela-workbench/internal/apperr"
)

// fakeTela answers like tela serve: a video takes polls polls, then completes (or fails).
type fakeTela struct {
	mu      sync.Mutex
	polls   int
	fail    bool
	deleted []string
	body    map[string]any
	auth    string
}

func (f *fakeTela) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.auth = r.Header.Get("Authorization")
	switch {
	case r.URL.Path == "/health":
		w.Write([]byte(`{"ready":true,"model":"m"}`))
	case r.URL.Path == "/free":
		w.Write([]byte(`{}`))
	case r.URL.Path == "/v1/images/generations":
		json.NewDecoder(r.Body).Decode(&f.body)
		if f.body["prompt"] == "bad" {
			w.WriteHeader(400)
			w.Write([]byte(`{"error":{"message":"size too big"}}`))
			return
		}
		if f.body["stream"] == true {
			w.Header().Set("Content-Type", "text/event-stream")
			w.Write([]byte(": hello\n\nevent: image_generation.partial_image\n" +
				`data: {"type":"image_generation.partial_image","b64_json":"UDE=","step":1,"steps":4}` + "\n\n"))
			switch f.body["prompt"] {
			case "oom":
				w.Write([]byte("event: error\n" + `data: {"type":"error","error":{"message":"out of memory"}}` + "\n\n"))
			case "cut":
			default:
				w.Write([]byte("event: image_generation.completed\n" +
					`data: {"type":"image_generation.completed","b64_json":"UE5HREFUQQ==","size":"64x64"}` + "\n\n"))
			}
			return
		}
		w.Write([]byte(`{"data":[{"url":"/files/img1.png"}]}`))
	case r.URL.Path == "/files/img1.png":
		w.Write([]byte("PNGDATA"))
	case r.URL.Path == "/v1/videos" && r.Method == "POST":
		json.NewDecoder(r.Body).Decode(&f.body)
		w.Write([]byte(`{"id":"v1","status":"queued"}`))
	case r.URL.Path == "/v1/videos/v1" && r.Method == "GET":
		f.polls--
		switch {
		case f.polls > 0:
			w.Write([]byte(`{"id":"v1","status":"in_progress","progress":40}`))
		case f.fail:
			w.Write([]byte(`{"id":"v1","status":"failed","error":{"message":"out of memory"}}`))
		default:
			w.Write([]byte(`{"id":"v1","status":"completed","progress":100,"seed":5}`))
		}
	case r.URL.Path == "/v1/videos/v1/content":
		w.Write([]byte("MP4DATA"))
	case r.Method == "DELETE":
		f.deleted = append(f.deleted, r.URL.Path)
		w.Write([]byte(`{}`))
	default:
		w.WriteHeader(502)
		w.Write([]byte("<html>bad gateway</html>"))
	}
}

func setup(t *testing.T) (*fakeTela, *Client, string) {
	f := &fakeTela{polls: 3}
	srv := httptest.NewServer(f)
	t.Cleanup(srv.Close)
	return f, &Client{URL: srv.URL, Key: func() string { return "k1" }, PollEvery: time.Millisecond}, t.TempDir()
}

func TestHealthAndImage(t *testing.T) {
	f, c, dir := setup(t)
	ctx := context.Background()
	if !c.Ready(ctx) {
		t.Fatal("not ready")
	}
	if f.auth != "Bearer k1" {
		t.Errorf("auth %q", f.auth)
	}
	if err := c.FreeVRAM(ctx); err != nil {
		t.Fatal(err)
	}
	out := filepath.Join(dir, "a.png")
	if _, err := c.GenerateImage(ctx, map[string]any{"prompt": "cat", "size": "64x64"}, out, nil); err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(out); string(b) != "PNGDATA" {
		t.Errorf("image %q", b)
	}
	if f.body["response_format"] != "url" || f.body["output_format"] != "png" || f.body["size"] != "64x64" {
		t.Errorf("body %v", f.body)
	}
	_, err := c.GenerateImage(ctx, map[string]any{"prompt": "bad"}, out, nil)
	var te *Error
	if !errors.As(err, &te) || te.Msg != "tela 400: size too big" {
		t.Errorf("error %v", err)
	}
	resp, _ := c.do(ctx, "GET", "/nothing", nil, time.Second)
	if err := check(resp); err == nil || err.Error() != "tela 502: <html>bad gateway</html>" {
		t.Errorf("non-JSON error %v", err)
	}
	if _, err := os.Stat(out + ".part"); err == nil {
		t.Error("partial file left")
	}
}

func TestImageStream(t *testing.T) {
	f, c, dir := setup(t)
	ctx := context.Background()
	out := filepath.Join(dir, "a.png")
	var seen []ImagePreview
	keep := func(p ImagePreview) { seen = append(seen, p) }
	res, err := c.GenerateImage(ctx, map[string]any{"prompt": "cat"}, out, keep)
	if err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(out); string(b) != "PNGDATA" || res["size"] != "64x64" {
		t.Errorf("image %q, %v", b, res)
	}
	if len(seen) != 1 || seen[0].Step != 1 || seen[0].Steps != 4 || string(seen[0].PNG) != "P1" {
		t.Errorf("previews %+v", seen)
	}
	if f.body["response_format"] != "b64_json" || f.body["partial_images"] != 64.0 {
		t.Errorf("body %v", f.body)
	}
	for prompt, want := range map[string]string{"bad": "tela 400: size too big", "oom": "tela 渲染失败：out of memory",
		"cut": "tela 渲染失败：the stream ended before the picture was done"} {
		out := filepath.Join(dir, prompt+".png")
		if _, err := c.GenerateImage(ctx, map[string]any{"prompt": prompt}, out, keep); err == nil || err.Error() != want {
			t.Errorf("%s: %v, want %s", prompt, err, want)
		}
		if _, err := os.Stat(out); err == nil {
			t.Errorf("%s: a picture was written", prompt)
		}
	}
}

func TestVideo(t *testing.T) {
	f, c, dir := setup(t)
	out := filepath.Join(dir, "a.mp4")
	var seen []float64
	job, err := c.GenerateVideo(context.Background(), map[string]any{"prompt": "x", "frames": 121}, out,
		func(p float64, _ map[string]any) { seen = append(seen, p) }, nil)
	if err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(out); string(b) != "MP4DATA" || job["seed"] != 5.0 {
		t.Errorf("video %q, job %v", b, job)
	}
	if len(seen) != 3 || seen[0] != 40 || seen[2] != 100 {
		t.Errorf("progress %v", seen)
	}
	if strings.Join(f.deleted, ",") != "/v1/videos/v1" {
		t.Errorf("deleted %v", f.deleted)
	}

	f.polls, f.fail, f.deleted = 2, true, nil
	_, err = c.GenerateVideo(context.Background(), map[string]any{}, out, nil, nil)
	if err == nil || err.Error() != "tela 渲染失败：out of memory" || len(f.deleted) != 1 {
		t.Errorf("failure %v, deleted %v", err, f.deleted)
	}

	f.polls, f.fail, f.deleted = 100, false, nil
	n := 0
	_, err = c.GenerateVideo(context.Background(), map[string]any{}, out, nil, func() bool { n++; return n > 2 })
	if !errors.Is(err, apperr.Cancelled) || len(f.deleted) != 1 {
		t.Errorf("cancel %v, deleted %v", err, f.deleted)
	}
}
