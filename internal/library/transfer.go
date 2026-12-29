package library

// 导出 / 导入: cards travel as a zip, library.json (names, notes, which file is which) plus their pictures and
// sounds, so they can move to another workbench (or back after a reinstall). Imported files become uploads
// (content-addressed: the same picture is stored once), then the cards are made from them.

import (
	"archive/zip"
	"encoding/json"
	"fmt"
	"io"
	"path"
	"path/filepath"
	"strings"
	"time"

	"github.com/moyuwangzi/tela-workbench/internal/apperr"
	"github.com/moyuwangzi/tela-workbench/internal/model"
	"github.com/moyuwangzi/tela-workbench/internal/zipstream"
)

// Format names the manifest's kind of file; Version is its layout.
const (
	Format   = "tela-workbench-library"
	Version  = 1
	Manifest = "library.json"
)

// Import limits: a card file is small; these only stop a broken or hostile zip.
const (
	MaxImportEntries  = 500
	maxManifestBytes  = 4 << 20
	MaxImportZipBytes = 8 << 30
)

// Pack is library.json.
type Pack struct {
	Format   string      `json:"format"`
	Version  int         `json:"version"`
	Exported string      `json:"exported"`
	Entries  []PackEntry `json:"entries"`
}

// PackEntry is one card in a pack.
type PackEntry struct {
	Kind  string     `json:"kind"`
	Name  string     `json:"name"`
	Note  string     `json:"note"`
	Items []PackItem `json:"items"`
}

// PackItem is one file of a card: File is its path inside the zip.
type PackItem struct {
	Type  string `json:"type"`
	Label string `json:"label"`
	File  string `json:"file"`
}

// Export is the zip of a kind's cards: those ids in the page's order, or all of them when ids is empty.
// Files that are gone from disk are left out of their card. name is the zip's file name.
func (s Service) Export(kind string, ids []string) (entries []zipstream.Entry, name string, err error) {
	if err := checkKind(kind); err != nil {
		return nil, "", err
	}
	lib, err := s.DB.GetLibrary()
	if err != nil {
		return nil, "", err
	}
	want := map[string]bool{}
	for _, id := range ids {
		want[id] = true
	}
	var picked []*model.Entry
	for _, e := range lib[kind] {
		if len(ids) == 0 || want[e.ID] {
			picked = append(picked, e)
		}
	}
	if len(picked) == 0 {
		return nil, "", apperr.User("没有可导出的%s", KindName[kind])
	}
	pack := Pack{Format: Format, Version: Version, Exported: time.Now().Format(time.RFC3339), Entries: []PackEntry{}}
	dirs := make([]string, len(picked))
	for i, e := range picked {
		dirs[i] = zipstream.SafeName(e.Name, KindName[kind])
	}
	dirs = zipstream.Unique(dirs)
	for i, e := range picked {
		pe := PackEntry{Kind: kind, Name: e.Name, Note: e.Note, Items: []PackItem{}}
		for j, it := range e.Items {
			src, err := s.Refs.Resolve(it.Src)
			if err != nil {
				continue // the file was deleted: the card goes without it
			}
			file := fmt.Sprintf("%s/%02d%s", dirs[i], j+1, strings.ToLower(filepath.Ext(src)))
			pe.Items = append(pe.Items, PackItem{Type: it.Type, Label: it.Label, File: file})
			entries = append(entries, zipstream.Entry{Path: src, Name: file})
		}
		pack.Entries = append(pack.Entries, pe)
	}
	doc, err := json.MarshalIndent(pack, "", "  ")
	if err != nil {
		return nil, "", err
	}
	entries = append([]zipstream.Entry{{Data: doc, Name: Manifest}}, entries...)
	if len(picked) == 1 {
		name = fmt.Sprintf("%s_%s.zip", KindName[kind], dirs[0])
	} else {
		name = fmt.Sprintf("%s_%d个.zip", KindName[kind], len(picked))
	}
	return entries, name, nil
}

// Imported is what an import answers: how many cards of each kind were added, and how many were already
// here (same kind, name, note and files) and so skipped.
type Imported struct {
	Added    map[string]int `json:"added"`
	Skipped  int            `json:"skipped"`
	Problems []string       `json:"problems"`
}

// StoreFunc keeps one file of a card as an upload and gives its ref ("u:<hash>.png").
type StoreFunc func(r io.Reader, name string) (ref string, err error)

// Import adds the cards of an exported zip (at zipPath) to the library, each under the kind it was
// exported from, after the ones already there. A card whose file is missing or refused is added without it
// (and said so in Problems).
func (s Service) Import(zipPath string, store StoreFunc) (Imported, error) {
	out := Imported{Added: map[string]int{}, Problems: []string{}}
	zr, err := zip.OpenReader(zipPath)
	if err != nil {
		return out, apperr.User("这不是导出的卡片文件（要 .zip）")
	}
	defer zr.Close()
	files := map[string]*zip.File{}
	for _, f := range zr.File {
		files[path.Clean(f.Name)] = f
	}
	mf := files[Manifest]
	if mf == nil {
		return out, apperr.User("压缩包里没有 %s，不是工作台导出的卡片", Manifest)
	}
	var pack Pack
	if err := readJSON(mf, &pack); err != nil {
		return out, apperr.User("%s 读不了：%v", Manifest, err)
	}
	if pack.Format != Format {
		return out, apperr.User("压缩包里没有 %s，不是工作台导出的卡片", Manifest)
	}
	if pack.Version > Version {
		return out, apperr.User("这个文件来自更新版本的工作台，请先更新工作台再导入")
	}
	if len(pack.Entries) > MaxImportEntries {
		return out, apperr.User("一次最多导入 %d 张卡片", MaxImportEntries)
	}
	lib, err := s.DB.GetLibrary()
	if err != nil {
		return out, err
	}
	have := map[string]bool{}
	for kind, list := range lib {
		for _, e := range list {
			have[sameKey(kind, e)] = true
		}
	}
	for _, pe := range pack.Entries {
		if _, ok := KindName[pe.Kind]; !ok {
			out.Problems = append(out.Problems, fmt.Sprintf("「%s」的类型不认识，跳过了", pe.Name))
			continue
		}
		in := EntryIn{Name: pe.Name, Note: pe.Note, Items: []ItemIn{}}
		for _, it := range pe.Items {
			if len(in.Items) >= MaxItems {
				break
			}
			f := files[path.Clean(it.File)]
			if f == nil || it.File == "" {
				out.Problems = append(out.Problems, fmt.Sprintf("「%s」少了文件 %s", pe.Name, it.File))
				continue
			}
			ref, err := storeZipped(f, store)
			if err != nil {
				out.Problems = append(out.Problems, fmt.Sprintf("「%s」的 %s：%s", pe.Name, it.File, apperr.Message(err)))
				continue
			}
			in.Items = append(in.Items, ItemIn{Src: ref, Label: it.Label})
		}
		cleaned, err := s.clean(pe.Kind, in, nil)
		if err != nil {
			out.Problems = append(out.Problems, fmt.Sprintf("「%s」：%s", pe.Name, apperr.Message(err)))
			continue
		}
		if key := sameKey(pe.Kind, cleaned); have[key] {
			out.Skipped++
			continue
		} else {
			have[key] = true
		}
		if _, err := s.Create(pe.Kind, in); err != nil {
			out.Problems = append(out.Problems, fmt.Sprintf("「%s」：%s", pe.Name, apperr.Message(err)))
			continue
		}
		out.Added[pe.Kind]++
	}
	return out, nil
}

// sameKey says when two cards are the same: kind, name, note and the same files in the same order.
func sameKey(kind string, e *model.Entry) string {
	parts := []string{kind, e.Name, e.Note}
	for _, it := range e.Items {
		parts = append(parts, it.Src+"|"+it.Label)
	}
	return strings.Join(parts, "\x00")
}

func readJSON(f *zip.File, v any) error {
	rc, err := f.Open()
	if err != nil {
		return err
	}
	defer rc.Close()
	b, err := io.ReadAll(io.LimitReader(rc, maxManifestBytes+1))
	if err != nil {
		return err
	}
	if len(b) > maxManifestBytes {
		return fmt.Errorf("太大")
	}
	return json.Unmarshal(b, v)
}

// storeZipped keeps one file of the zip as an upload (the upload store checks its type and size).
func storeZipped(f *zip.File, store StoreFunc) (string, error) {
	rc, err := f.Open()
	if err != nil {
		return "", err
	}
	defer rc.Close()
	return store(rc, path.Base(f.Name))
}
