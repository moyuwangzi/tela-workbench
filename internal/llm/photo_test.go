package llm

import (
	"bytes"
	"encoding/base64"
	"image/jpeg"
	"path/filepath"
	"strings"
	"testing"

	"github.com/moyuwangzi/tela-workbench/internal/testutil"
)

// A phone photo stored on its side is shown to the AI upright.
func TestDataURITurnsPhotos(t *testing.T) {
	p := filepath.Join(t.TempDir(), "p.jpg")
	testutil.Photo(t, p, 400, 200, 6)
	uri, err := DataURI(p, 100)
	if err != nil {
		t.Fatal(err)
	}
	b, _ := base64.StdEncoding.DecodeString(strings.TrimPrefix(uri, "data:image/jpeg;base64,"))
	img, err := jpeg.Decode(bytes.NewReader(b))
	if err != nil {
		t.Fatal(err)
	}
	if s := img.Bounds().Size(); s.X != 50 || s.Y != 100 {
		t.Fatalf("size %v", s)
	}
	if r, _, _, _ := img.At(37, 25).RGBA(); r > 0x8000 { // the stored top left is at the top right now
		t.Error("not turned")
	}
}
