package web

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"time"

	"github.com/moyuwangzi/tela-workbench/internal/osutil"
	"github.com/moyuwangzi/tela-workbench/internal/update"
)

// telaRepo is where tela is released: its latest release is checked with the workbench's own.
const telaRepo = "sfumato-ai/tela"

var reTelaVersion = regexp.MustCompile(`\b(\d+\.\d+\.\d+)\b`)

// telaVersion caches what `tela --version` says (it runs at most every ten minutes).
type telaVersion struct {
	sync.Mutex
	v  string
	at time.Time
}

// installedTela is the version of the tela this install runs ("v0.5.22"), "" when it cannot tell.
func (s *Server) installedTela() string {
	c := &s.telaVer
	c.Lock()
	defer c.Unlock()
	if !c.at.IsZero() && time.Since(c.at) < 10*time.Minute {
		return c.v
	}
	c.v, c.at = "", time.Now()
	if s.Cfg.TelaProblem() != "" {
		return ""
	}
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	cmd := s.Cfg.TelaCommand("--version")
	x := exec.CommandContext(ctx, cmd[0], cmd[1:]...)
	x.Env = s.Cfg.TelaEnv()
	out, _ := x.Output()
	if m := reTelaVersion.FindStringSubmatch(string(out)); m != nil {
		c.v = "v" + m[1]
	}
	return c.v
}

// forgetTela makes the next look run `tela --version` again (after the user says tela was updated).
func (s *Server) forgetTela() {
	s.telaVer.Lock()
	s.telaVer.at = time.Time{}
	s.telaVer.Unlock()
}

// telaInstallCommand is tela's installer for this machine, aimed at the folder tela is in now.
func (s *Server) telaInstallCommand() string {
	if s.Cfg.TelaWrapper != "" {
		return "" // a stand-in: how it is updated is up to whoever set it up
	}
	dir := filepath.Dir(filepath.Dir(s.Cfg.TelaBin)) // …/bin/tela → …
	if osutil.Windows {
		cmd := "irm https://raw.githubusercontent.com/sfumato-ai/tela/main/install.ps1 | iex"
		if def := filepath.Join(os.Getenv("LOCALAPPDATA"), "tela"); os.Getenv("LOCALAPPDATA") == "" || !strings.EqualFold(dir, def) {
			cmd = `$env:TELA_INSTALL_DIR="` + dir + `"; ` + cmd
		}
		return cmd
	}
	cmd := "curl -fsSL https://raw.githubusercontent.com/sfumato-ai/tela/main/install.sh | "
	if home, err := os.UserHomeDir(); err == nil && dir == filepath.Join(home, ".local") {
		return cmd + "sh"
	}
	return cmd + "TELA_INSTALL_DIR=" + dir + " sh"
}

// telaView is tela's part of /api/update: the version here, the latest release, how to update.
func (s *Server) telaView(latest *update.Release) map[string]any {
	cur := s.installedTela()
	out := map[string]any{"current": cur, "latest": "", "url": "", "newer": false, "command": ""}
	if latest != nil {
		out["latest"], out["url"] = latest.Tag, latest.URL
		if update.Newer(latest.Tag, cur) {
			out["newer"], out["command"] = true, s.telaInstallCommand()
		}
	}
	return out
}
