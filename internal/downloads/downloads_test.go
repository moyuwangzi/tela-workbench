package downloads

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

// toFake sends every request to the fake server, keeping the host it was meant for in X-Host.
type toFake struct{ srv *url.URL }

func (t toFake) RoundTrip(r *http.Request) (*http.Response, error) {
	r = r.Clone(r.Context())
	r.Header.Set("X-Host", r.URL.Host)
	r.URL.Scheme, r.URL.Host = t.srv.Scheme, t.srv.Host
	return http.DefaultTransport.RoundTrip(r)
}

type seen struct {
	mu   sync.Mutex
	auth map[string]string // host+path → Authorization
}

func fake(t *testing.T) (*Service, *seen, chan struct{}) {
	rec := &seen{auth: map[string]string{}}
	release := make(chan struct{})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		host := r.Header.Get("X-Host")
		rec.mu.Lock()
		rec.auth[host+r.URL.Path] = r.Header.Get("Authorization")
		rec.mu.Unlock()
		switch host + r.URL.Path {
		case "huggingface.co/me/repo/resolve/main/loras/my_lora.safetensors":
			w.Write([]byte("LORA"))
		case "huggingface.co/me/repo/resolve/v2/big%20model.safetensors", "huggingface.co/me/repo/resolve/v2/big model.safetensors":
			http.Redirect(w, r, "https://cdn-lfs.hf.co/blob/xyz", http.StatusFound)
		case "cdn-lfs.hf.co/blob/xyz":
			w.Header().Set("Content-Disposition", `attachment; filename*=UTF-8''%E5%9F%BA%E6%A8%A1.safetensors`)
			w.Write([]byte("BASEMODEL"))
		case "huggingface.co/me/repo/resolve/main/gated.safetensors":
			w.WriteHeader(403)
		case "huggingface.co/me/repo/resolve/main/missing.safetensors":
			w.WriteHeader(404)
		case "huggingface.co/me/repo/resolve/main/readme.txt":
			w.Write([]byte("hi"))
		case "huggingface.co/me/repo/resolve/main/mystery.safetensors":
			w.Write([]byte("?"))
		case "huggingface.co/me/repo/resolve/main/short_lora.safetensors":
			w.Header().Set("Content-Length", "100")
			w.Write([]byte("only a bit"))
		case "huggingface.co/me/repo/resolve/main/slow_lora.safetensors":
			w.Header().Set("Content-Length", "100")
			w.Write([]byte("start"))
			w.(http.Flusher).Flush()
			select {
			case <-release:
			case <-r.Context().Done():
			}
		case "civitai.com/api/v1/models/42":
			json.NewEncoder(w).Encode(map[string]any{"type": "LORA", "modelVersions": []any{map[string]any{"id": 777}, map[string]any{"id": 1}}})
		case "civitai.com/api/v1/models/43":
			json.NewEncoder(w).Encode(map[string]any{"modelVersions": []any{}})
		case "civitai.com/api/v1/model-versions/555":
			json.NewEncoder(w).Encode(map[string]any{"model": map[string]any{"type": "Checkpoint"}})
		case "civitai.com/api/download/models/777":
			w.Header().Set("Content-Disposition", `attachment; filename="civ_style.safetensors"`)
			w.Write([]byte("CIV"))
		case "civitai.com/api/download/models/555":
			w.Header().Set("Content-Disposition", `attachment; filename="ckpt.safetensors"`)
			w.Write([]byte("CK"))
		default:
			w.WriteHeader(404)
		}
	}))
	t.Cleanup(srv.Close)
	u, _ := url.Parse(srv.URL)
	s := &Service{Models: t.TempDir(), HFToken: "hf-secret", HTTP: &http.Client{Transport: toFake{u}}}
	return s, rec, release
}

func wait(t *testing.T, s *Service, id string) Task {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		for _, it := range s.Listing()["items"].([]Task) {
			if it.ID == id && it.Status != "running" {
				return it
			}
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("download %s did not finish", id)
	return Task{}
}

func TestDownloads(t *testing.T) {
	s, rec, release := fake(t)
	ctx := context.Background()

	// hf:// with the folder guessed from the path, token sent to huggingface.co
	tk, err := s.Start(ctx, " hf://me/repo/loras/my_lora.safetensors ", "")
	if err != nil {
		t.Fatal(err)
	}
	if tk.Name != "my_lora.safetensors" || tk.Folder == nil || *tk.Folder != "loras" || tk.URL != "hf://me/repo/loras/my_lora.safetensors" {
		t.Fatalf("start: %+v", tk)
	}
	if got := wait(t, s, tk.ID); got.Status != "done" || got.Bytes != 4 || got.Finished == nil {
		t.Fatalf("done: %+v", got)
	}
	if b, _ := os.ReadFile(filepath.Join(s.Models, "loras", "my_lora.safetensors")); string(b) != "LORA" {
		t.Fatalf("file: %q", b)
	}
	if rec.auth["huggingface.co/me/repo/resolve/main/loras/my_lora.safetensors"] != "Bearer hf-secret" {
		t.Fatal("token not sent to huggingface.co")
	}

	// a blob link that redirects to the CDN: the name comes from Content-Disposition, the token stays home
	tk, err = s.Start(ctx, "https://huggingface.co/me/repo/blob/v2/big%20model.safetensors", "diffusion_models")
	if err != nil {
		t.Fatal(err)
	}
	if tk.Name != "big model.safetensors" {
		t.Fatalf("name before: %q", tk.Name)
	}
	if got := wait(t, s, tk.ID); got.Status != "done" || got.Name != "基模.safetensors" {
		t.Fatalf("redirect: %+v", got)
	}
	if a, ok := rec.auth["cdn-lfs.hf.co/blob/xyz"]; !ok || a != "" {
		t.Fatalf("CDN got Authorization %q (seen %v)", a, ok)
	}

	// civitai model page → its first version, folder from the model type
	tk, err = s.Start(ctx, "https://civitai.com/models/42/some-style", "")
	if err != nil {
		t.Fatal(err)
	}
	if got := wait(t, s, tk.ID); got.Status != "done" || *got.Folder != "loras" || got.Name != "civ_style.safetensors" {
		t.Fatalf("civitai: %+v", got)
	}
	tk, _ = s.Start(ctx, "https://civitai.com/models/42?modelVersionId=555", "")
	if got := wait(t, s, tk.ID); got.Status != "done" || *got.Folder != "diffusion_models" {
		t.Fatalf("civitai version: %+v", got)
	}

	failures := map[string]string{
		"hf://me/repo/gated.safetensors":         "Hugging Face 拒绝下载（HTTP 403）：已经带了 token，检查它有没有读取权限、有没有在模型页上同意许可",
		"hf://me/repo/missing.safetensors":       "文件不存在（HTTP 404），检查链接",
		"hf://me/repo/readme.txt":                "「readme.txt」不是模型文件，只接受 .safetensors 和 .pth",
		"hf://me/repo/mystery.safetensors":       "看不出「mystery.safetensors」该放哪个文件夹，在下载框旁边选一个再试",
		"hf://me/repo/loras/my_lora.safetensors": "loras/my_lora.safetensors 已经有了",
		"hf://me/repo/short_lora.safetensors":    "网络错误：连接中途断了",
	}
	for link, want := range failures {
		tk, err := s.Start(ctx, link, "")
		if err != nil {
			t.Fatalf("%s: %v", link, err)
		}
		if got := wait(t, s, tk.ID); got.Status != "failed" || got.Error != want {
			t.Errorf("%s: %s %q, want %q", link, got.Status, got.Error, want)
		}
	}
	if _, err := os.Stat(filepath.Join(s.Models, "loras", "short_lora.safetensors.part")); err == nil {
		t.Error("partial file left behind")
	}

	refused := map[string]string{
		"http://huggingface.co/a/b/resolve/main/x.safetensors": "只支持 https 链接",
		"https://example.com/x.safetensors":                    "只支持 Hugging Face（huggingface.co 或 hf://）和 Civitai 的链接",
		"https://huggingface.co/me/repo":                       "Hugging Face 链接要指向具体文件（…/blob/main/xxx.safetensors 或 …/resolve/main/…）",
		"hf://me/repo":                                         "hf:// 链接要写成 hf://作者/仓库/文件路径",
		"https://civitai.com/user/x":                           "Civitai 链接要是模型页（civitai.com/models/…）或下载链接",
		"https://civitai.com/models/43":                        "这个 Civitai 模型没有可下载的版本",
		"https://civitai.com/models/44":                        "Civitai 找不到这个模型（HTTP 404）",
	}
	for link, want := range refused {
		if _, err := s.Start(ctx, link, ""); err == nil || err.Error() != want {
			t.Errorf("%s: %v, want %q", link, err, want)
		}
	}
	if _, err := s.Start(ctx, "hf://a/b/c.safetensors", "nope"); err == nil || err.Error() != "未知的文件夹" {
		t.Errorf("folder: %v", err)
	}

	// cancel a running download, then take it off the list
	tk, _ = s.Start(ctx, "hf://me/repo/slow_lora.safetensors", "")
	for i := 0; i < 200; i++ {
		if b, _ := os.ReadFile(filepath.Join(s.Models, "loras", "slow_lora.safetensors.part")); len(b) > 0 {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	if _, err := s.Cancel(tk.ID); err != nil {
		t.Fatal(err)
	}
	if got := wait(t, s, tk.ID); got.Status != "cancelled" {
		t.Fatalf("cancel: %+v", got)
	}
	close(release)
	if _, err := os.Stat(filepath.Join(s.Models, "loras", "slow_lora.safetensors.part")); err == nil {
		t.Error("cancelled part left behind")
	}
	if _, err := s.Cancel(tk.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Cancel(tk.ID); err == nil || err.Error() != "没有这个下载" {
		t.Fatalf("cancel twice: %v", err)
	}

	l := s.Listing()
	b, _ := json.Marshal(l["folders"])
	if !strings.HasPrefix(string(b), `{"diffusion_models":"基模","loras":"LoRA",`) {
		t.Errorf("folders order: %s", b)
	}
	if l["hf_token"] != "env" || l["civitai_token"] != "" {
		t.Errorf("tokens: %v", l)
	}
}

// A token typed into the page wins over local.env's; the listing says where each comes from, never the value.
// StartAs saves under the name given, whatever the site calls the file (the 体检 page's TaoMate-RefVSR files).
func TestStartAs(t *testing.T) {
	s, _, _ := fake(t)
	tk, err := s.StartAs(context.Background(), "https://huggingface.co/me/repo/blob/v2/big%20model.safetensors",
		"latent_upscale_models", "renamed_upsampler.safetensors")
	if err != nil {
		t.Fatal(err)
	}
	if got := wait(t, s, tk.ID); got.Status != "done" || got.Name != "renamed_upsampler.safetensors" {
		t.Fatalf("done: %+v", got)
	}
	if _, err := os.Stat(filepath.Join(s.Models, "latent_upscale_models", "renamed_upsampler.safetensors")); err != nil {
		t.Fatal(err)
	}
}

func TestSavedTokens(t *testing.T) {
	s, rec, _ := fake(t)
	s.Saved = func() (string, string) { return "hf-from-page", "civ-from-page" }
	tk, err := s.Start(context.Background(), "hf://me/repo/loras/my_lora.safetensors", "")
	if err != nil {
		t.Fatal(err)
	}
	wait(t, s, tk.ID)
	if got := rec.auth["huggingface.co/me/repo/resolve/main/loras/my_lora.safetensors"]; got != "Bearer hf-from-page" {
		t.Errorf("huggingface.co got %q, want the page's token", got)
	}
	l := s.Listing()
	if l["hf_token"] != "page" || l["civitai_token"] != "page" {
		t.Errorf("tokens: %v %v", l["hf_token"], l["civitai_token"])
	}
	if b, _ := json.Marshal(l); strings.Contains(string(b), "from-page") || strings.Contains(string(b), "hf-secret") {
		t.Errorf("the listing carries a token: %s", b)
	}
}

func TestGuessFolder(t *testing.T) {
	for in, want := range map[string]string{
		"split_files/vae/wan.safetensors": "vae", "x/text_encoders/umt5.safetensors": "text_encoders",
		"my_LoRA.safetensors": "loras", "foo_controlnet.safetensors": "model_patches", "4x_esrgan.pth": "upscale_models",
		"model_x4.pth": "upscale_models", "qwen_2.5.safetensors": "text_encoders", "h3_latent_upscaler.safetensors": "latent_upscale_models",
		"plain.safetensors": "",
	} {
		if got := GuessFolder(in); got != want {
			t.Errorf("%s: %q, want %q", in, got, want)
		}
	}
}

func TestDownloadToComfy(t *testing.T) {
	s, _, _ := fake(t)
	comfy, to := t.TempDir(), true
	s.Comfy, s.ToComfy = func() string { return comfy }, func() bool { return to }
	if l := s.Listing(); l["root"] != comfy || l["to_comfy"] != true {
		t.Fatalf("listing: %v", l)
	}
	tk, err := s.Start(context.Background(), "hf://me/repo/loras/my_lora.safetensors", "")
	if err != nil {
		t.Fatal(err)
	}
	if got := wait(t, s, tk.ID); got.Status != "done" {
		t.Fatalf("done: %+v", got)
	}
	if b, _ := os.ReadFile(filepath.Join(comfy, "loras", "my_lora.safetensors")); string(b) != "LORA" { // same subfolder, other root
		t.Fatalf("not in the ComfyUI folder: %q", b)
	}
	to = false // back to the main folder: a file the ComfyUI folder has is not fetched again
	tk, _ = s.Start(context.Background(), "hf://me/repo/loras/my_lora.safetensors", "")
	if got := wait(t, s, tk.ID); got.Status != "failed" || !strings.Contains(got.Error, "已经有了") {
		t.Errorf("again: %+v", got)
	}
	s.Comfy = func() string { return "" } // no ComfyUI folder: the main one whatever the choice
	to = true
	if s.Root() != s.Models {
		t.Error("no ComfyUI folder")
	}
}
