package exif

import (
	"image"
	"image/draw"
	"image/jpeg"
	"os"
	"path/filepath"
	"testing"

	"github.com/moyuwangzi/tela-workbench/internal/testutil"
)

func TestOrientation(t *testing.T) {
	// where the stored top left corner ends up: right, down
	corner := map[int][2]bool{1: {false, false}, 2: {true, false}, 3: {true, true}, 4: {false, true},
		5: {false, false}, 6: {true, false}, 7: {true, true}, 8: {false, true}}
	for o, want := range corner {
		path := filepath.Join(t.TempDir(), "p.jpg")
		testutil.Photo(t, path, 64, 32, o)
		if got := Orientation(path); got != o {
			t.Fatalf("orientation %d, want %d", got, o)
		}
		f, _ := os.Open(path)
		img, err := jpeg.Decode(f)
		f.Close()
		if err != nil {
			t.Fatal(err)
		}
		rgba := image.NewRGBA(img.Bounds())
		draw.Draw(rgba, rgba.Bounds(), img, image.Point{}, draw.Src)
		up := Upright(rgba, o)
		w, h := up.Bounds().Dx(), up.Bounds().Dy()
		if (w == 32 && h == 64) != Sideways(o) {
			t.Errorf("%d: %dx%d", o, w, h)
		}
		for _, right := range []bool{false, true} {
			for _, down := range []bool{false, true} {
				x, y := w/4, h/4
				if right {
					x = w * 3 / 4
				}
				if down {
					y = h * 3 / 4
				}
				if dark := up.RGBAAt(x, y).R < 128; dark != (want == [2]bool{right, down}) {
					t.Errorf("%d: dark at right=%v down=%v: %v", o, right, down, dark)
				}
			}
		}
	}
}

func TestOrientationOfOtherFiles(t *testing.T) {
	dir := t.TempDir()
	for name, b := range map[string]string{"empty.jpg": "", "png.png": "\x89PNG\r\n\x1a\n", "cut.jpg": "\xff\xd8\xff\xe1\x00\x40Exif\x00\x00MM",
		"short.jpg": "\xff\xd8\xff\xe1\x00\x10Exif\x00\x00MM\x00\x2a\xff\xff\xff\xff", "none.jpg": "\xff\xd8\xff\xda"} {
		p := filepath.Join(dir, name)
		os.WriteFile(p, []byte(b), 0o644)
		if got := Orientation(p); got != 1 {
			t.Errorf("%s: %d", name, got)
		}
	}
	if Orientation(filepath.Join(dir, "missing.jpg")) != 1 {
		t.Error("missing file")
	}
}
