package media

import (
	"path/filepath"
	"testing"
	"time"

	"github.com/moyuwangzi/tela-workbench/internal/testutil"
)

// Phone photos and videos are stored on their side with a tag: their size is the one they are shown at, the
// same one ffmpeg writes.
func TestSizeOfTurnedMedia(t *testing.T) {
	dir := t.TempDir()
	tl := &Tools{}
	for o, want := range map[int][2]int{1: {64, 32}, 3: {64, 32}, 6: {32, 64}, 8: {32, 64}} {
		p := filepath.Join(dir, "p.jpg")
		testutil.Photo(t, p, 64, 32, o)
		if info, err := tl.Probe(p); err != nil || info.Width != want[0] || info.Height != want[1] {
			t.Errorf("orientation %d: %+v %v", o, info, err)
		}
	}

	tl = testTools(t)
	src := filepath.Join(dir, "src.mp4")
	makeClip(t, tl, src, 24, false) // 320x576
	for _, turn := range []string{"90", "180", "270"} {
		clip, frame := filepath.Join(dir, "r"+turn+".mp4"), filepath.Join(dir, "f"+turn+".png")
		if err := tl.FFmpeg(time.Minute, "-display_rotation", turn, "-i", src, "-c", "copy", clip); err != nil {
			t.Skip("this ffmpeg cannot write a rotation tag")
		}
		if err := tl.FrameAt(clip, 0, frame); err != nil {
			t.Fatal(err)
		}
		w, h, err := ImageSize(frame)
		if info, perr := tl.Probe(clip); err != nil || perr != nil || info.Width != w || info.Height != h {
			t.Errorf("turned %s: probe %dx%d, ffmpeg writes %dx%d (%v %v)", turn, info.Width, info.Height, w, h, err, perr)
		}
	}
}
