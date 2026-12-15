package legacy

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/moyuwangzi/tela-workbench/internal/model"
	"github.com/moyuwangzi/tela-workbench/internal/settings"
	"github.com/moyuwangzi/tela-workbench/internal/store"
)

func write(t *testing.T, path, text string) {
	t.Helper()
	os.MkdirAll(filepath.Dir(path), 0o755)
	if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestImport(t *testing.T) {
	old := t.TempDir()
	write(t, filepath.Join(old, "jobs.json"), `[
	 {"id":"a","recipe":"t2v","kind":"video","title":"A","params":{"prompt":"p","seconds":5,"inputs":{}},"status":"done",
	  "progress":100,"stage":"完成","error":"","output":"a.mp4","poster":"a.jpg","width":576,"height":1024,"duration":5.2,
	  "created":1.5,"started":2,"finished":3,"parent":null,"project":"p1","shot":"s1","starred":true,
	  "tela_request":{"seed":1},"slot":"fl2va","loras":[{"file":"x.safetensors","strength":1.0}]},
	 {"id":"b","recipe":"t2v","kind":"video","params":{},"status":"running","created":2,"cancel":true},
	 {"id":"c","recipe":"image","kind":"image","params":{},"status":"queued","created":3,"cancel":true,"origin":"frame_edit"}
	]`)
	write(t, filepath.Join(old, "library.json"), `{"actor":[{"id":"e1","name":"阿杰","note":"","items":[],"created":1,"updated":1}]}`)
	// a film from before the library: its character and voice cards with the same name become one actor
	write(t, filepath.Join(old, "projects", "p1.json"), `{"id":"p1","title":"老片","created":1,"updated":2,"rev":3,
	 "aspect":"9:16","quality":"standard","sound":"generate","style":"","story":"","logline":"",
	 "cards":[{"id":"c1","type":"image","src":"u:aaaaaaaaaaaaaaaa.png","name":"小雨","role":"character","note":"短发"},
	          {"id":"c2","type":"audio","src":"u:bbbbbbbbbbbbbbbb.wav","name":"小雨","role":"voice","note":""},
	          {"id":"c3","type":"image","src":"u:cccccccccccccccc.png","name":"水彩","role":"style","note":""}],
	 "shots":[{"id":"s1","title":"","seconds":4,"text":"","dialogue":"","cards":["c1","c3"],"refs":[],"link":"cut","prompt":"","chosen":null}],
	 "music":{"card":null,"volume":0.35}}`)
	write(t, filepath.Join(old, "projects", "p2.json"), `{"id":"p2","title":"新片","updated":5,"library_migrated":true,
	 "shots":[{"id":"s9","refs":[{"id":"e1","items":[]}]}]}`)
	write(t, filepath.Join(old, "uploads", "aaaaaaaaaaaaaaaa.png.json"), `{"kind":"image","width":10,"height":20,"original":"x.png"}`)
	write(t, filepath.Join(old, "uploads", "not-an-upload.json"), `{}`)
	write(t, filepath.Join(old, "settings.json"), `{"llm_provider":"local_llama","llm_model":"qwen"}`)
	write(t, filepath.Join(old, "engine.json"), `{"checkpoint":"old.safetensors","lora":"l.safetensors"}`)
	write(t, filepath.Join(old, "engine_loaded.json"), `{"slot":"fl2va","checkpoint":"old.safetensors","lora":"l.safetensors","styles":[]}`)

	db, err := store.Open(filepath.Join(t.TempDir(), "wb.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	r, err := Import(old, db)
	if err != nil {
		t.Fatal(err)
	}
	if r.Jobs != 3 || r.Interrupted != 1 || r.Projects != 2 || r.MovedCards != 2 || r.Library != 1 || r.Uploads != 1 || len(r.Problems) != 0 {
		t.Fatalf("report:\n%s", r)
	}

	a, _ := db.GetJob("a")
	if !a.Starred || a.Width != 576 || a.Project != "p1" || len(a.Loras) != 1 || a.TelaRequest["seed"] != 1.0 {
		t.Fatalf("job a: %+v", a)
	}
	b, _ := db.GetJob("b")
	if b.Status != model.Failed || b.CancelRequested {
		t.Fatalf("job b: %+v", b)
	}
	c, _ := db.GetJob("c")
	if c.Status != model.Queued || c.CancelRequested || c.Origin != "frame_edit" {
		t.Fatalf("job c: %+v", c)
	}

	p1, _ := db.GetProject("p1")
	if !p1.LibraryMigrated || len(p1.Cards) != 1 || p1.Cards[0].ID != "c3" {
		t.Fatalf("p1 cards: %+v", p1.Cards)
	}
	s := p1.Shots[0]
	if len(s.Cards) != 1 || s.Cards[0] != "c3" || len(s.Refs) != 1 || len(s.Refs[0].Items) != 1 {
		t.Fatalf("p1 shot: %+v", s)
	}
	lib, _ := db.GetLibrary()
	if len(lib["actor"]) != 2 {
		t.Fatalf("actors: %+v", lib["actor"])
	}
	moved := lib["actor"][1]
	if moved.Name != "小雨" || len(moved.Items) != 2 || moved.Items[0].Type != "image" || moved.Note != "短发" || moved.FromProject != "p1" {
		t.Fatalf("moved actor: %+v", moved)
	}
	if len(p1.Cast["actor"]) != 1 || p1.Cast["actor"][0] != moved.ID {
		t.Fatalf("p1 cast: %+v", p1.Cast)
	}
	p2, _ := db.GetProject("p2")
	if len(p2.Cast["actor"]) != 1 || p2.Cast["actor"][0] != "e1" {
		t.Fatalf("p2 cast: %+v", p2.Cast)
	}

	st := settings.Store{DB: db}
	if p, _ := st.ActiveProfile(); p.Model != "qwen" {
		t.Fatalf("llm: %+v", p)
	}
	e, _ := st.Engine()
	if e["ref2va"].Checkpoint != "old.safetensors" || e["fl2va"].Lora != "l.safetensors" {
		t.Fatalf("engine: %+v", e)
	}
	if st.Loaded().Checkpoint != "old.safetensors" {
		t.Fatal("loaded")
	}

	again, err := Import(old, db)
	if err != nil || again.Jobs != 0 || again.JobsSkipped != 3 || again.ProjectsSkipped != 2 || again.Library != 0 || again.Uploads != 0 {
		t.Fatalf("second import:\n%s %v", again, err)
	}
}
