// Package media wraps ffmpeg / ffprobe and the frame arithmetic of MiniMax-H3.
//
// ffmpeg and ffprobe run from the host when Config.FFmpegDir has them, else from the tela Apptainer image.
// Every step whose frame count matters (padding a clip, putting sound back, trimming to a length) checks
// the frames of what it wrote, so a short file is caught at the step that made it, not three steps later
// when tela refuses it.
package media

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/moyuwangzi/tela-workbench/internal/apperr"
	"github.com/moyuwangzi/tela-workbench/internal/osutil"
)

// FPS is the frame rate H3 renders at.
const FPS = 24

var (
	imageExt = map[string]bool{".png": true, ".jpg": true, ".jpeg": true, ".webp": true}
	videoExt = map[string]bool{".mp4": true, ".mov": true, ".webm": true, ".mkv": true, ".m4v": true}
	audioExt = map[string]bool{".wav": true, ".mp3": true, ".flac": true, ".ogg": true, ".m4a": true, ".aac": true}
)

// KindOf says whether a file is an image, video or audio by its extension ("" = none of them).
func KindOf(path string) string {
	ext := strings.ToLower(filepath.Ext(path))
	switch {
	case imageExt[ext]:
		return "image"
	case videoExt[ext]:
		return "video"
	case audioExt[ext]:
		return "audio"
	}
	return ""
}

// Tools starts ffmpeg and ffprobe.
type Tools struct {
	Dir string // host folder with ffmpeg and ffprobe; "" = Managed, else the Apptainer image
	// Managed is the folder the workbench downloads its own ffmpeg into (体检 page); looked at on every call,
	// so a download is used without a restart.
	Managed string
	SIF     string
	// ContainerOK reports whether the image can be used when Dir is empty.
	ContainerOK func() bool
	// Binds are folders to mount in the image besides the home folder (the works folder when it is
	// elsewhere): the files ffprobe and ffmpeg read and write must be visible inside.
	Binds func() []string
}

// Where says where ffmpeg comes from: "host" (Dir), "managed", "container", or "" (none), and the folder.
func (t *Tools) Where() (string, string) {
	switch {
	case t.Dir != "":
		return "host", t.Dir
	case t.Managed != "" && isExec(filepath.Join(t.Managed, osutil.Exe("ffmpeg"))) && isExec(filepath.Join(t.Managed, osutil.Exe("ffprobe"))):
		return "managed", t.Managed
	case t.ContainerOK != nil && t.ContainerOK():
		return "container", ""
	}
	return "", ""
}

func isExec(p string) bool {
	st, err := os.Stat(p)
	return err == nil && !st.IsDir() && (osutil.Windows || st.Mode()&0o111 != 0) // Windows has no exec bits
}

func (t *Tools) cmd(tool string) ([]string, error) {
	switch where, dir := t.Where(); where {
	case "host", "managed":
		return []string{filepath.Join(dir, osutil.Exe(tool))}, nil
	case "container":
		cmd := []string{"apptainer", "exec"}
		if t.Binds != nil {
			for _, d := range t.Binds() {
				cmd = append(cmd, "-B", d)
			}
		}
		return append(cmd, t.SIF, tool), nil
	}
	return nil, apperr.User("找不到 ffmpeg 和 ffprobe：请先安装 ffmpeg，或在 local.env 里用 TELA_FFMPEG_DIR 指定它们所在的文件夹")
}

func (t *Tools) run(tool string, timeout time.Duration, args ...string) (string, error) {
	base, err := t.cmd(tool)
	if err != nil {
		return "", err
	}
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	c := exec.CommandContext(ctx, base[0], append(base[1:], args...)...)
	var stdout, stderr bytes.Buffer
	c.Stdout, c.Stderr = &stdout, &stderr
	if err := c.Run(); err != nil {
		if ctx.Err() == context.DeadlineExceeded {
			return "", apperr.User("%s 超时（%s）", tool, timeout)
		}
		text := strings.TrimSpace(stderr.String())
		if text == "" {
			text = strings.TrimSpace(stdout.String())
		}
		lines := strings.Split(text, "\n")
		if len(lines) > 6 {
			lines = lines[len(lines)-6:]
		}
		return "", apperr.User("%s 失败：%s", tool, strings.Join(lines, " | "))
	}
	return stdout.String(), nil
}

// FFmpeg runs ffmpeg quietly, overwriting the output.
func (t *Tools) FFmpeg(timeout time.Duration, args ...string) error {
	_, err := t.run("ffmpeg", timeout, append([]string{"-hide_banner", "-loglevel", "error", "-y"}, args...)...)
	return err
}

// Version is ffmpeg's first version line, for the settings page and the logs.
func (t *Tools) Version() string {
	out, err := t.run("ffmpeg", 20*time.Second, "-version")
	if err != nil {
		return ""
	}
	line, _, _ := strings.Cut(out, "\n")
	return strings.TrimSpace(line)
}

// ------------------------------------------------------------------ frame grid

// FramesFor is the smallest H3-legal frame count (17k+5 at 24 fps) covering seconds.
func FramesFor(seconds float64) int {
	return max(1, int(math.Ceil((seconds*FPS-5)/17)))*17 + 5
}

// FramesWithin is the largest H3-legal frame count that does not exceed seconds.
func FramesWithin(seconds float64) int {
	return max(1, int(math.Floor((seconds*FPS-5)/17)))*17 + 5
}

// SizeShort sizes a frame by its short side, as MiniMax-H3 does (768p, 2K = 1440p): the short side as
// given, the long side from the aspect ratio rounded down to a multiple of 32 (16:9 at 768 is 1344×768).
func SizeShort(aspectW, aspectH float64, short int) (int, int) {
	long := func(r float64) int { return max(short, int(math.Floor(float64(short)*r/32))*32) }
	if aspectW >= aspectH {
		return long(aspectW / aspectH), short
	}
	return short, long(aspectH / aspectW)
}

// SizeFor picks W×H in multiples of 32 near the pixel budget, choosing the rounding that keeps the aspect
// ratio closest (independent rounding turned 9:16 at 0.57 MP into 576×992, a 3 % squash). maxSide 0 = none.
func SizeFor(aspectW, aspectH, megapixels float64, maxSide int) (int, int) {
	w := math.Sqrt(megapixels * 1e6 * aspectW / aspectH)
	h := w * aspectH / aspectW
	if maxSide > 0 && math.Max(w, h) > float64(maxSide) {
		k := float64(maxSide) / math.Max(w, h)
		w, h = w*k, h*k
	}
	ratio, area := aspectW/aspectH, w*h
	r32 := func(v float64, f func(float64) float64) int { return max(256, int(f(v/32))*32) }
	ws := uniq(r32(w, math.Floor), r32(w, math.Ceil))
	hs := uniq(r32(h, math.Floor), r32(h, math.Ceil))
	bestW, bestH, best := 0, 0, math.Inf(1)
	for _, cw := range ws {
		for _, ch := range hs {
			if maxSide > 0 && max(cw, ch) > maxSide {
				continue
			}
			score := math.Abs(math.Log(float64(cw)/float64(ch)/ratio)) + 0.3*math.Abs(math.Log(float64(cw*ch)/area))
			if score < best {
				bestW, bestH, best = cw, ch, score
			}
		}
	}
	if bestW == 0 {
		return r32(w, math.RoundToEven), r32(h, math.RoundToEven)
	}
	return bestW, bestH
}

func uniq(a, b int) []int {
	if a == b {
		return []int{a}
	}
	return []int{min(a, b), max(a, b)}
}

// G formats a number like Python's "{:g}": six significant digits, no trailing zeros.
func G(f float64) string {
	return strconv.FormatFloat(f, 'g', 6, 64)
}

func f2(f float64) string { return strconv.FormatFloat(f, 'f', 2, 64) }
func f3(f float64) string { return strconv.FormatFloat(f, 'f', 3, 64) }
func f4(f float64) string { return strconv.FormatFloat(f, 'f', 4, 64) }
func f6(f float64) string { return strconv.FormatFloat(f, 'f', 6, 64) }

// ------------------------------------------------------------------ scene cuts

var ptsTime = regexp.MustCompile(`pts_time:([0-9.]+)`)

// SceneCuts lists the times (s) of hard cuts in the first limit seconds. Motion transfer wants one take.
func (t *Tools) SceneCuts(path string, limit, threshold float64) ([]float64, error) {
	base, err := t.cmd("ffmpeg")
	if err != nil {
		return nil, err
	}
	args := append(base[1:], "-hide_banner", "-nostats", "-t", G(limit), "-i", path, "-an",
		"-vf", fmt.Sprintf("scale=160:-2,select='gt(scene,%s)',showinfo", G(threshold)), "-f", "null", "-")
	ctx, cancel := context.WithTimeout(context.Background(), 180*time.Second)
	defer cancel()
	c := exec.CommandContext(ctx, base[0], args...)
	var stderr bytes.Buffer
	c.Stderr = &stderr
	_ = c.Run() // the cuts are read from the log either way
	cuts := []float64{}
	for _, m := range ptsTime.FindAllStringSubmatch(stderr.String(), -1) {
		v, err := strconv.ParseFloat(m[1], 64)
		if err == nil && v > 0.15 {
			cuts = append(cuts, math.Round(v*100)/100)
		}
	}
	return cuts, nil
}

// probeJSON runs ffprobe with JSON output.
func (t *Tools) probeJSON(path string, timeout time.Duration, args ...string) (map[string]any, error) {
	out, err := t.run("ffprobe", timeout, append(append([]string{"-v", "error", "-print_format", "json"}, args...), path)...)
	if err != nil {
		return nil, err
	}
	var data map[string]any
	if err := json.Unmarshal([]byte(out), &data); err != nil {
		return nil, apperr.User("ffprobe 输出看不懂：%v", err)
	}
	return data, nil
}
