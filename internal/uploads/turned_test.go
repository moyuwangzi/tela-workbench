package uploads

import (
	"path/filepath"
	"testing"

	"github.com/moyuwangzi/tela-workbench/internal/media"
	"github.com/moyuwangzi/tela-workbench/internal/store"
	"github.com/moyuwangzi/tela-workbench/internal/testutil"
)

// A photo uploaded before the workbench read how it is turned has its sides swapped in the database.
func TestInfoOfTurnedPhoto(t *testing.T) {
	dir := t.TempDir()
	db, err := store.Open(filepath.Join(dir, "t.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	s := Service{Dir: dir, DB: db, Media: &media.Tools{}}
	testutil.Photo(t, filepath.Join(dir, "a.jpg"), 64, 32, 6)
	db.PutUpload("a.jpg", map[string]any{"kind": "image", "width": 64, "height": 32, "original": "x.jpg"})
	for range 2 {
		info, err := s.Info("a.jpg")
		if err != nil || info["width"] != 32.0 || info["height"] != 64.0 || info["original"] != "x.jpg" {
			t.Fatalf("%v %v", info, err)
		}
	}
	if saved, _ := db.GetUpload("a.jpg"); saved["width"] != 32.0 {
		t.Errorf("not saved: %v", saved)
	}
}
