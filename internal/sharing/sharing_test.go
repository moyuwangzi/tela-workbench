package sharing

import (
	"archive/zip"
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"github.com/moyuwangzi/tela-workbench/internal/director"
	"github.com/moyuwangzi/tela-workbench/internal/jobs"
	"github.com/moyuwangzi/tela-workbench/internal/media"
	"github.com/moyuwangzi/tela-workbench/internal/model"
	"github.com/moyuwangzi/tela-workbench/internal/refs"
	"github.com/moyuwangzi/tela-workbench/internal/store"
	"github.com/moyuwangzi/tela-workbench/internal/testutil"
	"github.com/moyuwangzi/tela-workbench/internal/uploads"
	"github.com/moyuwangzi/tela-workbench/internal/zipstream"
)

func copyFile(t *testing.T, src, dst string) {
	b, err := os.ReadFile(src)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(dst, b, 0o644); err != nil {
		t.Fatal(err)
	}
}

func setup(t *testing.T) *Service {
	ffmpeg, err := exec.LookPath("ffmpeg")
	if dir := os.Getenv("TEST_FFMPEG_DIR"); dir != "" {
		ffmpeg, err = filepath.Join(dir, "ffmpeg"), nil
	}
	if err != nil {
		t.Skip("no ffmpeg")
	}
	root := t.TempDir()
	roots := refs.Roots{Uploads: filepath.Join(root, "uploads"), Outputs: filepath.Join(root, "outputs"), Derived: filepath.Join(root, "derived")}
	tmp := filepath.Join(root, "tmp")
	for _, d := range []string{roots.Uploads, roots.Outputs, roots.Derived, tmp} {
		os.MkdirAll(d, 0o755)
	}
	db, err := store.Open(filepath.Join(root, "wb.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	tools := &media.Tools{Dir: filepath.Dir(ffmpeg)}
	films := director.Service{DB: db, Refs: roots}
	return &Service{DB: db, Refs: roots, Tmp: tmp, Director: films, Uploads: uploads.Service{Dir: roots.Uploads, DB: db, Media: tools},
		Jobs: &jobs.Service{DB: db, Media: tools, Outputs: roots.Outputs, Derived: roots.Derived}}
}

func writeZip(t *testing.T, entries []zipstream.Entry) string {
	p := filepath.Join(t.TempDir(), "film.zip")
	f, _ := os.Create(p)
	if err := zipstream.Stream(f, entries); err != nil {
		t.Fatal(err)
	}
	f.Close()
	return p
}

func TestExportImportRoundTrip(t *testing.T) {
	s := setup(t)
	mdir := filepath.Join(testutil.Testdata(), "parity", "media")
	pic, err := s.Uploads.StoreFile(filepath.Join(mdir, "pic_916.png"), "girl.png")
	if err != nil {
		t.Fatal(err)
	}
	ref := pic["ref"].(string)
	entry := &model.Entry{ID: "a1", Name: "Lily", Items: []model.Item{{ID: "i1", Type: "image", Src: ref, Label: "front"}}}
	s.DB.UpdateLibrary(func(lib store.Library) error { lib["actor"] = append(lib["actor"], entry); return nil })

	doc, _ := s.Director.New("短片")
	copyFile(t, filepath.Join(mdir, "clip_5s.mp4"), filepath.Join(s.Refs.Outputs, "251201-100000-aaaa.mp4"))
	copyFile(t, filepath.Join(mdir, "pic_916.png"), filepath.Join(s.Refs.Outputs, "251201-100000-aaaa.jpg"))
	take := &model.Job{ID: "251201-100000-aaaa", Recipe: "t2v", Kind: "video", Status: model.Done, Output: "251201-100000-aaaa.mp4",
		Poster: "251201-100000-aaaa.jpg", Project: model.OptStr(doc.ID), Shot: "s1", Created: 1,
		Params:      model.Params{"prompt": "p", "inputs": map[string]any{"refs": []any{ref, "u:gone.png"}}},
		TelaRequest: map[string]any{"model": "/abs/path/x.safetensors", "seed": 5.0, "loras": []any{"a"}, "prompt": "secret path"}}
	if err := s.DB.InsertJob(take); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Director.Save(doc.ID, map[string]any{"title": "短片", "rev": doc.Rev, "board": ref,
		"cards": []any{map[string]any{"id": "c1", "type": "image", "src": ref, "name": "Look", "role": "style"}},
		"cast":  map[string]any{"actor": []any{"a1"}},
		"shots": []any{map[string]any{"id": "s1", "seconds": 4, "text": "t", "chosen": take.ID, "board": ref,
			"refs": []any{map[string]any{"id": "a1", "items": []any{"i1"}}},
			"keys": []any{map[string]any{"src": ref, "pos": "first"}, map[string]any{"src": ref, "pos": "mid", "at": 2.0}}}}}); err != nil {
		t.Fatal(err)
	}

	entries, name, err := s.Export(doc.ID, false)
	if err != nil {
		t.Fatal(err)
	}
	if name != "短片.tela-film.zip" {
		t.Errorf("name %q", name)
	}
	zp := writeZip(t, entries)
	zr, _ := zip.OpenReader(zp)
	var names []string
	for _, f := range zr.File {
		names = append(names, f.Name)
	}
	zr.Close()
	want := []string{"manifest.json", "project.json", "library.json", "takes.json", "media/" + pic["name"].(string),
		"takes/251201-100000-aaaa.mp4", "takes/251201-100000-aaaa.jpg"}
	if len(names) != len(want) {
		t.Fatalf("zip has %v, want %v", names, want)
	}

	row, err := s.Import(zp)
	if err != nil {
		t.Fatal(err)
	}
	if row.Title != "短片（导入）" || row.Shots != 1 || row.ID == doc.ID {
		t.Errorf("row %+v", row)
	}
	got, _ := s.Director.Load(row.ID)
	lib, _ := s.DB.GetLibrary()
	if len(lib["actor"]) != 1 { // the identical actor is reused, not copied
		t.Errorf("library has %d actors", len(lib["actor"]))
	}
	if got.Cast["actor"][0] != "a1" || got.Shots[0].Refs[0].ID != "a1" || got.Shots[0].Refs[0].Items[0] != "i1" || got.Cards[0].Src != ref || got.Board != ref || got.Shots[0].Board != ref {
		t.Errorf("references not mapped: %+v", got)
	}
	if k := got.Shots[0].Keys; len(k) != 2 || k[0].Src != ref || k[1].Pos != "mid" || k[1].At != 2 {
		t.Errorf("keyframes not carried: %+v", k)
	}
	takes, _ := s.DB.ListJobs(row.ID, 10)
	if len(takes) != 1 {
		t.Fatalf("%d takes", len(takes))
	}
	j := takes[0]
	if j.ID == take.ID || string(got.Shots[0].Chosen) != j.ID || j.Origin != "import" || j.Poster != j.ID+".jpg" {
		t.Errorf("take %+v, chosen %q", j, got.Shots[0].Chosen)
	}
	if j.TelaRequest["model"] != "x.safetensors" || j.TelaRequest["prompt"] != nil || j.TelaRequest["loras"] != nil {
		t.Errorf("tela_request not cleaned: %v", j.TelaRequest)
	}
	if in := j.Params["inputs"].(map[string]any)["refs"].([]any); len(in) != 1 || in[0] != ref {
		t.Errorf("inputs %v", in)
	}
	for _, f := range []string{j.Output, j.Poster} {
		if _, err := os.Stat(filepath.Join(s.Refs.Outputs, f)); err != nil {
			t.Error(err)
		}
	}
	if left, _ := os.ReadDir(s.Tmp); len(left) != 0 {
		t.Errorf("work folder left: %v", left)
	}

	// a package whose takes.json is broken: nothing is left behind
	before, _ := s.Director.Listing()
	entries[3] = zipstream.Entry{Data: []byte("[{"), Name: "takes.json"}
	if _, err := s.Import(writeZip(t, entries)); err == nil {
		t.Fatal("broken takes.json imported")
	}
	after, _ := s.Director.Listing()
	if len(after) != len(before) {
		t.Errorf("films %d → %d after a failed import", len(before), len(after))
	}
}
