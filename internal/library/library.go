// Package library is the 资料库: actors, scenes and props shared by every film.
//
// An entry is one person / place / object with any number of reference files, e.g. an actor with a setting
// sheet per outfit plus a voice sample. A storyboard shot ticks the entries that appear in it and, per entry,
// which of its files to send this time (shot.refs = [{id, items}]).
package library

import (
	"fmt"
	"strings"

	"github.com/moyuwangzi/tela-workbench/internal/apperr"
	"github.com/moyuwangzi/tela-workbench/internal/media"
	"github.com/moyuwangzi/tela-workbench/internal/model"
	"github.com/moyuwangzi/tela-workbench/internal/refs"
	"github.com/moyuwangzi/tela-workbench/internal/store"
	"github.com/moyuwangzi/tela-workbench/internal/textutil"
)

// KindName is what each kind is called on the page.
var KindName = map[string]string{"actor": "演员", "scene": "场景", "prop": "道具"}

// Role is what a file of an entry is to the model (the director's card roles); kind/type pairs not
// listed are not allowed.
var Role = map[[2]string]string{
	{"actor", "image"}: "character", {"actor", "audio"}: "voice",
	{"scene", "image"}: "scene", {"scene", "audio"}: "sound",
	{"prop", "image"}: "prop",
}

// MaxItems bounds the files of one entry.
const MaxItems = 24

// Service reads and changes the library.
type Service struct {
	DB   *store.DB
	Refs refs.Roots
}

// ItemIn is one file of an entry as the page sends it.
type ItemIn struct {
	ID    string `json:"id"`
	Src   string `json:"src"`
	Label string `json:"label"`
}

// EntryIn is an entry as the page sends it.
type EntryIn struct {
	Name  string   `json:"name"`
	Note  string   `json:"note"`
	Items []ItemIn `json:"items"`
}

// ItemOut is a file of an entry with the URL the page loads it from.
type ItemOut struct {
	model.Item
	URL string `json:"url"`
}

// EntryOut is an entry as the page gets it.
type EntryOut struct {
	model.Entry
	Items []ItemOut `json:"items"`
	Used  *int      `json:"used,omitempty"` // in the listing: how many shots tick it
}

func checkKind(kind string) error {
	if _, ok := KindName[kind]; !ok {
		return apperr.User("未知的资料类型")
	}
	return nil
}

func withURLs(e *model.Entry) EntryOut {
	out := EntryOut{Entry: *e, Items: []ItemOut{}}
	for _, it := range e.Items {
		out.Items = append(out.Items, ItemOut{Item: it, URL: refs.URL(it.Src)})
	}
	return out
}

// Listing is every entry by kind with its URLs and how many shots tick it.
func (s Service) Listing() (map[string][]EntryOut, error) {
	lib, err := s.DB.GetLibrary()
	if err != nil {
		return nil, err
	}
	use, err := s.Usage()
	if err != nil {
		return nil, err
	}
	out := map[string][]EntryOut{}
	for _, k := range model.LibraryKinds {
		out[k] = []EntryOut{}
		for _, e := range lib[k] {
			eo := withURLs(e)
			n := use[e.ID]
			eo.Used = &n
			out[k] = append(out[k], eo)
		}
	}
	return out, nil
}

// Get finds an entry and its kind.
func (s Service) Get(id string) (string, *model.Entry, error) {
	lib, err := s.DB.GetLibrary()
	if err != nil {
		return "", nil, err
	}
	for _, k := range model.LibraryKinds {
		for _, e := range lib[k] {
			if e.ID == id {
				return k, e, nil
			}
		}
	}
	return "", nil, nil
}

func (s Service) clean(kind string, in EntryIn, cur *model.Entry) (*model.Entry, error) {
	items := []model.Item{}
	seen := map[string]bool{}
	list := in.Items
	if len(list) > MaxItems {
		list = list[:MaxItems]
	}
	for _, it := range list {
		src := textutil.Trunc(it.Src, 200)
		path, err := s.Refs.Resolve(src) // must point at an existing upload or result
		if err != nil {
			return nil, err
		}
		typ := media.KindOf(path)
		if _, ok := Role[[2]string{kind, typ}]; !ok {
			what := "图片或声音"
			if kind == "prop" {
				what = "图片"
			}
			return nil, apperr.User("%s只能放%s", KindName[kind], what)
		}
		iid := textutil.Trunc(it.ID, 16)
		if iid == "" {
			iid = textutil.HexID(8)
		}
		if seen[iid] {
			iid = textutil.HexID(8)
		}
		seen[iid] = true
		items = append(items, model.Item{ID: iid, Type: typ, Src: src, Label: textutil.Trunc(it.Label, 30)})
	}
	now := textutil.Now()
	e := &model.Entry{ID: textutil.HexID(8), Created: now, Updated: now, Items: items,
		Name: textutil.Trunc(strings.TrimSpace(in.Name), 30), Note: textutil.Trunc(in.Note, 600)}
	if e.Name == "" {
		e.Name = "新" + KindName[kind]
	}
	if cur != nil {
		e.ID, e.FromProject = cur.ID, cur.FromProject
		if cur.Created != 0 {
			e.Created = cur.Created
		}
	}
	return e, nil
}

// Create adds an entry at the end of its kind.
func (s Service) Create(kind string, in EntryIn) (EntryOut, error) {
	if err := checkKind(kind); err != nil {
		return EntryOut{}, err
	}
	var entry *model.Entry
	err := s.DB.UpdateLibrary(func(lib store.Library) error {
		e, err := s.clean(kind, in, nil)
		if err != nil {
			return err
		}
		entry = e
		lib[kind] = append(lib[kind], e)
		return nil
	})
	if err != nil {
		return EntryOut{}, err
	}
	return withURLs(entry), nil
}

// Save replaces an entry's name, note and files.
func (s Service) Save(kind, id string, in EntryIn) (EntryOut, error) {
	if err := checkKind(kind); err != nil {
		return EntryOut{}, err
	}
	var entry *model.Entry
	err := s.DB.UpdateLibrary(func(lib store.Library) error {
		for i, cur := range lib[kind] {
			if cur.ID == id {
				e, err := s.clean(kind, in, cur)
				if err != nil {
					return err
				}
				lib[kind][i], entry = e, e
				return nil
			}
		}
		return apperr.User("这个%s不存在（可能已被删除）", KindName[kind])
	})
	if err != nil {
		return EntryOut{}, err
	}
	return withURLs(entry), nil
}

// Reorder puts the entries of a kind in the given order; ones not named go to the end, in their order.
func (s Service) Reorder(kind string, ids []string) error {
	if err := checkKind(kind); err != nil {
		return err
	}
	return s.DB.UpdateLibrary(func(lib store.Library) error {
		pos := map[string]int{}
		for i, id := range ids {
			pos[id] = i
		}
		at := func(e *model.Entry) int {
			if p, ok := pos[e.ID]; ok {
				return p
			}
			return len(pos)
		}
		list := lib[kind]
		// stable insertion sort, like Python's sort with a key
		for i := 1; i < len(list); i++ {
			for j := i; j > 0 && at(list[j]) < at(list[j-1]); j-- {
				list[j], list[j-1] = list[j-1], list[j]
			}
		}
		return nil
	})
}

// Delete removes an entry. Shots that ticked it simply lose it: refs to missing entries are dropped when
// a shot renders.
func (s Service) Delete(kind, id string) error {
	if err := checkKind(kind); err != nil {
		return err
	}
	return s.DB.UpdateLibrary(func(lib store.Library) error {
		out := lib[kind][:0]
		for _, e := range lib[kind] {
			if e.ID != id {
				out = append(out, e)
			}
		}
		lib[kind] = out
		return nil
	})
}

// Usage counts, per entry id, the storyboard shots that tick it.
func (s Service) Usage() (map[string]int, error) {
	projects, err := s.DB.ListProjects()
	if err != nil {
		return nil, err
	}
	use := map[string]int{}
	for _, p := range projects {
		for _, sh := range p.Shots {
			for _, r := range sh.Refs {
				use[r.ID]++
			}
		}
	}
	return use, nil
}

// CleanCast keeps only entries that still exist, in the order given, without repeats.
func CleanCast(lib store.Library, cast map[string][]string) map[string][]string {
	out := map[string][]string{}
	for _, k := range model.LibraryKinds {
		have := map[string]bool{}
		for _, e := range lib[k] {
			have[e.ID] = true
		}
		seen := []string{}
		dup := map[string]bool{}
		for _, id := range cast[k] {
			if have[id] && !dup[id] {
				dup[id] = true
				seen = append(seen, id)
			}
		}
		out[k] = seen
	}
	return out
}

// Material is a library file as a director card: {id, type, src, name, role, note, entry}.
type Material struct {
	ID    string `json:"id"`
	Type  string `json:"type"`
	Src   string `json:"src"`
	Name  string `json:"name"`
	Role  string `json:"role"`
	Note  string `json:"note"`
	Entry string `json:"entry,omitempty"`
}

// VoicePicture is the picture that goes with a shot's reference voices when none is ticked under 出场: one of its
// keyframes (the opening, else one in between, else the closing one), sent as a reference too, so the voice has a
// person to belong to. A shot that carries on from the one before and has none of its own uses the last frame of
// that shot; it only exists once the job runs, so Src is empty then and the runner fills it in. The render and the
// prompt both ask here, which keeps the picture numbers the same. ok is false when the shot has no picture at all,
// and when it has a sketch: that is a reference already, so the voice does not need another.
func VoicePicture(shot *model.Shot, chained, extend bool) (pic Material, ok bool) {
	if shot.Board != "" {
		return Material{}, false
	}
	first, last, mids := shot.Keyframes(chained, extend)
	src := first
	if src == "" && len(mids) > 0 {
		src = mids[0].Src
	}
	if src == "" {
		src = last
	}
	if src == "" {
		return Material{Type: "image", Name: "end of the previous shot",
			Note: "shows who is there and where as this shot begins; the reference voice belongs to a person in it"}, chained
	}
	return Material{Type: "image", Src: src, Name: "keyframe of this shot",
		Note: "shows who appears and where; the reference voice belongs to a person in it"}, true
}

// ResolveRefs turns a shot's ticked entries into card-like materials, in tick order.
func ResolveRefs(lib store.Library, picks []model.ShotRef) []Material {
	type hit struct {
		kind string
		e    *model.Entry
	}
	byID := map[string]hit{}
	for _, k := range model.LibraryKinds {
		for _, e := range lib[k] {
			byID[e.ID] = hit{k, e}
		}
	}
	out := []Material{}
	for _, r := range picks {
		h, ok := byID[r.ID]
		if !ok {
			continue
		}
		items := map[string]model.Item{}
		for _, it := range h.e.Items {
			items[it.ID] = it
		}
		for _, iid := range r.Items {
			it, ok := items[iid]
			if !ok {
				continue
			}
			label := h.e.Name
			if it.Label != "" {
				label += "（" + it.Label + "）"
			}
			out = append(out, Material{ID: h.e.ID + "/" + it.ID, Type: it.Type, Src: it.Src, Name: label,
				Role: Role[[2]string{h.kind, it.Type}], Note: h.e.Note, Entry: h.e.ID})
		}
	}
	return out
}

// DefaultItems is what ticking an entry selects before the user picks: its first picture (and first voice).
func DefaultItems(e *model.Entry) []string {
	out := []string{}
	for _, typ := range []string{"image", "audio"} {
		for _, it := range e.Items {
			if it.Type == typ {
				out = append(out, it.ID)
				break
			}
		}
	}
	return out
}

func inCast(cast map[string][]string) func(*model.Entry) bool {
	if cast == nil {
		return func(*model.Entry) bool { return true }
	}
	allowed := map[string]bool{}
	for _, ids := range cast {
		for _, id := range ids {
			allowed[id] = true
		}
	}
	return func(e *model.Entry) bool { return allowed[e.ID] }
}

var briefKind = map[string]string{"actor": "character", "scene": "location", "prop": "prop"}

// Brief lists the entries for the storyboard writer, one line each (only the film's cast when given).
func Brief(lib store.Library, cast map[string][]string) string {
	ok := inCast(cast)
	var lines []string
	for _, k := range model.LibraryKinds {
		for _, e := range lib[k] {
			if !ok(e) {
				continue
			}
			voice := ""
			for _, it := range e.Items {
				if it.Type == "audio" {
					voice = ", has a voice sample"
					break
				}
			}
			note := e.Note
			if note == "" {
				note = "no description"
			}
			lines = append(lines, fmt.Sprintf("- %s (%s%s): %s", e.Name, briefKind[k], voice, note))
		}
	}
	return strings.Join(lines, "\n")
}

// ByName maps entry names to entries (only the film's cast when given).
func ByName(lib store.Library, cast map[string][]string) map[string]*model.Entry {
	ok := inCast(cast)
	out := map[string]*model.Entry{}
	for _, k := range model.LibraryKinds {
		for _, e := range lib[k] {
			if ok(e) {
				out[e.Name] = e
			}
		}
	}
	return out
}

// ShotCards is everything a shot uses, as cards: the film's own cards (style / sound / old ones, never the
// music), then the library picks.
func ShotCards(lib store.Library, doc *model.Project, shot *model.Shot) []Material {
	cards := map[string]model.Card{}
	for _, c := range doc.Cards {
		cards[c.ID] = c
	}
	out := []Material{}
	for _, id := range shot.Cards {
		if c, ok := cards[id]; ok && c.Role != "music" {
			out = append(out, Material{ID: c.ID, Type: c.Type, Src: c.Src, Name: c.Name, Role: c.Role, Note: c.Note})
		}
	}
	return append(out, ResolveRefs(lib, shot.Refs)...)
}
