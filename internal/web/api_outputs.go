package web

import (
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"sync"

	"github.com/moyuwangzi/tela-workbench/internal/model"
	"github.com/moyuwangzi/tela-workbench/internal/osutil"
	"github.com/moyuwangzi/tela-workbench/internal/relocate"
)

// 「设置 › 作品文件夹」: where finished works are kept. Changing it moves (or links) every work there, then
// restarts both processes, which read the folder at start-up. While that runs every request that would
// change something is refused (holdWrites), so nothing writes to the old folder meanwhile.

// outputsMove is the one move that may run.
type outputsMove struct {
	mu      sync.Mutex
	plan    *relocate.Plan
	mode    relocate.Mode
	prog    relocate.Progress
	phase   string // moving, restarting, restart_needed (started by hand: restart it), failed, done
	err     string
	left    int
	held    bool // refuse changes: from the start until the restart (also after one that needs a person)
	running bool
}

func (m *outputsMove) view() map[string]any {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.plan == nil {
		return nil
	}
	return map[string]any{"phase": m.phase, "mode": m.mode, "to": m.plan.To, "error": m.err, "left": m.left,
		"files": m.plan.Files, "bytes": m.plan.Bytes, "files_done": m.prog.Files.Load(), "bytes_done": m.prog.Bytes.Load()}
}

func (s *Server) outputsView() map[string]any {
	cur := s.Cfg.Outputs
	return map[string]any{"path": cur, "default": s.Cfg.DefaultOutputs(), "custom": s.Rules.Settings.OutputsDir() != "",
		"free": osutil.FreeBytes(cur), "task": s.outMove.view()}
}

// outputsGet: GET /api/settings/outputs — the folder in use, the default, and the move under way if any.
func (s *Server) outputsGet(*http.Request) (any, error) { return s.outputsView(), nil }

// outputsPlan: POST /api/settings/outputs/plan {"path"} — checks a new folder and says what moving there
// takes (how many works, their size, the space there), before the person chooses how.
func (s *Server) outputsPlan(r *http.Request) (any, error) {
	var req struct {
		Path string `json:"path"`
	}
	if err := decode(r, &req); err != nil {
		return nil, err
	}
	p, err := s.planOutputs(req.Path)
	if err != nil {
		return nil, err
	}
	return map[string]any{"from": p.From, "to": p.To, "files": p.Files, "bytes": p.Bytes, "free": p.Free}, nil
}

// planOutputs checks moving the works to `to` ("" = the default folder).
func (s *Server) planOutputs(to string) (*relocate.Plan, error) {
	if to == "" {
		to = s.Cfg.DefaultOutputs()
	}
	p, err := relocate.NewPlan(s.Cfg.Outputs, to, osutil.FreeBytes)
	var ue relocate.UserError
	if errors.As(err, &ue) {
		return nil, invalid("%s", ue.Msg)
	}
	return p, err
}

// outputsMoveStart: POST /api/settings/outputs {"path", "mode": "move" | "link"} — moves the works to the
// new folder ("" = the default one) and restarts. Refused while anything renders or waits to.
func (s *Server) outputsMoveStart(r *http.Request) (any, error) {
	var req struct {
		Path string `json:"path"`
		Mode string `json:"mode"`
	}
	if err := decode(r, &req); err != nil {
		return nil, err
	}
	mode := relocate.Mode(req.Mode)
	if mode != relocate.Move && mode != relocate.Link {
		return nil, invalid("mode 只能是 move 或 link")
	}
	if n := s.activeJobs(); n > 0 {
		return nil, invalid("还有 %d 个任务在渲染或排队：等它们完成（或取消）再换作品文件夹", n)
	}
	p, err := s.planOutputs(req.Path)
	if err != nil {
		return nil, err
	}
	m := &s.outMove
	m.mu.Lock()
	if m.running || m.held {
		m.mu.Unlock()
		return nil, invalid("已经在迁移作品文件夹了")
	}
	m.plan, m.mode, m.phase, m.err, m.left, m.held, m.running = p, mode, "moving", "", 0, true, true
	m.prog.Files.Store(0)
	m.prog.Bytes.Store(0)
	m.mu.Unlock()
	go s.runOutputsMove(p, mode)
	return s.outputsView(), nil
}

func (s *Server) runOutputsMove(p *relocate.Plan, mode relocate.Mode) {
	m := &s.outMove
	fail := func(err error) {
		s.Log.Printf("works folder: %v", err)
		m.mu.Lock()
		var ue relocate.UserError
		if errors.As(err, &ue) {
			m.err = ue.Msg
		} else {
			m.err = err.Error()
		}
		m.phase, m.held, m.running = "failed", false, false
		m.mu.Unlock()
	}
	if err := p.Prepare(mode, &m.prog); err != nil {
		fail(err)
		return
	}
	setting := p.To
	if same(p.To, s.Cfg.DefaultOutputs()) {
		setting = ""
	}
	if err := s.Rules.Settings.SetOutputsDir(setting); err != nil {
		fail(err) // the works are in both places (moved or linked): the old setting still holds them
		return
	}
	left := p.Finish(mode)
	s.Log.Printf("works folder: %s → %s (%s, %d files)", p.From, p.To, mode, p.Files)
	phase := "restart_needed"
	if s.restartAll("outputs.log") {
		phase = "restarting"
	}
	m.mu.Lock()
	m.phase, m.left, m.running = phase, left, false
	m.mu.Unlock()
}

// holdWrites refuses changes while the works folder moves and until the restart that follows.
func (s *Server) holdWrites(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			s.outMove.mu.Lock()
			held := s.outMove.held
			s.outMove.mu.Unlock()
			if held {
				writeJSON(w, http.StatusConflict, map[string]string{"detail": "正在换作品文件夹：等它完成、工作台重启以后再操作"})
				return
			}
		}
		next.ServeHTTP(w, r)
	})
}

func (s *Server) activeJobs() int {
	n := 0
	for _, st := range []string{model.Running, model.Queued} {
		if js, err := s.DB.JobsWithStatus(st); err == nil {
			n += len(js)
		}
	}
	return n
}

// same: two paths name the same folder (when both exist), else the same cleaned path.
func same(a, b string) bool {
	sa, ea := os.Stat(a)
	sb, eb := os.Stat(b)
	if ea == nil && eb == nil {
		return os.SameFile(sa, sb)
	}
	return filepath.Clean(a) == filepath.Clean(b)
}
