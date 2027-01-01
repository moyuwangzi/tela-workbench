// Package tela is a client for `tela serve` (OpenAI-compatible /v1/* API).
package tela

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"strings"
	"time"

	"github.com/moyuwangzi/tela-workbench/internal/apperr"
)

// Client talks to one tela serve.
type Client struct {
	URL string
	Key func() string // read lazily: the runner writes the key file when it first starts tela
	// PollEvery is how often a video render's progress is asked for.
	PollEvery time.Duration
	HTTP      *http.Client
}

// Error is a failure reported by tela.
type Error struct{ Msg string }

func (e *Error) Error() string { return e.Msg }

func (c *Client) http() *http.Client {
	if c.HTTP != nil {
		return c.HTTP
	}
	return http.DefaultClient
}

func (c *Client) do(ctx context.Context, method, path string, body any, timeout time.Duration) (*http.Response, error) {
	var rd io.Reader
	if body != nil {
		b, err := json.Marshal(body)
		if err != nil {
			return nil, err
		}
		rd = bytes.NewReader(b)
	}
	if timeout > 0 {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, timeout)
		// the body is read by the caller: cancel when it is closed
		req, err := c.request(ctx, method, path, rd)
		if err != nil {
			cancel()
			return nil, err
		}
		resp, err := c.http().Do(req)
		if err != nil {
			cancel()
			return nil, err
		}
		resp.Body = &cancelBody{resp.Body, cancel}
		return resp, nil
	}
	req, err := c.request(ctx, method, path, rd)
	if err != nil {
		return nil, err
	}
	return c.http().Do(req)
}

type cancelBody struct {
	io.ReadCloser
	cancel context.CancelFunc
}

func (b *cancelBody) Close() error {
	err := b.ReadCloser.Close()
	b.cancel()
	return err
}

func (c *Client) request(ctx context.Context, method, path string, body io.Reader) (*http.Request, error) {
	u := path
	if !strings.HasPrefix(path, "http://") && !strings.HasPrefix(path, "https://") {
		u = strings.TrimRight(c.URL, "/") + "/" + strings.TrimLeft(path, "/")
	}
	req, err := http.NewRequestWithContext(ctx, method, u, body)
	if err != nil {
		return nil, err
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if c.Key != nil {
		if k := c.Key(); k != "" {
			req.Header.Set("Authorization", "Bearer "+k)
		}
	}
	return req, nil
}

// check turns a failed response into an Error with tela's message.
func check(resp *http.Response) error {
	if resp.StatusCode >= 200 && resp.StatusCode < 300 {
		return nil
	}
	b, _ := io.ReadAll(io.LimitReader(resp.Body, 64<<10))
	msg := ""
	var data struct {
		Error json.RawMessage `json:"error"`
	}
	if json.Unmarshal(b, &data) == nil && len(data.Error) > 0 {
		var e struct {
			Message string `json:"message"`
		}
		if json.Unmarshal(data.Error, &e) == nil && e.Message != "" {
			msg = e.Message
		} else {
			msg = string(data.Error)
		}
	} else {
		msg = string(b)
		if len([]rune(msg)) > 500 {
			msg = string([]rune(msg)[:500])
		}
	}
	return &Error{Msg: fmt.Sprintf("tela %d: %s", resp.StatusCode, msg)}
}

func decode(resp *http.Response, v any) error {
	defer resp.Body.Close()
	if err := check(resp); err != nil {
		return err
	}
	return json.NewDecoder(resp.Body).Decode(v)
}

// Health asks whether tela serve is up and what it runs.
func (c *Client) Health(ctx context.Context) (map[string]any, error) {
	resp, err := c.do(ctx, "GET", "/health", nil, 4*time.Second)
	if err != nil {
		return nil, err
	}
	var h map[string]any
	return h, decode(resp, &h)
}

// Ready reports whether tela serve answers and has its model loaded.
func (c *Client) Ready(ctx context.Context) bool {
	h, err := c.Health(ctx)
	return err == nil && h["ready"] == true
}

// FreeVRAM moves the weights out of the GPU (they come back on the next request).
func (c *Client) FreeVRAM(ctx context.Context) error {
	resp, err := c.do(ctx, "POST", "/free", nil, 60*time.Second)
	if err != nil {
		return err
	}
	resp.Body.Close()
	return check(resp)
}

// ImagePreview is a still on its way: the picture so far (PNG) after one of its steps.
type ImagePreview struct {
	Step, Steps int
	PNG         []byte
}

// GenerateImage renders a still (synchronous on the tela side; minutes on a cold start) into out. With
// preview (tela 0.6.3) the picture is streamed: preview is called with each one tela sends on the way.
func (c *Client) GenerateImage(ctx context.Context, payload map[string]any, out string,
	preview func(ImagePreview)) (map[string]any, error) {
	if preview != nil {
		return c.streamImage(ctx, payload, out, preview)
	}
	body := map[string]any{}
	for k, v := range payload {
		body[k] = v
	}
	body["response_format"], body["output_format"] = "url", "png"
	resp, err := c.do(ctx, "POST", "/v1/images/generations", body, 30*time.Minute)
	if err != nil {
		return nil, err
	}
	var res map[string]any
	if err := decode(resp, &res); err != nil {
		return nil, err
	}
	url := ""
	if data, ok := res["data"].([]any); ok && len(data) > 0 {
		if d, ok := data[0].(map[string]any); ok {
			url, _ = d["url"].(string)
		}
	}
	if url == "" {
		s := fmt.Sprint(res)
		if len(s) > 300 {
			s = s[:300]
		}
		return nil, &Error{Msg: "tela 没有返回图片地址：" + s}
	}
	return res, c.download(ctx, url, out, 30*time.Minute)
}

// maxPartials is the most previews tela sends of one still; it never sends more than one per step.
const maxPartials = 64

// streamImage is GenerateImage over Server-Sent Events: image_generation.partial_image events, then
// .completed with the picture itself, or an error event. Closing the stream stops the render.
func (c *Client) streamImage(ctx context.Context, payload map[string]any, out string,
	preview func(ImagePreview)) (map[string]any, error) {
	body := map[string]any{}
	for k, v := range payload {
		body[k] = v
	}
	body["response_format"], body["output_format"] = "b64_json", "png"
	body["stream"], body["partial_images"] = true, maxPartials
	resp, err := c.do(ctx, "POST", "/v1/images/generations", body, 30*time.Minute)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if err := check(resp); err != nil {
		return nil, err
	}
	rd := bufio.NewReaderSize(resp.Body, 64<<10)
	for {
		line, err := rd.ReadBytes('\n') // a finished 16 MP picture is one line of tens of MB
		if data, ok := bytes.CutPrefix(line, []byte("data:")); ok && err == nil {
			var ev struct {
				Type  string `json:"type"`
				Image []byte `json:"b64_json"`
				Size  string `json:"size"`
				Step  int    `json:"step"`
				Steps int    `json:"steps"`
				Error struct {
					Message string `json:"message"`
				} `json:"error"`
			}
			if jerr := json.Unmarshal(data, &ev); jerr != nil {
				return nil, &Error{Msg: fmt.Sprintf("tela 渲染失败：%v", jerr)}
			}
			switch {
			case ev.Type == "error":
				return nil, &Error{Msg: "tela 渲染失败：" + ev.Error.Message}
			case strings.HasSuffix(ev.Type, ".partial_image"):
				preview(ImagePreview{Step: ev.Step, Steps: ev.Steps, PNG: ev.Image})
			case strings.HasSuffix(ev.Type, ".completed"):
				return map[string]any{"size": ev.Size, "output_format": "png"}, save(bytes.NewReader(ev.Image), out)
			}
		}
		if err == io.EOF {
			return nil, &Error{Msg: "tela 渲染失败：the stream ended before the picture was done"}
		}
		if err != nil {
			return nil, err
		}
	}
}

func (c *Client) download(ctx context.Context, path, out string, timeout time.Duration) error {
	resp, err := c.do(ctx, "GET", path, nil, timeout)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if err := check(resp); err != nil {
		return err
	}
	return save(resp.Body, out)
}

// save writes r into out, which appears only once it is complete.
func save(r io.Reader, out string) error {
	tmp := out + ".part"
	f, err := os.Create(tmp)
	if err != nil {
		return err
	}
	if _, err := io.Copy(f, r); err != nil {
		f.Close()
		os.Remove(tmp)
		return err
	}
	if err := f.Close(); err != nil {
		os.Remove(tmp)
		return err
	}
	return os.Rename(tmp, out)
}

// Preview saves a running render's latest live preview picture (PNG, tela 0.5.26) into out. tela answers 404
// before the first one and after the render.
func (c *Client) Preview(ctx context.Context, vid, out string) error {
	return c.download(ctx, "/v1/videos/"+vid+"/preview", out, 20*time.Second)
}

// GenerateVideo submits a render, follows its progress and downloads the result into out. cancelled is
// polled with the progress; when it says so, the render is cancelled on the tela side too.
func (c *Client) GenerateVideo(ctx context.Context, payload map[string]any, out string,
	progress func(pct float64, info map[string]any), cancelled func() bool) (map[string]any, error) {
	resp, err := c.do(ctx, "POST", "/v1/videos", payload, time.Minute)
	if err != nil {
		return nil, err
	}
	var job map[string]any
	if err := decode(resp, &job); err != nil {
		return nil, err
	}
	vid, _ := job["id"].(string)
	if vid == "" {
		return nil, &Error{Msg: "tela 没有返回任务编号"}
	}
	defer func() { // frees tela's temp mp4, and cancels the render if it is still running
		dctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		if r, err := c.do(dctx, "DELETE", "/v1/videos/"+vid, nil, 0); err == nil {
			r.Body.Close()
		}
	}()
	every := c.PollEvery
	if every == 0 {
		every = 1500 * time.Millisecond
	}
	for {
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-time.After(every):
		}
		if cancelled != nil && cancelled() {
			return nil, apperr.Cancelled
		}
		resp, err := c.do(ctx, "GET", "/v1/videos/"+vid, nil, time.Minute)
		if err != nil {
			return nil, err
		}
		job = nil
		if err := decode(resp, &job); err != nil {
			return nil, err
		}
		if progress != nil {
			pct, _ := job["progress"].(float64)
			progress(pct, job)
		}
		switch job["status"] {
		case "completed":
			return job, c.download(ctx, "/v1/videos/"+vid+"/content", out, 10*time.Minute)
		case "failed":
			msg := job["error"]
			if m, ok := msg.(map[string]any); ok {
				if s, ok := m["message"].(string); ok && s != "" {
					msg = s
				}
			}
			return nil, &Error{Msg: fmt.Sprintf("tela 渲染失败：%v", msg)}
		}
	}
}
