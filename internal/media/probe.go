package media

import (
	"bytes"
	"compress/zlib"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"image"
	_ "image/jpeg" // registered for image.DecodeConfig
	_ "image/png"
	"io"
	"math"
	"os"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	_ "golang.org/x/image/webp"

	"github.com/moyuwangzi/tela-workbench/internal/apperr"
	"github.com/moyuwangzi/tela-workbench/internal/exif"
)

// Info is what Probe learns about a file.
type Info struct {
	Kind     string
	Width    int
	Height   int
	Duration float64
	FPS      float64
	HasFPS   bool
	HasAudio bool
}

// Map is the JSON shape the API has always used: an image has kind/width/height only; a video adds
// duration, fps and has_audio; an audio file has kind, duration and has_audio.
func (i Info) Map() map[string]any {
	m := map[string]any{"kind": i.Kind}
	if i.Kind == "image" {
		m["width"], m["height"] = i.Width, i.Height
		return m
	}
	m["duration"] = i.Duration
	if i.Kind == "video" || i.Width > 0 {
		m["width"], m["height"] = i.Width, i.Height
	}
	if i.HasFPS {
		m["fps"] = i.FPS
	}
	m["has_audio"] = i.HasAudio
	return m
}

// ImageSize reads a picture's size from its header, as it is shown: a phone photo stored on its side counts
// upright (browsers, ffmpeg and tela all turn it).
func ImageSize(path string) (int, int, error) {
	f, err := os.Open(path)
	if err != nil {
		return 0, 0, err
	}
	defer f.Close()
	cfg, _, err := image.DecodeConfig(f)
	if err != nil {
		return 0, 0, err
	}
	if exif.Sideways(exif.Orientation(path)) {
		return cfg.Height, cfg.Width, nil
	}
	return cfg.Width, cfg.Height, nil
}

// Probe reads size, duration, frame rate and whether there is sound.
func (t *Tools) Probe(path string) (Info, error) {
	kind := KindOf(path)
	if kind == "image" {
		w, h, err := ImageSize(path)
		if err != nil {
			return Info{}, apperr.User("读不了这张图片：%v", err)
		}
		return Info{Kind: "image", Width: w, Height: h}, nil
	}
	data, err := t.probeJSON(path, 60*time.Second, "-show_streams", "-show_format")
	if err != nil {
		return Info{}, err
	}
	info := Info{Kind: kind}
	if f, ok := data["format"].(map[string]any); ok {
		info.Duration = num(f["duration"])
	}
	streams, _ := data["streams"].([]any)
	gotVideo := false
	for _, s := range streams {
		st, _ := s.(map[string]any)
		switch st["codec_type"] {
		case "video":
			if gotVideo {
				continue
			}
			gotVideo = true
			info.Width, info.Height = int(num(st["width"])), int(num(st["height"]))
			if sideways(st) { // a phone video: ffmpeg turns it upright when it reads it
				info.Width, info.Height = info.Height, info.Width
			}
			n, d, _ := strings.Cut(fmt.Sprint(orDefault(st["avg_frame_rate"], "0/1")), "/")
			nf, _ := strconv.ParseFloat(n, 64)
			df, _ := strconv.ParseFloat(d, 64)
			if d == "" {
				df = 1
			}
			info.HasFPS = true
			if df != 0 {
				info.FPS = math.Round(nf/df*1000) / 1000
			}
		case "audio":
			info.HasAudio = true
		}
	}
	if kind == "video" && !gotVideo {
		return Info{}, apperr.User("这个文件里没有视频画面")
	}
	return info, nil
}

// sideways says whether a video stream is stored a quarter turn off: ffprobe has it in the stream's side data,
// older ones in its tags.
func sideways(st map[string]any) bool {
	quarter := func(v any) bool { return math.Mod(math.Abs(math.Round(num(v))), 180) == 90 }
	side, _ := st["side_data_list"].([]any)
	for _, s := range side {
		if d, _ := s.(map[string]any); d["rotation"] != nil {
			return quarter(d["rotation"])
		}
	}
	tags, _ := st["tags"].(map[string]any)
	return quarter(tags["rotate"])
}

func orDefault(v any, def string) any {
	if v == nil || v == "" {
		return def
	}
	return v
}

// num reads a JSON number or numeric string (ffprobe writes durations as strings).
func num(v any) float64 {
	switch x := v.(type) {
	case float64:
		return x
	case string:
		f, _ := strconv.ParseFloat(x, 64)
		return f
	case json.Number:
		f, _ := x.Float64()
		return f
	}
	return 0
}

// FrameCount is how many video frames a file really has (the container's count, else decoded and counted).
func (t *Tools) FrameCount(video string) (int, error) {
	ask := func(extra ...string) (string, error) {
		args := append([]string{"-v", "error", "-select_streams", "v:0"}, extra...)
		args = append(args, "-of", "default=nw=1:nk=1", video)
		out, err := t.run("ffprobe", 600*time.Second, args...)
		if err != nil {
			return "", err
		}
		line, _, _ := strings.Cut(strings.TrimSpace(out), "\n")
		return strings.TrimSpace(line), nil
	}
	n, err := ask("-show_entries", "stream=nb_frames")
	if err != nil {
		return 0, err
	}
	if v, err := strconv.Atoi(n); err == nil {
		return v, nil
	}
	n, err = ask("-count_frames", "-show_entries", "stream=nb_read_frames")
	if err != nil {
		return 0, err
	}
	v, _ := strconv.Atoi(n)
	return v, nil
}

// ------------------------------------------------------------------ PNG text chunks

// pngText returns the text of a PNG tEXt / zTXt / iTXt chunk with the given keyword.
func pngText(path, keyword string) (string, bool) {
	f, err := os.Open(path)
	if err != nil {
		return "", false
	}
	defer f.Close()
	sig := make([]byte, 8)
	if _, err := io.ReadFull(f, sig); err != nil || !bytes.Equal(sig, []byte("\x89PNG\r\n\x1a\n")) {
		return "", false
	}
	hdr := make([]byte, 8)
	for {
		if _, err := io.ReadFull(f, hdr); err != nil {
			return "", false
		}
		n := binary.BigEndian.Uint32(hdr[:4])
		typ := string(hdr[4:8])
		if typ == "IEND" {
			return "", false
		}
		if typ != "tEXt" && typ != "zTXt" && typ != "iTXt" || n > 64<<20 {
			if _, err := f.Seek(int64(n)+4, io.SeekCurrent); err != nil {
				return "", false
			}
			continue
		}
		body := make([]byte, n+4)
		if _, err := io.ReadFull(f, body); err != nil {
			return "", false
		}
		body = body[:n]
		key, rest, ok := bytes.Cut(body, []byte{0})
		if !ok || string(key) != keyword {
			continue
		}
		switch typ {
		case "tEXt":
			return latin1(rest), true
		case "zTXt":
			if len(rest) < 1 {
				return "", false
			}
			if text, ok := inflate(rest[1:]); ok {
				return latin1(text), true
			}
		case "iTXt": // compression flag, method, language\0, translated keyword\0, text
			if len(rest) < 2 {
				return "", false
			}
			compressed := rest[0] == 1
			rest = rest[2:]
			_, rest, _ = bytes.Cut(rest, []byte{0})
			_, rest, _ = bytes.Cut(rest, []byte{0})
			if compressed {
				text, ok := inflate(rest)
				if !ok {
					return "", false
				}
				rest = text
			}
			return string(rest), true
		}
		return "", false
	}
}

func inflate(b []byte) ([]byte, bool) {
	r, err := zlib.NewReader(bytes.NewReader(b))
	if err != nil {
		return nil, false
	}
	defer r.Close()
	out, err := io.ReadAll(io.LimitReader(r, 64<<20))
	return out, err == nil
}

// latin1 decodes tEXt / zTXt text, which the PNG spec says is Latin-1; writers that put UTF-8 there anyway
// (non-ASCII prompts) are read as UTF-8 so the text comes out right.
func latin1(b []byte) string {
	if utf8.Valid(b) {
		return string(b)
	}
	r := make([]rune, len(b))
	for i, c := range b {
		r[i] = rune(c)
	}
	return string(r)
}
