package web

import (
	"bytes"
	"crypto/rand"
	"encoding/hex"
	"image"
	_ "image/png" // masks come as PNG
	"io"
	"net/http"
	"os"
	"path/filepath"

	"github.com/moyuwangzi/tela-workbench/internal/refs"
)

// saveMask: POST /api/masks, body = the PNG painted on 局部重绘's original (white = redraw). It is kept in
// derived/, not among the uploads, where it would clutter 素材.
func (s *Server) saveMask(r *http.Request) (any, error) {
	b, err := io.ReadAll(http.MaxBytesReader(nil, r.Body, 64<<20))
	if err != nil {
		return nil, invalid("遮罩太大")
	}
	cfg, format, err := image.DecodeConfig(bytes.NewReader(b))
	if err != nil || format != "png" {
		return nil, invalid("遮罩要是 PNG 图片")
	}
	if cfg.Width < 8 || cfg.Height < 8 || cfg.Width > 8192 || cfg.Height > 8192 {
		return nil, invalid("遮罩的尺寸不对（%d×%d）", cfg.Width, cfg.Height)
	}
	id := make([]byte, 6)
	rand.Read(id)
	name := "mask_" + hex.EncodeToString(id) + ".png"
	if err := os.MkdirAll(s.Cfg.Derived, 0o755); err != nil {
		return nil, err
	}
	path := filepath.Join(s.Cfg.Derived, name)
	if err := os.WriteFile(path+".part", b, 0o644); err != nil {
		return nil, err
	}
	if err := os.Rename(path+".part", path); err != nil {
		return nil, err
	}
	ref := "d:" + name
	return map[string]any{"ref": ref, "url": refs.URL(ref), "kind": "image", "width": cfg.Width, "height": cfg.Height}, nil
}
