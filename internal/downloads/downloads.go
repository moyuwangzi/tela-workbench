// Package downloads is 设置 → 下载模型: paste a Hugging Face or Civitai link, the file lands in the right
// models/ folder.
//
// tela serve never downloads over HTTP, so the workbench fetches the file itself. Only huggingface.co and
// civitai.com links are accepted (their CDNs are reached by redirect). HF_TOKEN / CIVITAI_TOKEN are sent
// to those two hosts only (Go's client drops Authorization when a redirect leaves the host), for gated or
// members-only files.
package downloads

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/moyuwangzi/tela-workbench/internal/apperr"
	"github.com/moyuwangzi/tela-workbench/internal/osutil"
)

// Folder is a models/ subfolder and what it holds.
type Folder struct{ Key, Name string }

// Folders is where each kind of file goes, in the order the page lists them.
var Folders = []Folder{
	{"diffusion_models", "基模"}, {"loras", "LoRA"}, {"vae", "VAE"}, {"text_encoders", "文本编码器"},
	{"model_patches", "ControlNet"}, {"latent_upscale_models", "潜空间放大"}, {"upscale_models", "放大模型"},
	{"dials", "旋钮"},
}

func knownFolder(f string) bool {
	for _, x := range Folders {
		if x.Key == f {
			return true
		}
	}
	return false
}

// folderMap marshals Folders as one JSON object, in order.
type folderMap []Folder

func (m folderMap) MarshalJSON() ([]byte, error) {
	var b bytes.Buffer
	b.WriteByte('{')
	for i, f := range m {
		if i > 0 {
			b.WriteByte(',')
		}
		k, _ := json.Marshal(f.Key)
		v, _ := json.Marshal(f.Name)
		b.Write(k)
		b.WriteByte(':')
		b.Write(v)
	}
	b.WriteByte('}')
	return b.Bytes(), nil
}

var civitaiType = map[string]string{"lora": "loras", "locon": "loras", "dora": "loras", "checkpoint": "diffusion_models",
	"vae": "vae", "controlnet": "model_patches", "upscaler": "upscale_models"}

var (
	nameRE     = regexp.MustCompile(`^[\p{L}\p{N}_.+\-()\[\] ]{1,200}$`)
	upscaleRE  = regexp.MustCompile(`\d+x[_-]|x\d\b|esrgan|upscale`)
	hfPathRE   = regexp.MustCompile(`^/([^/]+/[^/]+)/(?:resolve|blob)/([^/]+)/(.+)$`)
	civDownRE  = regexp.MustCompile(`^/api/download/models/(\d+)`)
	civModelRE = regexp.MustCompile(`^/models/(\d+)`)
	cdStarRE   = regexp.MustCompile(`filename\*=UTF-8''([^;]+)`)
	cdPlainRE  = regexp.MustCompile(`filename="?([^";]+)"?`)
)

func fail(format string, a ...any) error { return apperr.User(format, a...) }

// GuessFolder guesses a file's folder from its path or name ("" = no idea).
func GuessFolder(path string) string {
	low := strings.ToLower(path)
	for _, f := range Folders {
		if strings.Contains(low, f.Key+"/") || strings.Contains(low, "/"+f.Key) {
			return f.Key
		}
	}
	name := low[strings.LastIndex(low, "/")+1:]
	switch {
	case strings.Contains(name, "lora"):
		return "loras"
	case strings.Contains(name, "controlnet"):
		return "model_patches"
	case strings.Contains(name, "latent_upscaler"):
		return "latent_upscale_models"
	case strings.Contains(name, "vae"):
		return "vae"
	}
	for _, k := range []string{"t5", "umt5", "qwen", "clip", "text_encoder", "gemma"} {
		if strings.Contains(name, k) {
			return "text_encoders"
		}
	}
	if upscaleRE.MatchString(name) {
		return "upscale_models"
	}
	return ""
}

// Task is one download, as the page shows it.
type Task struct {
	ID       string   `json:"id"`
	URL      string   `json:"url"`
	Name     string   `json:"name"`
	Folder   *string  `json:"folder"`
	Status   string   `json:"status"` // running | done | failed | cancelled
	Bytes    int64    `json:"bytes"`
	Total    int64    `json:"total"`
	Rate     float64  `json:"rate"`
	Error    string   `json:"error"`
	Started  float64  `json:"started"`
	Finished *float64 `json:"finished"`
}

type target struct {
	url, name, folder string
	rename            bool // name is what to save it as, whatever the site calls it
}

// Service runs the downloads (in the web process: they need no GPU).
type Service struct {
	Models string // the main model folder: downloads go here unless the page sends them to ComfyUI's
	// Comfy is the ComfyUI models folder read too ("" = none); ToComfy says the page sends downloads there.
	// The two folders have the same layout: only the root changes. nil = main folder only.
	Comfy   func() string
	ToComfy func() bool
	// Tokens: what 「设置 › 下载模型」 saved, else HF_TOKEN / CIVITAI_TOKEN from local.env. Saved returns
	// the page's (nil = none); Env holds local.env's.
	Saved        func() (hf, civitai string)
	HFToken      string
	CivitaiToken string
	HTTP         *http.Client // nil = a client with sensible timeouts

	mu      sync.Mutex
	tasks   map[string]*Task
	cancels map[string]context.CancelFunc
}

func (s *Service) client() *http.Client {
	if s.HTTP != nil {
		return s.HTTP
	}
	return &http.Client{Transport: &http.Transport{Proxy: http.ProxyFromEnvironment, ResponseHeaderTimeout: 30 * time.Second,
		TLSHandshakeTimeout: 30 * time.Second}}
}

// tokens are the ones in use: the page's, else local.env's.
func (s *Service) tokens() (hf, civitai string) {
	if s.Saved != nil {
		hf, civitai = s.Saved()
	}
	if hf == "" {
		hf = s.HFToken
	}
	if civitai == "" {
		civitai = s.CivitaiToken
	}
	return hf, civitai
}

// tokenFrom says where a site's token comes from: "page", "env" or "" (none).
func tokenFrom(saved, env string) string {
	switch {
	case saved != "":
		return "page"
	case env != "":
		return "env"
	}
	return ""
}

func (s *Service) token(host string) string {
	hf, civitai := s.tokens()
	switch {
	case strings.HasSuffix(host, "huggingface.co"):
		return hf
	case strings.HasSuffix(host, "civitai.com"):
		return civitai
	}
	return ""
}

func netError(err error) error {
	return fail("网络错误：%s", errName(err))
}

// errName is a short name for a network failure (the Python version showed the exception class).
func errName(err error) string {
	var ue *url.Error
	switch {
	case errors.Is(err, context.DeadlineExceeded) || os.IsTimeout(err):
		return "超时"
	case errors.Is(err, syscall.ECONNREFUSED):
		return "连接被拒绝"
	case errors.Is(err, io.ErrUnexpectedEOF):
		return "连接中途断了"
	case errors.As(err, &ue):
		return ue.Err.Error()
	}
	return err.Error()
}

func (s *Service) getJSON(ctx context.Context, u string) (int, map[string]any, error) {
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	req, _ := http.NewRequestWithContext(ctx, "GET", u, nil)
	resp, err := s.client().Do(req)
	if err != nil {
		return 0, nil, netError(err)
	}
	defer resp.Body.Close()
	var m map[string]any
	if resp.StatusCode == 200 {
		if err := json.NewDecoder(io.LimitReader(resp.Body, 16<<20)).Decode(&m); err != nil {
			return 0, nil, fail("Civitai 返回的内容看不懂")
		}
	}
	return resp.StatusCode, m, nil
}

// resolve turns a link as pasted into the URL to fetch, a file name (if known yet) and a folder guess.
func (s *Service) resolve(ctx context.Context, raw string) (target, error) {
	raw = strings.TrimSpace(raw)
	if strings.HasPrefix(raw, "hf://") {
		parts := strings.Split(strings.Trim(raw[5:], "/"), "/")
		if len(parts) < 3 {
			return target{}, fail("hf:// 链接要写成 hf://作者/仓库/文件路径")
		}
		repo, path := strings.Join(parts[:2], "/"), strings.Join(parts[2:], "/")
		return target{url: "https://huggingface.co/" + repo + "/resolve/main/" + path, name: parts[len(parts)-1],
			folder: GuessFolder(path)}, nil
	}
	u, err := url.Parse(raw)
	if err != nil {
		return target{}, fail("链接格式不对")
	}
	host := strings.ToLower(u.Hostname())
	if u.Scheme != "https" {
		return target{}, fail("只支持 https 链接")
	}
	switch host {
	case "huggingface.co", "www.huggingface.co":
		m := hfPathRE.FindStringSubmatch(u.EscapedPath())
		if m == nil {
			return target{}, fail("Hugging Face 链接要指向具体文件（…/blob/main/xxx.safetensors 或 …/resolve/main/…）")
		}
		repo, rev, path := m[1], m[2], m[3]
		name, _ := url.PathUnescape(path[strings.LastIndex(path, "/")+1:])
		return target{url: "https://huggingface.co/" + repo + "/resolve/" + rev + "/" + path, name: name, folder: GuessFolder(path)}, nil
	case "civitai.com", "www.civitai.com":
		version := ""
		if m := civDownRE.FindStringSubmatch(u.Path); m != nil {
			version = m[1]
		} else if v := u.Query()["modelVersionId"]; len(v) > 0 {
			version = v[0]
		}
		var info map[string]any
		if version == "" {
			m := civModelRE.FindStringSubmatch(u.Path)
			if m == nil {
				return target{}, fail("Civitai 链接要是模型页（civitai.com/models/…）或下载链接")
			}
			code, body, err := s.getJSON(ctx, "https://civitai.com/api/v1/models/"+m[1])
			if err != nil {
				return target{}, err
			}
			if code != 200 {
				return target{}, fail("Civitai 找不到这个模型（HTTP %d）", code)
			}
			info = body
			versions, _ := info["modelVersions"].([]any)
			if len(versions) == 0 {
				return target{}, fail("这个 Civitai 模型没有可下载的版本")
			}
			v0, _ := versions[0].(map[string]any)
			version = jsonID(v0["id"])
		} else {
			code, body, err := s.getJSON(ctx, "https://civitai.com/api/v1/model-versions/"+version)
			if err != nil {
				return target{}, err
			}
			if code == 200 {
				info, _ = body["model"].(map[string]any)
			}
		}
		typ, _ := info["type"].(string)
		return target{url: "https://civitai.com/api/download/models/" + version, folder: civitaiType[strings.ToLower(typ)]}, nil
	}
	return target{}, fail("只支持 Hugging Face（huggingface.co 或 hf://）和 Civitai 的链接")
}

func jsonID(v any) string {
	switch x := v.(type) {
	case float64:
		return fmt.Sprintf("%d", int64(x))
	case string:
		return x
	}
	return fmt.Sprint(v)
}

func filename(resp *http.Response, fallback string) string {
	cd := resp.Header.Get("Content-Disposition")
	var name string
	if m := cdStarRE.FindStringSubmatch(cd); m != nil {
		name, _ = url.PathUnescape(m[1])
	} else if m := cdPlainRE.FindStringSubmatch(cd); m != nil {
		name, _ = url.PathUnescape(m[1])
	} else if fallback != "" {
		name = fallback
	} else {
		p := resp.Request.URL.Path
		name, _ = url.PathUnescape(p[strings.LastIndex(p, "/")+1:])
	}
	return strings.ReplaceAll(strings.TrimSpace(name), "/", "_")
}

func now() float64 { return float64(time.Now().UnixNano()) / 1e9 }

func newID() string {
	b := make([]byte, 5)
	rand.Read(b)
	return hex.EncodeToString(b)
}

// Start checks a link and starts fetching it; folder "" = guess.
func (s *Service) Start(ctx context.Context, link, folder string) (Task, error) {
	return s.StartAs(ctx, link, folder, "")
}

// StartAs is Start saving the file as name ("" = the name the site gives): the 体检 page renames files whose
// own name says nothing (TaoMate-RefVSR's adapter.safetensors).
func (s *Service) StartAs(ctx context.Context, link, folder, name string) (Task, error) {
	if folder != "" && !knownFolder(folder) {
		return Task{}, fail("未知的文件夹")
	}
	tg, err := s.resolve(ctx, link)
	if err != nil {
		return Task{}, err
	}
	if name != "" {
		tg.name, tg.rename = name, true
	}
	t := &Task{ID: newID(), URL: strings.TrimSpace(link), Name: tg.name, Status: "running", Started: now()}
	if folder != "" {
		t.Folder = &folder
	} else if tg.folder != "" {
		f := tg.folder
		t.Folder = &f
	}
	runCtx, cancel := context.WithCancel(context.Background())
	s.mu.Lock()
	if s.tasks == nil {
		s.tasks, s.cancels = map[string]*Task{}, map[string]context.CancelFunc{}
	}
	s.tasks[t.ID], s.cancels[t.ID] = t, cancel
	out := *t
	s.mu.Unlock()
	go s.fetch(runCtx, t, tg, folder)
	return out, nil
}

func (s *Service) update(fn func()) {
	s.mu.Lock()
	defer s.mu.Unlock()
	fn()
}

func (s *Service) fetch(ctx context.Context, t *Task, tg target, chosen string) {
	part := ""
	err := s.download(ctx, t, tg, chosen, &part)
	if part != "" {
		os.Remove(part)
	}
	s.update(func() {
		fin := now()
		t.Finished, t.Rate = &fin, 0
		switch {
		case err == nil:
			t.Status = "done"
		case ctx.Err() != nil:
			t.Status = "cancelled"
		default:
			t.Status = "failed"
			if _, ok := apperr.As(err); ok {
				t.Error = apperr.Message(err)
			} else {
				t.Error = netError(err).Error()
			}
		}
		delete(s.cancels, t.ID)
	})
}

func (s *Service) download(ctx context.Context, t *Task, tg target, chosen string, part *string) error {
	req, _ := http.NewRequestWithContext(ctx, "GET", tg.url, nil)
	req.Header.Set("User-Agent", "tela-workbench")
	u, _ := url.Parse(tg.url)
	host := u.Hostname()
	tok := s.token(host)
	if tok != "" {
		req.Header.Set("Authorization", "Bearer "+tok)
	}
	resp, err := s.client().Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	switch {
	case resp.StatusCode == 401 || resp.StatusCode == 403:
		site := "Civitai"
		if strings.Contains(host, "huggingface") {
			site = "Hugging Face"
		}
		if tok != "" {
			return fail("%s 拒绝下载（HTTP %d）：已经带了 token，检查它有没有读取权限、有没有在模型页上同意许可", site, resp.StatusCode)
		}
		return fail("%s 拒绝下载（HTTP %d）：这个模型要先在网页上同意许可或登录，然后在下面填上 %s 的 token", site, resp.StatusCode, site)
	case resp.StatusCode == 404:
		return fail("文件不存在（HTTP 404），检查链接")
	case resp.StatusCode != 200:
		return fail("下载失败（HTTP %d）", resp.StatusCode)
	}
	name := filename(resp, tg.name)
	if tg.rename {
		name = tg.name
	}
	low := strings.ToLower(name)
	if !(strings.HasSuffix(low, ".safetensors") || strings.HasSuffix(low, ".pth")) || !nameRE.MatchString(name) {
		return fail("「%s」不是模型文件，只接受 .safetensors 和 .pth", name)
	}
	folder := chosen
	if folder == "" {
		folder = tg.folder
	}
	if folder == "" {
		folder = GuessFolder(name)
	}
	if !knownFolder(folder) {
		return fail("看不出「%s」该放哪个文件夹，在下载框旁边选一个再试", name)
	}
	dest := filepath.Join(s.Root(), folder, name)
	s.update(func() { t.Name, t.Folder = name, &folder })
	for _, root := range s.roots() {
		if _, err := os.Lstat(filepath.Join(root, folder, name)); err == nil {
			return fail("%s/%s 已经有了", folder, name)
		}
	}
	total := resp.ContentLength
	if total < 0 {
		total = 0
	}
	s.update(func() { t.Total = total })
	if err := os.MkdirAll(filepath.Dir(dest), 0o755); err != nil {
		return err
	}
	if free := osutil.FreeBytes(filepath.Dir(dest)); total > 0 && free >= 0 {
		if total+(1<<30) > free {
			return fail("磁盘空间不够：要 %.1f GB，只剩 %.1f GB", float64(total)/(1<<30), float64(free)/(1<<30))
		}
	}
	*part = dest + ".part"
	f, err := os.OpenFile(*part, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o644)
	if err != nil {
		return err
	}
	buf := make([]byte, 1<<20)
	t0, done0, done := time.Now(), int64(0), int64(0)
	for {
		// a stalled connection (no byte for 2 minutes) is given up, like the old read timeout
		timer := time.AfterFunc(120*time.Second, func() { resp.Body.Close() })
		n, rerr := resp.Body.Read(buf)
		timer.Stop()
		if n > 0 {
			if _, err := f.Write(buf[:n]); err != nil {
				f.Close()
				return err
			}
			done += int64(n)
			s.update(func() {
				t.Bytes = done
				if el := time.Since(t0); el >= 2*time.Second {
					t.Rate = float64(done-done0) / el.Seconds()
					t0, done0 = time.Now(), done
				}
			})
		}
		if rerr == io.EOF {
			break
		}
		if rerr != nil {
			f.Close()
			if ctx.Err() != nil {
				return ctx.Err()
			}
			return rerr
		}
	}
	if err := f.Close(); err != nil {
		return err
	}
	if total > 0 && done != total {
		return fail("下载不完整，连接中途断了，再试一次")
	}
	if err := os.Rename(*part, dest); err != nil {
		return err
	}
	*part = ""
	return nil
}

// Cancel stops a running download, or takes a finished one off the list.
func (s *Service) Cancel(id string) (Task, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	t, ok := s.tasks[id]
	if !ok {
		return Task{}, fail("没有这个下载")
	}
	if cancel, running := s.cancels[id]; running {
		cancel()
	} else {
		delete(s.tasks, id)
	}
	return *t, nil
}

func (s *Service) comfy() string {
	if s.Comfy == nil {
		return ""
	}
	return s.Comfy()
}

// Root is the model folder new downloads go to: the ComfyUI one when the page chose it (and there is one),
// else the main folder.
func (s *Service) Root() string {
	if c := s.comfy(); c != "" && s.ToComfy != nil && s.ToComfy() {
		return c
	}
	return s.Models
}

// roots are both folders, to see whether a file is there already.
func (s *Service) roots() []string {
	if c := s.comfy(); c != "" {
		return []string{s.Models, c}
	}
	return []string{s.Models}
}

// Listing is every download, newest first, with where they go.
func (s *Service) Listing() map[string]any {
	s.mu.Lock()
	items := make([]Task, 0, len(s.tasks))
	for _, t := range s.tasks {
		items = append(items, *t)
	}
	s.mu.Unlock()
	sort.Slice(items, func(i, j int) bool { return items[i].Started > items[j].Started })
	var savedHF, savedCivitai string
	if s.Saved != nil {
		savedHF, savedCivitai = s.Saved()
	}
	return map[string]any{"folders": folderMap(Folders),
		"hf_token": tokenFrom(savedHF, s.HFToken), "civitai_token": tokenFrom(savedCivitai, s.CivitaiToken),
		"root": s.Root(), "main": s.Models, "comfy": s.comfy(), "to_comfy": s.Root() != s.Models, "items": items}
}
