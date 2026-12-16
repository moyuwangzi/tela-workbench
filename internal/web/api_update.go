package web

import (
	"context"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"sync"
	"time"

	"github.com/moyuwangzi/tela-workbench/internal/checkup"
	"github.com/moyuwangzi/tela-workbench/internal/daemon"
	"github.com/moyuwangzi/tela-workbench/internal/osutil"
	"github.com/moyuwangzi/tela-workbench/internal/update"
)

const keyUpdate = "update"

// updateSaved is what the last check found (kept in the database: a restart does not check again at once).
type updateSaved struct {
	Off     bool            `json:"off"` // the user turned the daily check off
	Checked float64         `json:"checked"`
	Release *update.Release `json:"release"`
	Error   string          `json:"error"`
	Tela    *update.Release `json:"tela"` // tela's latest release (sfumato-ai/tela)
}

// updateState is the install running in the background.
type updateState struct {
	sync.Mutex
	jobs       checkup.Jobs
	installed  string // the version put in place
	restarting bool
}

func (s *Server) userAgent() string { return "tela-workbench/" + s.Version }

func (s *Server) updateSaved() updateSaved {
	var st updateSaved
	s.DB.GetSetting(keyUpdate, &st)
	return st
}

// checkRelease asks GitHub for the latest release and keeps the answer.
func (s *Server) checkRelease(ctx context.Context) updateSaved {
	if s.Cfg.UpdateAPI != "" {
		update.API = s.Cfg.UpdateAPI
	}
	ctx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	client := &http.Client{Timeout: 20 * time.Second}
	rel, err := update.Latest(ctx, client, s.userAgent())
	telaRel, telaErr := update.LatestOf(ctx, client, s.userAgent(), telaRepo)
	var st updateSaved
	s.DB.UpdateSetting(keyUpdate, &st, func(bool) error {
		st.Checked = float64(time.Now().Unix())
		st.Error = ""
		if err != nil {
			st.Error = err.Error()
		} else {
			st.Release = rel
		}
		if telaErr == nil {
			st.Tela = telaRel
		}
		return nil
	})
	return st
}

func (s *Server) updateView(st updateSaved) map[string]any {
	s.update.Lock()
	installed, restarting := s.update.installed, s.update.restarting
	s.update.Unlock()
	out := map[string]any{"current": s.Version, "release": st.Release, "checked": st.Checked, "error": st.Error,
		"auto": s.Cfg.UpdateCheck && !st.Off, "auto_allowed": s.Cfg.UpdateCheck, "newer": false, "problem": "",
		"job": nil, "installed": installed, "restarting": restarting}
	if _, ok := update.ParseVersion(s.Version); !ok {
		out["source_build"] = true
	}
	if st.Release != nil && update.Newer(st.Release.Tag, s.Version) {
		out["newer"] = true
		out["problem"] = update.Problem(st.Release, s.Version, s.Exe)
	}
	for _, j := range s.update.jobs.States() {
		out["job"] = j
	}
	out["tela"] = s.telaView(st.Tela)
	return out
}

// updateInfo: GET /api/update — what runs, the latest release known. ?check=1 asks GitHub now; without it,
// GitHub is asked when the daily check is on and the last answer is older than a day.
func (s *Server) updateInfo(r *http.Request) (any, error) {
	st := s.updateSaved()
	age := time.Since(time.Unix(int64(st.Checked), 0))
	switch {
	case r.URL.Query().Get("check") == "1" && age > 10*time.Second:
		s.forgetTela() // tela may have been updated by hand since
		st = s.checkRelease(r.Context())
	case r.URL.Query().Get("check") != "1" && s.Cfg.UpdateCheck && !st.Off && age > 24*time.Hour:
		st = s.checkRelease(r.Context())
	}
	return s.updateView(st), nil
}

type updateReq struct {
	Action string `json:"action"` // install | auto
	On     bool   `json:"on"`
}

func (s *Server) updateAction(r *http.Request) (any, error) {
	var req updateReq
	if err := decode(r, &req); err != nil {
		return nil, err
	}
	switch req.Action {
	case "auto":
		var st updateSaved
		if err := s.DB.UpdateSetting(keyUpdate, &st, func(bool) error { st.Off = !req.On; return nil }); err != nil {
			return nil, err
		}
		return s.updateView(st), nil
	case "install":
		return s.installUpdate()
	}
	return nil, invalid("action 只能是 install / auto")
}

func (s *Server) installUpdate() (any, error) {
	st := s.updateSaved()
	if st.Release == nil || !update.Newer(st.Release.Tag, s.Version) {
		return nil, invalid("已经是最新版本")
	}
	if why := update.Problem(st.Release, s.Version, s.Exe); why != "" {
		return nil, invalid("%s", why)
	}
	if n, err := s.DB.CountActive(); err != nil {
		return nil, err
	} else if n > 0 {
		return nil, invalid("还有 %d 个任务在排队或渲染：等它们做完再更新", n)
	}
	rel := st.Release
	s.update.jobs.Start("update", func(progress func(int64, int64)) error {
		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Minute)
		defer cancel()
		if err := update.Install(ctx, &http.Client{Timeout: 15 * time.Minute}, rel, s.Exe, s.userAgent(), progress); err != nil {
			return err
		}
		s.Log.Printf("update: %s installed in place of %s (previous kept as %s.old)", rel.Tag, s.Version, s.Exe)
		s.update.Lock()
		s.update.installed = rel.Tag
		s.update.Unlock()
		if s.restartAll("update.log") {
			s.update.Lock()
			s.update.restarting = true
			s.update.Unlock()
		}
		return nil
	})
	return s.updateView(st), nil
}

// restartAll restarts the page and the runner (after an update: with the new program; after the works
// folder moved: reading the new one), when they were started in the background (the double click,
// workbench start). false: this page was run by hand, the person restarts it.
func (s *Server) restartAll(logName string) bool {
	if daemon.New(s.Cfg.Root, s.Cfg.Var, "web").PID() != os.Getpid() {
		return false
	}
	logf, err := os.OpenFile(filepath.Join(s.Cfg.Var, logName), os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o644)
	if err != nil {
		s.Log.Printf("restart: %v", err)
		return false
	}
	defer logf.Close()
	cmd := exec.Command(s.Exe, "--root", s.Cfg.Root, "restart")
	cmd.Stdout, cmd.Stderr, cmd.Dir = logf, logf, s.Cfg.Root
	osutil.Detach(cmd) // it outlives this process, which it stops
	if err := cmd.Start(); err != nil {
		s.Log.Printf("restart: %v", err)
		return false
	}
	go cmd.Wait()
	return true
}
