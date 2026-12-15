package runner

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"os"
	"time"

	"github.com/moyuwangzi/tela-workbench/internal/apperr"
)

// The control socket (var/runner.sock) is how the web process talks to the runner:
//
//	GET  /state   {"action": "start"|"stop"|"", "message": "…"}
//	POST /engine  {"action": "start"|"stop"|"restart"|"free"} → {"ok": true} or {"detail": "…"}
//	POST /kick    a job was submitted: look at the queue now

// ServeControl answers the control socket until ctx ends.
func (r *Runner) ServeControl(ctx context.Context, path string) error {
	os.Remove(path) // a socket left by a runner that was killed
	ln, err := net.Listen("unix", path)
	if err != nil {
		return err
	}
	os.Chmod(path, 0o600)
	mux := http.NewServeMux()
	mux.HandleFunc("GET /state", func(w http.ResponseWriter, _ *http.Request) {
		action, message := r.State()
		writeJSON(w, 200, map[string]string{"action": action, "message": message})
	})
	mux.HandleFunc("POST /kick", func(w http.ResponseWriter, _ *http.Request) {
		r.Kick()
		writeJSON(w, 200, map[string]bool{"ok": true})
	})
	mux.HandleFunc("POST /engine", func(w http.ResponseWriter, req *http.Request) {
		var body struct {
			Action string `json:"action"`
		}
		json.NewDecoder(req.Body).Decode(&body)
		if err := r.Engine(req.Context(), body.Action); err != nil {
			status, msg := http.StatusBadGateway, err.Error()
			if e, ok := apperr.As(err); ok {
				status, msg = e.Status, e.Msg
			}
			writeJSON(w, status, map[string]string{"detail": msg})
			return
		}
		writeJSON(w, 200, map[string]bool{"ok": true})
	})
	srv := &http.Server{Handler: mux, ReadHeaderTimeout: 10 * time.Second}
	go func() {
		<-ctx.Done()
		srv.Close()
		os.Remove(path)
	}()
	if err := srv.Serve(ln); err != nil && !errors.Is(err, http.ErrServerClosed) {
		return err
	}
	return nil
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	json.NewEncoder(w).Encode(v)
}

// Client is the web process's side of the control socket.
type Client struct {
	Path string
	http *http.Client
}

// NewClient talks to the runner at a socket path.
func NewClient(path string) *Client {
	return &Client{Path: path, http: &http.Client{Transport: &http.Transport{
		DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
			var d net.Dialer
			return d.DialContext(ctx, "unix", path)
		},
	}}}
}

func (c *Client) call(ctx context.Context, method, path string, body any, out any) error {
	var rd io.Reader
	if body != nil {
		b, _ := json.Marshal(body)
		rd = bytes.NewReader(b)
	}
	req, err := http.NewRequestWithContext(ctx, method, "http://runner"+path, rd)
	if err != nil {
		return err
	}
	resp, err := c.http.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		var e struct {
			Detail string `json:"detail"`
		}
		json.NewDecoder(resp.Body).Decode(&e)
		return apperr.Wrap(nil, resp.StatusCode, "%s", e.Detail)
	}
	if out != nil {
		return json.NewDecoder(resp.Body).Decode(out)
	}
	return nil
}

// State asks what the runner is doing with the engine ("" when it cannot be reached).
func (c *Client) State(ctx context.Context) (string, string) {
	ctx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	var s struct{ Action, Message string }
	if c.call(ctx, "GET", "/state", nil, &s) != nil {
		return "", ""
	}
	return s.Action, s.Message
}

// Engine asks the runner to start, stop, restart or free the engine.
func (c *Client) Engine(ctx context.Context, action string) error {
	err := c.call(ctx, "POST", "/engine", map[string]string{"action": action}, nil)
	var ne *net.OpError
	if errors.As(err, &ne) {
		return apperr.Conflict("后台任务进程没有运行：重新打开 Tela 片场，或运行 workbench start")
	}
	return err
}

// Kick tells the runner to look at the queue now (it looks every second anyway).
func (c *Client) Kick() {
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	c.call(ctx, "POST", "/kick", nil, nil)
}
