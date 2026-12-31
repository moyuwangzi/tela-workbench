// Package web is the HTTP API and the page. It never renders anything itself: jobs go into the database
// and the runner process picks them up; engine control goes to the runner over its socket.
//
// All browser URLs are relative so the page also works behind a path proxy such as
// https://jupyter.example.org/user/<you>/proxy/<port>/ (set WORKBENCH_PUBLIC_URL).
package web

import (
	"bytes"
	"compress/gzip"
	"context"
	"encoding/json"
	"errors"
	"html"
	"io"
	"io/fs"
	"log"
	"net/http"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"runtime/debug"
	"strings"

	"github.com/moyuwangzi/tela-workbench/internal/apperr"
	"github.com/moyuwangzi/tela-workbench/internal/checkup"
	"github.com/moyuwangzi/tela-workbench/internal/config"
	"github.com/moyuwangzi/tela-workbench/internal/director"
	"github.com/moyuwangzi/tela-workbench/internal/downloads"
	"github.com/moyuwangzi/tela-workbench/internal/engine"
	"github.com/moyuwangzi/tela-workbench/internal/jobs"
	"github.com/moyuwangzi/tela-workbench/internal/library"
	"github.com/moyuwangzi/tela-workbench/internal/llm"
	"github.com/moyuwangzi/tela-workbench/internal/media"
	"github.com/moyuwangzi/tela-workbench/internal/prompts"
	"github.com/moyuwangzi/tela-workbench/internal/recipes"
	"github.com/moyuwangzi/tela-workbench/internal/refs"
	"github.com/moyuwangzi/tela-workbench/internal/settings"
	"github.com/moyuwangzi/tela-workbench/internal/sharing"
	"github.com/moyuwangzi/tela-workbench/internal/store"
	"github.com/moyuwangzi/tela-workbench/internal/tela"
	"github.com/moyuwangzi/tela-workbench/internal/uploads"
	"github.com/moyuwangzi/tela-workbench/internal/webui"
)

// Runner is the web side's view of the runner process.
type Runner interface {
	// State is what the runner is doing with the engine right now (action "" = nothing).
	State(ctx context.Context) (action, message string)
	// Engine starts, stops, restarts or frees the engine.
	Engine(ctx context.Context, action string) error
}

// Server holds everything the handlers use.
type Server struct {
	Cfg       *config.Config
	DB        *store.DB
	Media     *media.Tools
	Rules     engine.Rules
	Settings  settings.Store
	Planner   recipes.Planner
	Uploads   uploads.Service
	Library   library.Service
	Director  director.Service
	Jobs      *jobs.Service
	Tela      *tela.Client
	Runner    Runner
	LLM       *llm.Client
	Prompts   *prompts.Writer
	Tasks     *Tasks
	Downloads *downloads.Service
	Sharing   *sharing.Service
	Checkup   *checkup.Checker
	Version   string // the binary's version (set by main)
	Exe       string // the program file, replaced by an update (set by main; "" = cannot update)
	Log       *log.Logger
	UI        fs.FS // the web page: embedded, or Cfg.Frontend on disk
	stop      context.CancelFunc
	checkup   checkupCache
	update    updateState
	telaVer   telaVersion
	outMove   outputsMove
}

// New wires the services of one install.
func New(cfg *config.Config, db *store.DB, runner Runner) *Server {
	tools := &media.Tools{Dir: cfg.FFmpegDir, Managed: cfg.FFmpegManaged(), SIF: cfg.SIF, ContainerOK: cfg.ContainerOK,
		Binds: cfg.ContainerBinds}
	set := settings.Store{DB: db}
	cfg.UseOutputs(set.OutputsDir())
	cfg.ComfySetting = set.ComfyDirFunc()
	rules := engine.Rules{Models: cfg.ModelDirs(), Settings: set}
	dl := &downloads.Service{Models: cfg.Models, Comfy: rules.Models.Comfy, ToComfy: set.DownloadToComfy,
		Saved:   func() (string, string) { return set.HFToken(), set.CivitaiToken() },
		HFToken: cfg.HFToken, CivitaiToken: cfg.CivitaiToken}
	roots := refs.Roots{Uploads: cfg.Uploads, Outputs: cfg.Outputs, Derived: cfg.Derived}
	planner := recipes.Planner{Rules: rules, Media: tools, Refs: roots}
	var kick func()
	if k, ok := runner.(interface{ Kick() }); ok {
		kick = k.Kick
	}
	ai := &llm.Client{Cfg: cfg, Settings: set}
	ctx, stop := context.WithCancel(context.Background())
	ui := webui.FS()
	if cfg.Frontend != "" {
		ui = os.DirFS(cfg.Frontend)
	}
	up := uploads.Service{Dir: cfg.Uploads, DB: db, Media: tools}
	films := director.Service{DB: db, Refs: roots}
	jobsSvc := &jobs.Service{DB: db, Media: tools, Planner: planner, Outputs: cfg.Outputs, Derived: cfg.Derived, Kick: kick}
	return &Server{
		Checkup: &checkup.Checker{Cfg: cfg, Rules: rules, Tools: tools, LLMStatus: ai.Status, DownloadDir: dl.Root},
		Sharing: &sharing.Service{DB: db, Refs: roots, Tmp: cfg.Tmp, Director: films, Uploads: up, Jobs: jobsSvc},
		LLM:     ai, Tasks: NewTasks(ctx), stop: stop,
		Downloads: dl,
		Prompts:   &prompts.Writer{LLM: ai, Planner: planner, Guides: cfg.Guides, Derived: cfg.Derived, Library: db.GetLibrary, Directing: true},
		Cfg:       cfg, DB: db, Media: tools, Rules: rules, Settings: set,
		Planner:  planner,
		Jobs:     jobsSvc,
		Uploads:  up,
		Library:  library.Service{DB: db, Refs: roots},
		Director: films,
		Tela:     &tela.Client{URL: cfg.TelaURL, Key: cfg.TelaAPIKey},
		Runner:   runner,
		Log:      log.New(os.Stderr, "web ", log.LstdFlags),
		UI:       ui,
	}
}

// Close stops the background tasks (the AI requests still running).
func (s *Server) Close() { s.stop() }

// Handler is the whole site.
func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()
	s.routes(mux)
	return s.recoverer(s.checkHost(s.sameOrigin(s.holdWrites(mux))))
}

// sameOrigin refuses state-changing requests (POST, PUT, DELETE) that a browser sends from another site:
// the body is read as JSON whatever its Content-Type, so a page elsewhere could otherwise post a "simple"
// text/plain request to 127.0.0.1 (start downloads, delete takes). Pages opened through
// WORKBENCH_PUBLIC_URL are same-origin to the browser; that origin is trusted for older browsers too.
func (s *Server) sameOrigin(next http.Handler) http.Handler {
	cop := http.NewCrossOriginProtection()
	if u, err := url.Parse(s.Cfg.PublicURL); err == nil && u.Scheme != "" && u.Host != "" {
		cop.AddTrustedOrigin(u.Scheme + "://" + u.Host)
	}
	cop.SetDenyHandler(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, http.StatusForbidden, map[string]string{"detail": "拒绝了来自其他网站的请求"})
	}))
	return cop.Handler(next)
}

// checkHost blocks DNS rebinding from random web pages. A proxy such as jupyter-server-proxy forwards the
// browser's Host unchanged, so WORKBENCH_PUBLIC_URL's host is allowed too.
func (s *Server) checkHost(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		host := r.Host
		if i := strings.LastIndexByte(host, ':'); i >= 0 {
			host = host[:i]
		}
		host = strings.Trim(host, "[]")
		if !s.Cfg.AllowedHosts[host] {
			hostRefused(w, r, host)
			return
		}
		next.ServeHTTP(w, r)
	})
}

// hostRefused says how to let a proxy's address in: a page for someone opening it in a browser (the
// address bar is the URL to write down), JSON for anything else. The host is the request's own header, so
// it is escaped; nothing about this install (paths, settings) is shown to a host that is not allowed.
func hostRefused(w http.ResponseWriter, r *http.Request, host string) {
	if r.Method != http.MethodGet || !strings.Contains(r.Header.Get("Accept"), "text/html") {
		writeJSON(w, http.StatusForbidden, map[string]string{"detail": "工作台不接受通过 " + host +
			" 打开：在 local.env 里写上 WORKBENCH_PUBLIC_URL=浏览器里的地址，再重启工作台（workbench restart）"})
		return
	}
	h := html.EscapeString(host)
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(http.StatusForbidden)
	io.WriteString(w, strings.NewReplacer("{host}", h).Replace(hostRefusedPage))
}

const hostRefusedPage = `<!doctype html>
<html><head><meta charset="utf-8"><meta name="viewport" content="width=device-width">
<title>Tela 工作台：还不认这个地址</title>
<style>body{font:15px/1.6 system-ui,sans-serif;max-width:720px;margin:48px auto;padding:0 20px;color:#ddd;background:#18171c}
code,pre{font-family:ui-monospace,monospace;background:#26252c;border-radius:6px}code{padding:1px 5px}
pre{padding:12px 14px;white-space:pre-wrap;word-break:break-all}h1{font-size:20px}h2{font-size:16px;margin-top:32px}.dim{color:#999}</style></head>
<body>
<h1>工作台还不认 <code>{host}</code> 这个地址</h1>
<p>为了安全，工作台默认只接受 <code>127.0.0.1</code> 和 <code>localhost</code>。通过代理（比如 Jupyter 的 proxy）打开时，要先告诉它代理的地址：</p>
<p>1. 在工作台的数据文件夹里（默认 <code>~/TelaWorkbench</code>）打开或新建 <code>local.env</code>，加上这一行：</p>
<pre class="line">WORKBENCH_PUBLIC_URL=（浏览器地址栏里的地址）</pre>
<p>2. 重启工作台：在放 workbench 程序的文件夹里运行 <code>workbench restart</code>（Windows 是 <code>workbench.exe restart</code>），然后刷新这个页面。</p>
<h2>This address is not allowed yet</h2>
<p class="dim">For safety the workbench only accepts <code>127.0.0.1</code> and <code>localhost</code>. To open it through a proxy, add the line above to <code>local.env</code> in its data folder (<code>~/TelaWorkbench</code> by default), run <code>workbench restart</code>, then reload this page.</p>
<script>
// the address bar is exactly the URL to write down (the proxy's path included)
var u = location.href.split("#")[0].split("?")[0];
if (u.slice(-1) !== "/") u = u.replace(/[^\/]*$/, "");
document.querySelectorAll(".line").forEach(function (e) { e.textContent = "WORKBENCH_PUBLIC_URL=" + u; });
</script>
</body></html>
`

func (s *Server) recoverer(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		defer func() {
			if v := recover(); v != nil {
				if v == http.ErrAbortHandler {
					panic(v)
				}
				s.Log.Printf("panic in %s %s: %v\n%s", r.Method, r.URL.Path, v, debug.Stack())
				writeJSON(w, http.StatusInternalServerError, map[string]string{"detail": "Internal Server Error"})
			}
		}()
		next.ServeHTTP(w, r)
	})
}

// ------------------------------------------------------------------ responses

func writeJSON(w http.ResponseWriter, status int, v any) {
	b, err := json.Marshal(v)
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	w.Write(b)
}

// writeGzipJSON compresses big answers that are polled through a proxy (only JSON: gzip on video files
// would break seeking).
func writeGzipJSON(w http.ResponseWriter, r *http.Request, v any) {
	b, err := json.Marshal(v)
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	if strings.Contains(r.Header.Get("Accept-Encoding"), "gzip") && len(b) > 2048 {
		var buf bytes.Buffer
		zw, _ := gzip.NewWriterLevel(&buf, 5)
		zw.Write(b)
		zw.Close()
		w.Header().Set("Content-Encoding", "gzip")
		w.Header().Set("Vary", "Accept-Encoding")
		b = buf.Bytes()
	}
	w.Write(b)
}

// fail answers an error as {"detail": message}: the user's mistakes with their status, anything else 500.
func (s *Server) fail(w http.ResponseWriter, r *http.Request, err error) {
	if e, ok := apperr.As(err); ok {
		writeJSON(w, e.Status, map[string]string{"detail": e.Msg})
		return
	}
	var te *tela.Error
	if errors.As(err, &te) {
		writeJSON(w, http.StatusBadGateway, map[string]string{"detail": te.Msg})
		return
	}
	s.Log.Printf("%s %s: %v", r.Method, r.URL.Path, err)
	writeJSON(w, http.StatusInternalServerError, map[string]string{"detail": err.Error()})
}

// api adapts a handler that returns its answer (or an error) to http.HandlerFunc.
func (s *Server) api(h func(r *http.Request) (any, error)) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		v, err := h(r)
		if err != nil {
			s.fail(w, r, err)
			return
		}
		writeJSON(w, http.StatusOK, v)
	}
}

// invalid is a request that does not match what an endpoint takes (FastAPI's 422).
func invalid(format string, a ...any) error {
	return apperr.Wrap(nil, http.StatusUnprocessableEntity, format, a...)
}

// decode reads a JSON body (at most 32 MB) into v.
func decode(r *http.Request, v any) error {
	body, err := io.ReadAll(io.LimitReader(r.Body, 32<<20))
	if err != nil {
		return err
	}
	if len(bytes.TrimSpace(body)) == 0 {
		return invalid("请求内容是空的")
	}
	if err := json.Unmarshal(body, v); err != nil {
		return invalid("请求内容格式不对：%v", err)
	}
	return nil
}

// ------------------------------------------------------------------ files

// serveDir serves the files of one folder (never a listing, never outside it). Range requests work, so
// videos can be seeked.
func serveDir(dir string, noCache bool) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		name := r.PathValue("path")
		clean := path.Clean("/" + name)
		p := filepath.Join(dir, filepath.FromSlash(clean))
		st, err := os.Stat(p)
		if err != nil || st.IsDir() || clean == "/" || strings.Contains(name, "\x00") {
			writeJSON(w, http.StatusNotFound, map[string]string{"detail": "Not Found"})
			return
		}
		if noCache {
			w.Header().Set("Cache-Control", "no-cache")
		}
		http.ServeFile(w, r, p)
	}
}

func (s *Server) index(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path != "/" {
		writeJSON(w, http.StatusNotFound, map[string]string{"detail": "Not Found"})
		return
	}
	if _, err := fs.Stat(s.UI, "index.html"); err != nil {
		http.Error(w, "网页还没有构建：运行 make frontend，再 make build", http.StatusServiceUnavailable)
		return
	}
	w.Header().Set("Cache-Control", "no-cache")
	http.ServeFileFS(w, r, s.UI, "index.html")
}

// static serves the page's own files. The built app keeps them under static/ (hashed names under
// static/assets/ never change, so they are cached for good); a page folder without that level (the old
// plain-JS frontend, used to compare the two versions) is served from its top.
func (s *Server) static(w http.ResponseWriter, r *http.Request) {
	name := path.Clean("/" + r.PathValue("path"))[1:]
	if name == "" || name == "." || strings.Contains(name, "\x00") {
		writeJSON(w, http.StatusNotFound, map[string]string{"detail": "Not Found"})
		return
	}
	for _, p := range []string{"static/" + name, name} {
		if st, err := fs.Stat(s.UI, p); err == nil && !st.IsDir() {
			if strings.HasPrefix(p, "static/assets/") {
				w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
			} else {
				w.Header().Set("Cache-Control", "no-cache")
			}
			http.ServeFileFS(w, r, s.UI, p)
			return
		}
	}
	writeJSON(w, http.StatusNotFound, map[string]string{"detail": "Not Found"})
}

// NoRunner stands in while the runner process is not reachable: no engine action, and control refused.
type NoRunner struct{}

// State reports no action.
func (NoRunner) State(context.Context) (string, string) { return "", "" }

// Engine refuses: only the runner manages tela serve.
func (NoRunner) Engine(context.Context, string) error {
	return apperr.Conflict("后台任务进程没有运行：重新打开 Tela 片场，或运行 workbench start")
}
