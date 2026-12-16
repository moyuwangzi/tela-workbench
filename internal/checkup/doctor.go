package checkup

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"os/exec"
	"strings"
	"time"

	"github.com/moyuwangzi/tela-workbench/internal/config"
)

// Doctor is the part of `tela doctor --json` the checks read.
type Doctor struct {
	OK      bool   `json:"ok"`
	Version string `json:"version"`
	GPU     struct {
		OK               bool   `json:"ok"`
		Name             string `json:"name"`
		Support          string `json:"support"`
		DriverVersion    int    `json:"driver_version"` // CUDA driver API: 13000 = 13.0
		VramTotalMB      int    `json:"vram_total_mb"`
		VramFreeMB       int    `json:"vram_free_mb"`
		KernelImageError string `json:"kernel_image_error"`
	} `json:"gpu"`
	Host struct {
		RAMTotalMB int `json:"ram_total_mb"`
	} `json:"host"`
	Models struct {
		Dir         string `json:"dir"`
		FreeBytes   int64  `json:"free_bytes"`
		Checkpoints []struct {
			Name         string          `json:"name"`
			Family       string          `json:"family"`
			Upscaler     bool            `json:"upscaler"`
			Capabilities map[string]bool `json:"capabilities"`
		} `json:"checkpoints"`
		Loras             []string `json:"loras"`
		TextEncoders      []string `json:"text_encoders"`
		VAEs              []string `json:"vaes"`
		MissingComponents []any    `json:"missing_components"`
	} `json:"models"`
}

// RunDoctor runs `tela doctor --json` with the install's settings (directly or in the Apptainer image).
// raw is its output as it came, for the diagnostics zip.
func RunDoctor(ctx context.Context, cfg *config.Config) (d *Doctor, raw []byte, err error) {
	if why := cfg.TelaProblem(); why != "" {
		return nil, nil, fmt.Errorf("%s", why)
	}
	ctx, cancel := context.WithTimeout(ctx, time.Minute)
	defer cancel()
	cmd := cfg.TelaCommand("doctor", "--json") // TELA_MODELS and COMFYUI_MODELS come with TelaEnv (--models would hide the ComfyUI folder)
	c := exec.CommandContext(ctx, cmd[0], cmd[1:]...)
	c.Env = cfg.TelaEnv()
	var stdout, stderr bytes.Buffer
	c.Stdout, c.Stderr = &stdout, &stderr
	runErr := c.Run()
	raw = stdout.Bytes()
	d = &Doctor{}
	if jerr := json.Unmarshal(raw, d); jerr != nil {
		why := lastLines(stderr.String(), 3)
		if why == "" && runErr != nil {
			why = runErr.Error()
		}
		if why == "" {
			why = jerr.Error()
		}
		return nil, raw, fmt.Errorf("%s", why)
	}
	return d, raw, nil // a non-zero exit with JSON just means something is not ok: the fields say what
}

func lastLines(s string, n int) string {
	lines := strings.Split(strings.TrimSpace(s), "\n")
	if len(lines) > n {
		lines = lines[len(lines)-n:]
	}
	return strings.TrimSpace(strings.Join(lines, " "))
}

// cudaVersion turns 13000 into "13.0".
func cudaVersion(v int) string {
	if v <= 0 {
		return ""
	}
	return fmt.Sprintf("%d.%d", v/1000, v%1000/10)
}
