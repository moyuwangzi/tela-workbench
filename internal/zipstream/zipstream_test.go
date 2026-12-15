package zipstream

import (
	"archive/zip"
	"bytes"
	"io"
	"os"
	"path/filepath"
	"reflect"
	"testing"
)

func TestStream(t *testing.T) {
	dir := t.TempDir()
	big := bytes.Repeat([]byte("frame"), 1<<19) // 2.5 MB: several copy buffers
	p := filepath.Join(dir, "take.mp4")
	os.WriteFile(p, big, 0o644)
	var buf bytes.Buffer
	if err := Stream(&buf, []Entry{{Path: p, Name: "镜头 1.mp4"}, {Data: []byte(`{"a":1}`), Name: "film.json"}, {Data: []byte{}, Name: "empty"}}); err != nil {
		t.Fatal(err)
	}
	zr, err := zip.NewReader(bytes.NewReader(buf.Bytes()), int64(buf.Len()))
	if err != nil {
		t.Fatal(err)
	}
	want := map[string][]byte{"镜头 1.mp4": big, "film.json": []byte(`{"a":1}`), "empty": {}}
	if len(zr.File) != 3 {
		t.Fatalf("%d entries", len(zr.File))
	}
	for _, f := range zr.File {
		if f.Method != zip.Store {
			t.Errorf("%s compressed", f.Name)
		}
		rc, _ := f.Open()
		got, _ := io.ReadAll(rc)
		rc.Close()
		if !bytes.Equal(got, want[f.Name]) {
			t.Errorf("%s: %d bytes", f.Name, len(got))
		}
	}
	if err := Stream(io.Discard, []Entry{{Path: filepath.Join(dir, "gone"), Name: "x"}}); err == nil {
		t.Error("missing file gave no error")
	}
}

func TestNames(t *testing.T) {
	if got := SafeName(` a/b:c*?"<>|d. `, "x"); got != "a_b_c_d" {
		t.Errorf("SafeName = %q", got)
	}
	if got := SafeName(" .. ", "fallback"); got != "fallback" {
		t.Errorf("SafeName = %q", got)
	}
	got := Unique([]string{"a.mp4", "A.mp4", "a.mp4", "b", "b", "c.d.png", "c.d.png"})
	want := []string{"a.mp4", "A (2).mp4", "a (3).mp4", "b", "b (2)", "c.d.png", "c.d (2).png"}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("Unique = %v", got)
	}
	// urllib.parse.quote("浴室 测试&1+2.zip")
	if d := Disposition("浴室 测试&1+2.zip"); d != `attachment; filename="download.zip"; filename*=UTF-8''%E6%B5%B4%E5%AE%A4%20%E6%B5%8B%E8%AF%95%261%2B2.zip` {
		t.Errorf("Disposition = %s", d)
	}
}
