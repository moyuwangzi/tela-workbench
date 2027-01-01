// Package llm talks to the AI provider that writes prompts: any OpenAI-compatible endpoint (/chat/completions,
// /models), or the "local model" (llama-server, Ollama, LM Studio …) on this machine.
package llm

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"image"
	"image/jpeg"
	_ "image/png" // pictures the AI is shown
	"io"
	"maps"
	"net"
	"net/http"
	"net/url"
	"os"
	"regexp"
	"sort"
	"strings"
	"syscall"
	"time"

	"golang.org/x/image/draw"
	_ "golang.org/x/image/webp"

	"github.com/moyuwangzi/tela-workbench/internal/apperr"
	"github.com/moyuwangzi/tela-workbench/internal/config"
	"github.com/moyuwangzi/tela-workbench/internal/exif"
	"github.com/moyuwangzi/tela-workbench/internal/settings"
)

// Error is a failure of the AI provider; its message is meant for the page.
func Error(format string, a ...any) error { return apperr.Upstream(format, a...) }

// Part is one piece of a user message: text, or a picture (a file path).
type Part struct {
	Text  string
	Image string
}

// Text and Image make parts.
func Text(s string) Part  { return Part{Text: s} }
func Image(p string) Part { return Part{Image: p} }

// Chatter sends one conversation turn and returns the answer.
type Chatter interface {
	Chat(ctx context.Context, system string, parts []Part, temperature *float64, maxTokens *int) (string, error)
}

// Client is the provider set up on the 设置 page.
type Client struct {
	Cfg      *config.Config
	Settings settings.Store
	HTTP     *http.Client

	efforts effortMemo // what each model can do about its thinking effort (effort.go)
}

func (c *Client) http() *http.Client {
	if c.HTTP != nil {
		return c.HTTP
	}
	return &http.Client{Timeout: 600 * time.Second}
}

// LocalEndpoint is the "local model" provider's address and key: LLAMA_ENDPOINT_FILE ("host port", for a
// llama-server job whose node changes) when set, else LLAMA_URL.
func LocalEndpoint(cfg *config.Config) (string, string, error) {
	key := ""
	if cfg.LlamaKeyFile != "" {
		if b, err := os.ReadFile(cfg.LlamaKeyFile); err == nil {
			key = strings.TrimSpace(string(b))
		}
	}
	if cfg.LlamaEndpointFile == "" {
		return cfg.LlamaURL, key, nil
	}
	b, err := os.ReadFile(cfg.LlamaEndpointFile)
	f := strings.Fields(string(b))
	if err != nil || len(f) < 2 {
		return "", "", Error("无法读取本地 llama 地址 %s（llama 作业没在运行？）", cfg.LlamaEndpointFile)
	}
	return "http://" + f[0] + ":" + f[1] + "/v1", key, nil
}

// endpoint is (base URL, key, model, profile) of the active provider.
func (c *Client) endpoint() (string, string, string, settings.Profile, error) {
	p, err := c.Settings.ActiveProfile()
	if err != nil {
		return "", "", "", p, err
	}
	if p.Provider == "local_llama" {
		base, key, err := LocalEndpoint(c.Cfg)
		return base, key, p.Model, p, err
	}
	base := strings.TrimRight(p.BaseURL, "/")
	if base == "" {
		return "", "", "", p, Error("未配置 LLM：请在设置里填写接口地址")
	}
	return base, p.APIKey, p.Model, p, nil
}

// ListModels asks an endpoint which models it offers (GET {base}/models).
func ListModels(ctx context.Context, base, key string, timeout time.Duration) ([]string, error) {
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, "GET", strings.TrimRight(base, "/")+"/models", nil)
	if err != nil {
		return nil, Error("连不上 %s：%v", base, err)
	}
	if key != "" {
		req.Header.Set("Authorization", "Bearer "+key)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return nil, Error("连不上 %s：%s", base, netReason(err))
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	if resp.StatusCode == 401 || resp.StatusCode == 403 {
		return nil, Error("API key 不对或没有权限（HTTP %d）", resp.StatusCode)
	}
	if resp.StatusCode < 200 || resp.StatusCode > 299 {
		return nil, Error("获取模型列表失败：HTTP %d %s", resp.StatusCode, trunc(string(body), 200))
	}
	var data any
	if json.Unmarshal(body, &data) != nil {
		return nil, Error("接口返回的不是 JSON，地址是不是少了 /v1？")
	}
	rows, _ := data.([]any)
	if m, ok := data.(map[string]any); ok {
		rows, _ = m["data"].([]any)
	}
	seen := map[string]bool{}
	for _, r := range rows {
		m, ok := r.(map[string]any)
		if !ok {
			continue
		}
		id, _ := m["id"].(string)
		if id == "" {
			id, _ = m["name"].(string)
		}
		if id != "" {
			seen[id] = true
		}
	}
	out := []string{}
	for id := range seen {
		out = append(out, id)
	}
	sort.Strings(out)
	return out, nil
}

// netReason is a short reason a request failed, without Go's "Get "url": dial tcp …" wrapping.
func netReason(err error) string {
	var dns *net.DNSError
	var op *net.OpError
	switch {
	case errors.Is(err, context.DeadlineExceeded) || os.IsTimeout(err):
		return "等待超时"
	case errors.As(err, &dns):
		return "找不到这个地址（" + dns.Name + "）"
	case errors.Is(err, syscall.ECONNREFUSED):
		return "连接被拒绝（服务没在运行？）"
	case errors.As(err, &op):
		return op.Err.Error()
	}
	var ue *url.Error
	if errors.As(err, &ue) {
		return ue.Err.Error()
	}
	return err.Error()
}

func trunc(s string, n int) string {
	if r := []rune(s); len(r) > n {
		return string(r[:n])
	}
	return s
}

// DataURI downscales a picture (the AI only needs to see the content, not every pixel) into a JPEG data URI.
func DataURI(path string, maxSide int) (string, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer f.Close()
	img, _, err := image.Decode(f)
	if err != nil {
		return "", Error("读不了图片 %s：%v", path, err)
	}
	b := img.Bounds()
	w, h := b.Dx(), b.Dy()
	if w > maxSide || h > maxSide {
		if w >= h {
			w, h = maxSide, max(1, h*maxSide/w)
		} else {
			w, h = max(1, w*maxSide/h), maxSide
		}
	}
	dst := image.NewRGBA(image.Rect(0, 0, w, h))
	draw.CatmullRom.Scale(dst, dst.Bounds(), img, b, draw.Src, nil)
	dst = exif.Upright(dst, exif.Orientation(path)) // a phone photo stored on its side
	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, dst, &jpeg.Options{Quality: 88}); err != nil {
		return "", err
	}
	return "data:image/jpeg;base64," + base64.StdEncoding.EncodeToString(buf.Bytes()), nil
}

var thinkRE = regexp.MustCompile(`(?s)<think>.*?</think>`)

// Chat sends one user message made of text and pictures in the given order (interleaving matters for prompts
// that put a label right before each picture). nil temperature / maxTokens = the provider's settings.
func (c *Client) Chat(ctx context.Context, system string, parts []Part, temperature *float64, maxTokens *int) (string, error) {
	base, key, model, prof, err := c.endpoint()
	if err != nil {
		return "", err
	}
	var content any
	allText := true
	for _, p := range parts {
		if p.Image != "" {
			allText = false
		}
	}
	if allText {
		texts := make([]string, len(parts))
		for i, p := range parts {
			texts[i] = p.Text
		}
		content = strings.Join(texts, "\n\n")
	} else {
		var list []map[string]any
		for _, p := range parts {
			if p.Image != "" {
				uri, err := DataURI(p.Image, 1024)
				if err != nil {
					return "", err
				}
				list = append(list, map[string]any{"type": "image_url", "image_url": map[string]string{"url": uri}})
			} else {
				list = append(list, map[string]any{"type": "text", "text": p.Text})
			}
		}
		content = list
	}
	var messages []map[string]any
	if system != "" {
		messages = append(messages, map[string]any{"role": "system", "content": system})
	}
	messages = append(messages, map[string]any{"role": "user", "content": content})
	body := map[string]any{"messages": messages, "temperature": prof.Temperature, "max_tokens": prof.MaxTokens}
	if temperature != nil {
		body["temperature"] = *temperature
	}
	if maxTokens != nil {
		body["max_tokens"] = *maxTokens
	}
	if model != "" {
		body["model"] = model
	}
	extra, level := map[string]any(nil), ""
	if want := effortFrom(ctx); want != "" {
		e := c.effortFor(ctx, base, key, model)
		if level = Nearest(e.Levels, want); level != "" {
			extra = e.fields(level)
		}
	}
	status, raw, err := c.post(ctx, base, key, body, extra)
	if err == nil && (status == 400 || status == 422) && len(extra) > 0 {
		// the API may not take this level after all: ask once more without it, and remember if that was it
		s2, raw2, err2 := c.post(ctx, base, key, body, nil)
		if err2 == nil && s2 >= 200 && s2 <= 299 {
			c.refuseEffort(base, model, level)
		}
		status, raw, err = s2, raw2, err2
	}
	if err != nil {
		return "", err
	}
	if status < 200 || status > 299 {
		return "", Error("LLM HTTP %d: %s", status, trunc(string(raw), 500))
	}
	var out struct {
		Choices []struct {
			Message struct {
				Content *string `json:"content"`
			} `json:"message"`
			FinishReason string `json:"finish_reason"`
		} `json:"choices"`
	}
	if json.Unmarshal(raw, &out) != nil || len(out.Choices) == 0 {
		return "", Error("LLM 返回格式异常：%s", trunc(string(raw), 300))
	}
	text := ""
	if out.Choices[0].Message.Content != nil {
		text = *out.Choices[0].Message.Content
	}
	text = strings.TrimSpace(thinkRE.ReplaceAllString(text, ""))
	if text == "" && out.Choices[0].FinishReason == "length" {
		return "", Error("AI 的思考过程用完了输出长度上限，正文没写出来：把「AI 思考强度」调低，或在设置里把「最大输出长度」调大")
	}
	return text, nil
}

// post sends one chat request (extra: fields put on top of body) and returns the status and the answer.
func (c *Client) post(ctx context.Context, base, key string, body, extra map[string]any) (int, []byte, error) {
	all := maps.Clone(body)
	maps.Copy(all, extra)
	b, _ := json.Marshal(all)
	req, err := http.NewRequestWithContext(ctx, "POST", base+"/chat/completions", bytes.NewReader(b))
	if err != nil {
		return 0, nil, Error("LLM 地址无效：%v", err)
	}
	req.Header.Set("Content-Type", "application/json")
	if key != "" {
		req.Header.Set("Authorization", "Bearer "+key)
	}
	resp, err := c.http().Do(req)
	if err != nil {
		if ctx.Err() != nil {
			return 0, nil, context.Cause(ctx)
		}
		return 0, nil, Error("连不上 %s：%s", base, netReason(err))
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(io.LimitReader(resp.Body, 16<<20))
	return resp.StatusCode, raw, nil
}

// Status checks whether the provider answers (asked only when someone looks: every check is a request).
func (c *Client) Status(ctx context.Context) map[string]any {
	base, key, model, _, err := c.endpoint()
	if err != nil {
		return map[string]any{"ok": false, "error": apperr.Message(err)}
	}
	ids, err := ListModels(ctx, base, key, 5*time.Second)
	if err != nil {
		return map[string]any{"ok": false, "base_url": base, "error": apperr.Message(err)}
	}
	if model == "" && len(ids) > 0 {
		model = ids[0]
	}
	return map[string]any{"ok": true, "base_url": base, "model": model, "error": ""}
}
