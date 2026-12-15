package media

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"
)

// testTools finds a host ffmpeg (TEST_FFMPEG_DIR, else PATH); the test is skipped without one.
func testTools(t *testing.T) *Tools {
	t.Helper()
	dir := os.Getenv("TEST_FFMPEG_DIR")
	if dir == "" {
		p, err := exec.LookPath("ffmpeg")
		if err != nil {
			t.Skip("no ffmpeg on PATH (set TEST_FFMPEG_DIR)")
		}
		dir = filepath.Dir(p)
	}
	return &Tools{Dir: dir}
}

// makeClip writes a test video with sound: frames frames at 24 fps.
func makeClip(t *testing.T, tl *Tools, path string, frames int, audio bool) {
	t.Helper()
	dur := float64(frames) / FPS
	args := []string{"-f", "lavfi", "-i", "testsrc2=size=320x576:rate=24:duration=" + f4(dur)}
	if audio {
		args = append(args, "-f", "lavfi", "-i", "sine=frequency=440:duration="+f4(dur))
	}
	args = append(args, "-frames:v", itoa(frames), "-c:v", "libx264", "-preset", "ultrafast", "-pix_fmt", "yuv420p")
	if audio {
		args = append(args, "-c:a", "aac")
	}
	if err := tl.FFmpeg(time.Minute, append(args, path)...); err != nil {
		t.Fatal(err)
	}
}

func itoa(n int) string { return G(float64(n)) }

func TestFFmpegPipeline(t *testing.T) {
	tl := testTools(t)
	dir := t.TempDir()
	src := filepath.Join(dir, "src.mp4")
	makeClip(t, tl, src, 125, true)

	info, err := tl.Probe(src)
	if err != nil {
		t.Fatal(err)
	}
	if info.Width != 320 || info.Height != 576 || !info.HasAudio || info.FPS != 24 {
		t.Fatalf("probe: %+v", info)
	}
	if n, _ := tl.FrameCount(src); n != 125 {
		t.Fatalf("frame count %d", n)
	}

	trimmed := filepath.Join(dir, "trim.mp4")
	if err := tl.Trim(src, 0.5, 39, trimmed, true); err != nil {
		t.Fatal(err)
	}

	tail := filepath.Join(dir, "tail.mp4")
	start, err := tl.TailClip(src, 39, tail)
	if err != nil {
		t.Fatal(err)
	}
	if start < 3.0 || start > 3.6 {
		t.Errorf("tail starts at %v", start)
	}

	// padding past the end holds the last frame: 125 frames of material padded to 141
	padded := filepath.Join(dir, "pad.mp4")
	if err := tl.PadClip(src, 0, info.Duration+1, 141, padded); err != nil {
		t.Fatal(err)
	}
	if p, _ := tl.Probe(padded); p.HasAudio {
		t.Error("padded clip has sound")
	}

	// sound goes back under the padded picture without changing its length
	withSound := filepath.Join(dir, "sound.mp4")
	if err := tl.CopyAudio(padded, src, withSound); err != nil {
		t.Fatal(err)
	}
	if p, _ := tl.Probe(withSound); !p.HasAudio {
		t.Error("sound missing")
	}

	sheet := filepath.Join(dir, "sheet.jpg")
	if err := tl.ContactSheet(src, sheet, 6, 0, 0); err != nil {
		t.Fatal(err)
	}
	if w, h, err := ImageSize(sheet); err != nil || w != 240*6 || h < 100 {
		t.Errorf("sheet %dx%d %v", w, h, err)
	}

	poster := filepath.Join(dir, "poster.jpg")
	last := filepath.Join(dir, "last.png")
	if err := tl.Poster(src, poster, 0.6); err != nil {
		t.Fatal(err)
	}
	if err := tl.LastFrame(src, last); err != nil {
		t.Fatal(err)
	}

	silent := filepath.Join(dir, "silent.mp4")
	makeClip(t, tl, silent, 22, false)
	film := filepath.Join(dir, "film.mp4")
	if err := tl.Assemble([]string{trimmed, silent}, film, 320, 576, "", 0.3, 0); err != nil {
		t.Fatal(err)
	}
	if n, _ := tl.FrameCount(film); n != 61 {
		t.Errorf("film has %d frames, want 61", n)
	}
	if cuts, err := tl.SceneCuts(film, 60, 0.4); err != nil || cuts == nil {
		t.Errorf("scene cuts %v %v", cuts, err)
	}
}

func TestStrictFrameCheck(t *testing.T) {
	tl := testTools(t)
	dir := t.TempDir()
	src := filepath.Join(dir, "src.mp4")
	makeClip(t, tl, src, 30, false)
	if err := tl.checkFrames("test", src, 31, true); err == nil {
		t.Fatal("a short file passed the strict check")
	}
	if err := tl.checkFrames("test", src, 31, false); err != nil {
		t.Fatal(err)
	}
}
