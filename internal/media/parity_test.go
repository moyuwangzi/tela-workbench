package media

import (
	"encoding/json"
	"os"
	"reflect"
	"testing"
)

// The fixture holds what the Python workbench computed for the same inputs (testdata/parity/gen_media.py).
type fixture struct {
	Frames []struct {
		S      float64 `json:"s"`
		For    int     `json:"for"`
		Within int     `json:"within"`
	} `json:"frames"`
	Size []struct {
		AW, AH, MP float64
		Cap        int
		W, H       int
	} `json:"size"`
	Native []struct {
		Name  string `json:"name"`
		Scale int    `json:"scale"`
	} `json:"native"`
	UpscaleTarget []struct {
		W, H   int
		S      float64
		TW, TH int
	} `json:"upscale_target"`
	TelaParams []struct {
		Meta   map[string]any `json:"meta"`
		Params map[string]any `json:"params"`
	} `json:"tela_params"`
	G []struct {
		V float64 `json:"v"`
		S string  `json:"s"`
	} `json:"g"`
}

func loadFixture(t *testing.T) fixture {
	t.Helper()
	b, err := os.ReadFile("../../testdata/parity/media.json")
	if err != nil {
		t.Fatal(err)
	}
	var f fixture
	if err := json.Unmarshal(b, &f); err != nil {
		t.Fatal(err)
	}
	return f
}

func TestParityFrames(t *testing.T) {
	for _, c := range loadFixture(t).Frames {
		if got := FramesFor(c.S); got != c.For {
			t.Errorf("FramesFor(%v) = %d, want %d", c.S, got, c.For)
		}
		if got := FramesWithin(c.S); got != c.Within {
			t.Errorf("FramesWithin(%v) = %d, want %d", c.S, got, c.Within)
		}
	}
}

func TestParitySizeFor(t *testing.T) {
	f := loadFixture(t)
	if len(f.Size) < 500 {
		t.Fatalf("fixture has %d sizes", len(f.Size))
	}
	for _, c := range f.Size {
		w, h := SizeFor(c.AW, c.AH, c.MP, c.Cap)
		if w != c.W || h != c.H {
			t.Errorf("SizeFor(%v, %v, %v, %d) = %dx%d, want %dx%d", c.AW, c.AH, c.MP, c.Cap, w, h, c.W, c.H)
		}
	}
}

func TestParityNativeScale(t *testing.T) {
	for _, c := range loadFixture(t).Native {
		if got := NativeScale(c.Name); got != c.Scale {
			t.Errorf("NativeScale(%q) = %d, want %d", c.Name, got, c.Scale)
		}
	}
}

func TestParityUpscaleTarget(t *testing.T) {
	for _, c := range loadFixture(t).UpscaleTarget {
		w, h := UpscaleTarget(c.W, c.H, c.S)
		if w != c.TW || h != c.TH {
			t.Errorf("UpscaleTarget(%d, %d, %v) = %dx%d, want %dx%d", c.W, c.H, c.S, w, h, c.TW, c.TH)
		}
	}
}

func TestParityG(t *testing.T) {
	for _, c := range loadFixture(t).G {
		if got := G(c.V); got != c.S {
			t.Errorf("G(%v) = %q, want %q", c.V, got, c.S)
		}
	}
}

func TestParityTelaParams(t *testing.T) {
	for _, c := range loadFixture(t).TelaParams {
		b, _ := json.Marshal(TelaParamsOf(c.Meta))
		var got map[string]any
		json.Unmarshal(b, &got)
		if !reflect.DeepEqual(got, c.Params) {
			t.Errorf("TelaParamsOf(%v)\n got  %v\n want %v", c.Meta, got, c.Params)
		}
	}
}
