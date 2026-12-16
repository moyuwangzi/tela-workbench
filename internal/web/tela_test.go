//go:build !windows

package web

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/moyuwangzi/tela-workbench/internal/config"
)

func TestTelaInstallCommand(t *testing.T) {
	home, _ := os.UserHomeDir()
	const base = "curl -fsSL https://raw.githubusercontent.com/sfumato-ai/tela/main/install.sh | "
	for bin, want := range map[string]string{
		filepath.Join(home, ".local", "bin", "tela"): base + "sh", // the installer's default folder
		"/opt/tela/bin/tela":                         base + "TELA_INSTALL_DIR=/opt/tela sh",
	} {
		s := &Server{Cfg: &config.Config{TelaBin: bin}}
		if got := s.telaInstallCommand(); got != want {
			t.Errorf("%s: %q, want %q", bin, got, want)
		}
	}
	if (&Server{Cfg: &config.Config{TelaBin: "/x/bin/tela", TelaWrapper: "/w.sh"}}).telaInstallCommand() != "" {
		t.Error("a TELA_WRAPPER install gets no command")
	}
}
