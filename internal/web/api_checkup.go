package web

import (
	"context"
	"fmt"
	"net/http"
	"path/filepath"
	"sync"
	"time"

	"github.com/moyuwangzi/tela-workbench/internal/checkup"
	"github.com/moyuwangzi/tela-workbench/internal/guides"
)

// checkupCache is the last report, so the page and the first-run prompt do not run tela doctor on every look.
type checkupCache struct {
	sync.Mutex
	report checkup.Report
	raw    []byte
	at     time.Time
}

func (s *Server) runCheckup(ctx context.Context, fresh bool) (checkup.Report, []byte) {
	c := &s.checkup
	c.Lock()
	defer c.Unlock()
	if !fresh && time.Since(c.at) < 20*time.Second {
		r := c.report
		r.Jobs = s.Checkup.Jobs.States()
		return r, c.raw
	}
	r, raw := s.Checkup.Run(ctx)
	c.report, c.raw, c.at = r, raw, time.Now()
	return r, raw
}

func (s *Server) forgetCheckup() {
	s.checkup.Lock()
	s.checkup.at = time.Time{}
	s.checkup.Unlock()
}

func (s *Server) checkupReport(r *http.Request) (any, error) {
	rep, _ := s.runCheckup(r.Context(), r.URL.Query().Get("fresh") == "1")
	return rep, nil
}

type fixReq struct {
	Action string `json:"action"`
	Group  string `json:"group"`
}

func (s *Server) checkupFix(r *http.Request) (any, error) {
	var req fixReq
	if err := decode(r, &req); err != nil {
		return nil, err
	}
	defer s.forgetCheckup()
	client := &http.Client{Timeout: 15 * time.Minute}
	switch req.Action {
	case "ffmpeg":
		st, _ := s.Checkup.Jobs.Start("ffmpeg", func(progress func(int64, int64)) error {
			ctx, cancel := context.WithTimeout(context.Background(), 20*time.Minute)
			defer cancel()
			name, err := checkup.DownloadFFmpeg(ctx, client, s.Cfg.FFmpegManaged(), progress)
			if err == nil {
				s.Log.Printf("checkup: ffmpeg %s unpacked into %s", name, s.Cfg.FFmpegManaged())
			}
			s.forgetCheckup()
			return err
		})
		return st, nil
	case "guides":
		st, _ := s.Checkup.Jobs.Start("guides", func(progress func(int64, int64)) error {
			ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
			defer cancel()
			_, err := guides.Fetch(ctx, &http.Client{Timeout: time.Minute}, s.Cfg.Guides)
			s.forgetCheckup()
			return err
		})
		return st, nil
	case "engine":
		changed, err := s.Checkup.FillEngine()
		if err != nil {
			return nil, err
		}
		return map[string]any{"changed": changed}, nil
	case "models":
		return s.downloadGroup(r.Context(), req.Group)
	}
	return nil, invalid("action 只能是 ffmpeg / guides / engine / models")
}

// downloadGroup starts a download for every file of a starter set that is not there yet.
func (s *Server) downloadGroup(ctx context.Context, id string) (any, error) {
	var group *checkup.GroupState
	for _, g := range checkup.GroupStates(s.Cfg.ModelDirs()) {
		if g.ID == id {
			group = &g
			break
		}
	}
	if group == nil {
		return nil, invalid("没有这一组模型")
	}
	if free := s.freeForModels(); free >= 0 && group.MissingBytes > free-2e9 {
		return nil, invalid("磁盘空间不够：这一组还要 %s，模型目录只剩 %s", checkup.GB(group.MissingBytes), checkup.GB(free))
	}
	started := []any{}
	var problems []string
	for _, f := range group.Files {
		if f.Found != "" {
			continue
		}
		as := "" // saved under the name the 体检 page looks for, when the repository's says nothing
		if f.From != "" && filepath.Base(f.From) != filepath.Base(f.Path) {
			as = filepath.Base(f.Path)
		}
		t, err := s.Downloads.StartAs(ctx, f.URL, f.Folder(), as)
		if err != nil {
			problems = append(problems, fmt.Sprintf("%s：%v", filepath.Base(f.Path), err))
			continue
		}
		started = append(started, t)
	}
	return map[string]any{"started": started, "problems": problems}, nil
}

func (s *Server) freeForModels() int64 {
	r, _ := s.runCheckup(context.Background(), false)
	return r.ModelsFree
}

// checkupDiagnostics downloads the diagnostics zip (no keys, no prompts).
func (s *Server) checkupDiagnostics(w http.ResponseWriter, r *http.Request) {
	rep, raw := s.runCheckup(r.Context(), true)
	eng, _ := s.Settings.Engine()
	providers, _ := s.Settings.Public()
	recent, _ := s.DB.ListJobs("", 50)
	jobs := make([]map[string]any, 0, len(recent))
	for _, j := range recent {
		jobs = append(jobs, map[string]any{"id": j.ID, "recipe": j.Recipe, "kind": j.Kind, "status": j.Status, "stage": j.Stage,
			"error": j.Error, "created": j.Created, "started": j.Started, "finished": j.Finished, "slot": j.Slot,
			"width": j.Width, "height": j.Height, "duration": j.Duration})
	}
	v := s.Cfg.Var
	logs := map[string]string{"web.log": filepath.Join(v, "web.log"), "web.log.1": filepath.Join(v, "web.log.1"),
		"runner.log": filepath.Join(v, "runner.log"), "runner.log.1": filepath.Join(v, "runner.log.1"),
		"tela_serve.log": filepath.Join(v, "tela_serve.log"), "tray.log": filepath.Join(v, "tray.log")}
	w.Header().Set("Content-Type", "application/zip")
	w.Header().Set("Content-Disposition", fmt.Sprintf(`attachment; filename="tela-workbench-diagnostics-%s.zip"`, time.Now().Format("20060102-150405")))
	err := checkup.WriteDiagnostics(w, checkup.DiagInput{Version: s.Version, Report: rep, DoctorRaw: raw, Engine: eng,
		LLM: providers, Jobs: jobs, Cfg: s.Cfg, Logs: logs})
	if err != nil {
		s.Log.Printf("diagnostics: %v", err)
	}
}
