package store

import (
	"encoding/json"
	"os"
	"path/filepath"
	"sync"
	"testing"

	"github.com/moyuwangzi/tela-workbench/internal/model"
)

func open(t *testing.T) *DB {
	t.Helper()
	db, err := Open(filepath.Join(t.TempDir(), "wb.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	return db
}

func job(id string, created float64, status string) *model.Job {
	return &model.Job{ID: id, Recipe: "t2v", Kind: "video", Status: status, Created: created,
		Params: model.Params{"prompt": "x", "seconds": 5.0}}
}

func TestJobsLifecycle(t *testing.T) {
	db := open(t)
	for i, id := range []string{"a", "b", "c"} {
		j := job(id, float64(i+1), model.Queued)
		if id == "c" {
			j.Project = "p1"
		}
		if err := db.InsertJob(j); err != nil {
			t.Fatal(err)
		}
	}
	list, _ := db.ListJobs("", 10)
	if len(list) != 3 || list[0].ID != "c" {
		t.Fatalf("list order: %v", ids(list))
	}
	if l, _ := db.ListJobs("p1", 10); len(l) != 1 || l[0].ID != "c" {
		t.Fatalf("project filter: %v", ids(l))
	}

	a, _ := db.GetJob("a")
	ok, err := db.Claim(a)
	if !ok || err != nil {
		t.Fatalf("claim: %v %v", ok, err)
	}
	if ok, _ := db.Claim(a); ok {
		t.Fatal("claimed twice")
	}

	// web stars and cancels while the runner saves progress: neither overwrites the other
	if _, err := db.ToggleStar("a"); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Cancel("a", func(*model.Job) { t.Fatal("running job treated as queued") }); err != nil {
		t.Fatal(err)
	}
	a.Status, a.Progress, a.Starred = model.Running, 50, false
	db.SaveJob(a)
	got, _ := db.GetJob("a")
	if !got.Starred || !got.CancelRequested || got.Progress != 50 {
		t.Fatalf("flags lost: %+v", got)
	}
	if !db.CancelRequested("a") {
		t.Fatal("cancel flag not seen")
	}

	b, err := db.Cancel("b", func(j *model.Job) { j.Status, j.Stage = model.Cancelled, "已取消" })
	if err != nil || b.Status != model.Cancelled || b.Stage != "已取消" {
		t.Fatalf("cancel queued: %+v %v", b, err)
	}
	if n, _ := db.CountActive(); n != 2 {
		t.Fatalf("active = %d", n)
	}
	queued, _ := db.JobsWithStatus(model.Queued)
	if len(queued) != 1 || queued[0].ID != "c" {
		t.Fatalf("queued: %v", ids(queued))
	}

	db.DeleteJob("c")
	c := job("c", 3, model.Running)
	db.SaveJob(c) // a save after delete must not bring it back
	if _, err := db.GetJob("c"); err != ErrNotFound {
		t.Fatalf("deleted job came back: %v", err)
	}
}

func TestJobJSONShape(t *testing.T) {
	db := open(t)
	j := job("x", 1, model.Queued)
	db.InsertJob(j)
	got, _ := db.GetJob("x")
	b, _ := json.Marshal(got)
	var m map[string]any
	json.Unmarshal(b, &m)
	for _, k := range []string{"parent", "project", "shot", "width", "started", "finished", "tela_request", "slot", "loras"} {
		if v, ok := m[k]; !ok || v != nil {
			t.Errorf("%s = %v (present %v), want null", k, v, ok)
		}
	}
	if _, ok := m["origin"]; ok {
		t.Error("empty origin written")
	}
}

func TestConcurrentWriters(t *testing.T) {
	db := open(t)
	db.InsertJob(job("j", 1, model.Running))
	var wg sync.WaitGroup
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			for k := 0; k < 25; k++ {
				if i%2 == 0 {
					if _, err := db.ToggleStar("j"); err != nil {
						t.Error(err)
					}
				} else {
					j, _ := db.GetJob("j")
					j.Progress = float64(k)
					if err := db.SaveJob(j); err != nil {
						t.Error(err)
					}
				}
			}
		}(i)
	}
	wg.Wait()
	got, _ := db.GetJob("j")
	if got.Starred { // 4 goroutines × 25 toggles = even
		t.Error("lost a star toggle")
	}
}

func TestProjectsAndLibrary(t *testing.T) {
	db := open(t)
	p := &model.Project{ID: "p1", Title: "片", Updated: 2}
	db.PutProject(p)
	db.PutProject(&model.Project{ID: "p2", Title: "B", Updated: 3})
	got, err := db.GetProject("p1")
	if err != nil || got.Title != "片" || got.Cards == nil || got.Cast["actor"] == nil {
		t.Fatalf("project: %+v %v", got, err)
	}
	list, _ := db.ListProjects()
	if len(list) != 2 || list[0].ID != "p2" {
		t.Fatal("project order")
	}

	err = db.UpdateLibrary(func(lib Library) error {
		lib["actor"] = append(lib["actor"], &model.Entry{ID: "e1", Name: "小雨"}, &model.Entry{ID: "e2", Name: "阿杰"})
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	db.UpdateLibrary(func(lib Library) error {
		lib["actor"][0], lib["actor"][1] = lib["actor"][1], lib["actor"][0]
		return nil
	})
	lib, _ := db.GetLibrary()
	if len(lib["actor"]) != 2 || lib["actor"][0].ID != "e2" || lib["scene"] == nil {
		t.Fatalf("library: %+v", lib)
	}
}

func TestSettingsAndUploads(t *testing.T) {
	db := open(t)
	var v map[string]any
	if found, _ := db.GetSetting("engine", &v); found {
		t.Fatal("found unsaved setting")
	}
	db.PutSetting("engine", map[string]any{"a": 1})
	if found, _ := db.GetSetting("engine", &v); !found || v["a"] != 1.0 {
		t.Fatalf("setting: %v", v)
	}
	db.PutUpload("abc.png", map[string]any{"kind": "image", "width": 10})
	info, err := db.GetUpload("abc.png")
	if err != nil || info["width"] != 10.0 {
		t.Fatalf("upload: %v %v", info, err)
	}
	if _, err := db.GetUpload("none"); err != ErrNotFound {
		t.Fatal("missing upload")
	}
}

func ids(js []*model.Job) []string {
	var out []string
	for _, j := range js {
		out = append(out, j.ID)
	}
	return out
}

// the database holds API keys: owner-only, including a file an earlier version left readable
func TestDatabaseIsPrivate(t *testing.T) {
	path := filepath.Join(t.TempDir(), "wb.db")
	for _, p := range []string{path, path + "-wal"} {
		if err := os.WriteFile(p, nil, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	db, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if err := db.PutSetting("probe", "x"); err != nil {
		t.Fatal(err)
	}
	for _, p := range []string{path, path + "-wal", path + "-shm"} {
		st, err := os.Stat(p)
		if err != nil {
			continue // -shm may not exist yet
		}
		if mode := st.Mode().Perm(); mode != 0o600 {
			t.Errorf("%s: mode %o, want 600", filepath.Base(p), mode)
		}
	}
}
