package web

import (
	"net/http"
	"strings"

	"github.com/moyuwangzi/tela-workbench/internal/engine"
)

// 「设置 › 加速」: tela's newer speed-ups. Each is used only when the tela here has it: the page says which
// need a newer tela.

func (s *Server) speedView() map[string]any {
	tela := strings.TrimPrefix(s.installedTela(), "v")
	has := func(v string) bool { return engine.TelaAtLeast(tela, v) }
	return map[string]any{"settings": s.Settings.Speed(), "tela": tela,
		"needs": map[string]string{"liteca": engine.TelaLiteCa, "spectral": engine.TelaSpectral,
			"speed": engine.TelaSpectralSpeed, "loras": engine.TelaRequestLoras, "ref_cache": engine.TelaRefCache},
		"has": map[string]bool{"liteca": has(engine.TelaLiteCa), "spectral": has(engine.TelaSpectral),
			"speed": has(engine.TelaSpectralSpeed), "loras": has(engine.TelaRequestLoras), "ref_cache": has(engine.TelaRefCache)}}
}

// speedGet: GET /api/settings/speed.
func (s *Server) speedGet(*http.Request) (any, error) { return s.speedView(), nil }

// speedSave: POST /api/settings/speed {"liteca": bool, "spectral": "off" | "on" | "speed", "spark": bool,
// "ref_cache": bool} (a field left out keeps its value); used from the next job.
func (s *Server) speedSave(r *http.Request) (any, error) {
	req := s.Settings.Speed()
	if err := decode(r, &req); err != nil {
		return nil, err
	}
	if req.Spectral != "off" && req.Spectral != "on" && req.Spectral != "speed" {
		return nil, invalid("spectral 只能是 off、on 或 speed")
	}
	if err := s.Settings.SetSpeed(req); err != nil {
		return nil, err
	}
	return s.speedView(), nil
}
