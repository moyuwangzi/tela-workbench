// Package legacy imports the data of the Python workbench (the JSON files in its var/) into the database.
//
// The old files are only read, never changed or removed, so the old workbench can still be started on
// the same folder. Importing twice skips records that are already in the database.
package legacy

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"

	"github.com/moyuwangzi/tela-workbench/internal/model"
	"github.com/moyuwangzi/tela-workbench/internal/settings"
	"github.com/moyuwangzi/tela-workbench/internal/store"
	"github.com/moyuwangzi/tela-workbench/internal/textutil"
)

// Report counts what one import brought in.
type Report struct {
	Jobs, JobsSkipped         int
	Interrupted               int // running jobs marked failed
	Projects, ProjectsSkipped int
	MovedCards                int // old project cards moved into the library
	Library                   int
	Uploads                   int
	Settings                  []string
	Problems                  []string
}

func (r Report) String() string {
	var b strings.Builder
	fmt.Fprintf(&b, "jobs: %d imported, %d already there, %d interrupted ones marked failed\n", r.Jobs, r.JobsSkipped, r.Interrupted)
	fmt.Fprintf(&b, "films: %d imported, %d already there (%d old cards moved into the library)\n", r.Projects, r.ProjectsSkipped, r.MovedCards)
	fmt.Fprintf(&b, "library entries: %d\nupload records: %d\nsettings: %s\n", r.Library, r.Uploads, strings.Join(r.Settings, ", "))
	for _, p := range r.Problems {
		fmt.Fprintf(&b, "problem: %s\n", p)
	}
	return b.String()
}

func readJSON(path string, v any) (bool, error) {
	b, err := os.ReadFile(path)
	if os.IsNotExist(err) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	return true, json.Unmarshal(b, v)
}

// Import reads oldVar (the old workbench's var/ folder) into db.
func Import(oldVar string, db *store.DB) (Report, error) {
	var r Report
	st := settings.Store{DB: db}

	// library first: un-migrated films move their cards into it
	var lib map[string][]*model.Entry
	if found, err := readJSON(filepath.Join(oldVar, "library.json"), &lib); err != nil {
		r.Problems = append(r.Problems, "library.json: "+err.Error())
	} else if found {
		err := db.UpdateLibrary(func(cur store.Library) error {
			have := map[string]bool{}
			for _, es := range cur {
				for _, e := range es {
					have[e.ID] = true
				}
			}
			for _, k := range model.LibraryKinds {
				for _, e := range lib[k] {
					if e != nil && e.ID != "" && !have[e.ID] {
						cur[k] = append(cur[k], e)
						r.Library++
					}
				}
			}
			return nil
		})
		if err != nil {
			return r, err
		}
	}

	if err := importProjects(oldVar, db, &r); err != nil {
		return r, err
	}
	if err := importJobs(oldVar, db, &r); err != nil {
		return r, err
	}
	if err := importUploads(oldVar, db, &r); err != nil {
		return r, err
	}

	var raw map[string]any
	if found, err := readJSON(filepath.Join(oldVar, "settings.json"), &raw); err != nil {
		r.Problems = append(r.Problems, "settings.json: "+err.Error())
	} else if found {
		if err := st.PutLLM(settings.LLMFromLegacy(raw)); err != nil {
			return r, err
		}
		r.Settings = append(r.Settings, "AI providers")
	}
	raw = nil
	if found, err := readJSON(filepath.Join(oldVar, "engine.json"), &raw); err != nil {
		r.Problems = append(r.Problems, "engine.json: "+err.Error())
	} else if found {
		if err := st.PutEngine(settings.EngineFromRaw(raw)); err != nil {
			return r, err
		}
		r.Settings = append(r.Settings, "engine slots")
	}
	var loaded settings.Loaded
	if found, err := readJSON(filepath.Join(oldVar, "engine_loaded.json"), &loaded); err == nil && found {
		st.SetLoaded(loaded)
		r.Settings = append(r.Settings, "loaded engine")
	}
	return r, nil
}

func importJobs(oldVar string, db *store.DB, r *Report) error {
	var list []json.RawMessage
	found, err := readJSON(filepath.Join(oldVar, "jobs.json"), &list)
	if err != nil {
		r.Problems = append(r.Problems, "jobs.json: "+err.Error())
		return nil
	}
	if !found {
		return nil
	}
	var add []*model.Job
	for i, rawJob := range list {
		var j model.Job
		if err := json.Unmarshal(rawJob, &j); err != nil || j.ID == "" {
			r.Problems = append(r.Problems, fmt.Sprintf("jobs.json entry %d: unreadable", i))
			continue
		}
		if _, err := db.GetJob(j.ID); err == nil {
			r.JobsSkipped++
			continue
		}
		if j.Status == model.Running { // cut off when the old workbench stopped
			j.Status, j.Error, j.Stage = model.Failed, "工作台重启，任务被中断，可以重新提交", "失败"
			r.Interrupted++
		}
		if j.Params == nil {
			j.Params = model.Params{}
		}
		add = append(add, &j)
	}
	if err := db.InsertJobs(add); err != nil {
		return err
	}
	r.Jobs = len(add)
	return nil
}

func importProjects(oldVar string, db *store.DB, r *Report) error {
	files, _ := filepath.Glob(filepath.Join(oldVar, "projects", "*.json"))
	sort.Strings(files)
	for _, f := range files {
		var raw map[string]any
		if _, err := readJSON(f, &raw); err != nil {
			r.Problems = append(r.Problems, filepath.Base(f)+": "+err.Error())
			continue
		}
		b, _ := json.Marshal(raw)
		var p model.Project
		if err := json.Unmarshal(b, &p); err != nil || p.ID == "" {
			r.Problems = append(r.Problems, filepath.Base(f)+": not a film")
			continue
		}
		if _, err := db.GetProject(p.ID); err == nil {
			r.ProjectsSkipped++
			continue
		}
		if !p.LibraryMigrated {
			moved, err := migrateCards(db, &p)
			if err != nil {
				return err
			}
			r.MovedCards += moved
		}
		if _, isMap := raw["cast"].(map[string]any); !isMap {
			cast, err := projectCast(db, &p)
			if err != nil {
				return err
			}
			p.Cast = cast
		}
		if err := db.PutProject(&p); err != nil {
			return err
		}
		r.Projects++
	}
	return nil
}

var oldRoleKind = map[string]string{"character": "actor", "voice": "actor", "scene": "scene", "prop": "prop"}

const maxItems = 24

var kindName = map[string]string{"actor": "演员", "scene": "场景", "prop": "道具"}

// migrateCards moves a film's character / voice / scene / prop cards into the library (films made before the
// library existed). Shots that used them tick the new entries instead; style, music and sound cards stay.
func migrateCards(db *store.DB, p *model.Project) (int, error) {
	p.LibraryMigrated = true
	var moving []model.Card
	for _, c := range p.Cards {
		if _, ok := oldRoleKind[c.Role]; ok {
			moving = append(moving, c)
		}
	}
	if len(moving) == 0 {
		return 0, nil
	}
	type pos struct{ entry, item string }
	mapping := map[string]pos{}
	err := db.UpdateLibrary(func(lib store.Library) error {
		type key struct{ kind, name string }
		made := map[key]*model.Entry{}
		var order []*model.Entry
		now := textutil.Now()
		for _, c := range moving {
			kind := oldRoleKind[c.Role]
			name := textutil.Trunc(strings.TrimSpace(c.Name), 30)
			typ := c.Type
			if typ == "" {
				typ = "image"
			}
			item := model.Item{ID: textutil.HexID(8), Type: typ, Src: c.Src}
			var entry *model.Entry
			if name != "" {
				entry = made[key{kind, name}]
			}
			if entry != nil && len(entry.Items) < maxItems { // 小雨's picture and 小雨's voice become one actor
				entry.Items = append(entry.Items, item)
				if entry.Note == "" && c.Note != "" {
					entry.Note = c.Note
				}
			} else {
				label := name
				if label == "" {
					label = "新" + kindName[kind]
				}
				entry = &model.Entry{ID: textutil.HexID(8), Name: label, Note: c.Note, Items: []model.Item{item},
					Created: now, Updated: now, FromProject: p.ID}
				lib[kind] = append(lib[kind], entry)
				if name != "" {
					made[key{kind, name}] = entry
					order = append(order, entry)
				}
			}
			mapping[c.ID] = pos{entry.ID, item.ID}
		}
		for _, e := range order { // pictures first, like the editor shows them
			sort.SliceStable(e.Items, func(a, b int) bool { return e.Items[a].Type == "image" && e.Items[b].Type != "image" })
		}
		return nil
	})
	if err != nil {
		return 0, err
	}
	for i := range p.Shots {
		s := &p.Shots[i]
		var keep []string
		for _, cid := range s.Cards {
			m, ok := mapping[cid]
			if !ok {
				keep = append(keep, cid)
				continue
			}
			idx := -1
			for k := range s.Refs {
				if s.Refs[k].ID == m.entry {
					idx = k
				}
			}
			if idx < 0 {
				s.Refs = append(s.Refs, model.ShotRef{ID: m.entry, Items: []string{m.item}})
			} else if !contains(s.Refs[idx].Items, m.item) {
				s.Refs[idx].Items = append(s.Refs[idx].Items, m.item)
			}
		}
		s.Cards = keep
	}
	var cards []model.Card
	for _, c := range p.Cards {
		if _, moved := mapping[c.ID]; !moved {
			cards = append(cards, c)
		}
	}
	p.Cards = cards
	return len(moving), nil
}

// projectCast works out a film's actors / scenes / props for one saved before films had their own cast:
// what its shots tick, plus what was moved out of its old cards.
func projectCast(db *store.DB, p *model.Project) (map[string][]string, error) {
	lib, err := db.GetLibrary()
	if err != nil {
		return nil, err
	}
	ticked := map[string]bool{}
	for _, s := range p.Shots {
		for _, r := range s.Refs {
			ticked[r.ID] = true
		}
	}
	out := map[string][]string{}
	for _, k := range model.LibraryKinds {
		out[k] = []string{}
		for _, e := range lib[k] {
			if ticked[e.ID] || (e.FromProject != "" && e.FromProject == p.ID) {
				out[k] = append(out[k], e.ID)
			}
		}
	}
	return out, nil
}

func contains(list []string, s string) bool {
	for _, x := range list {
		if x == s {
			return true
		}
	}
	return false
}

var uploadName = regexp.MustCompile(`^[0-9a-f]{16}\.[a-z0-9]{2,5}$`)

func importUploads(oldVar string, db *store.DB, r *Report) error {
	metas, _ := filepath.Glob(filepath.Join(oldVar, "uploads", "*.json"))
	have, err := db.AllUploads()
	if err != nil {
		return err
	}
	for _, m := range metas {
		name := strings.TrimSuffix(filepath.Base(m), ".json")
		if !uploadName.MatchString(name) || have[name] != nil {
			continue
		}
		var info map[string]any
		if _, err := readJSON(m, &info); err != nil {
			r.Problems = append(r.Problems, filepath.Base(m)+": "+err.Error())
			continue
		}
		if err := db.PutUpload(name, info); err != nil {
			return err
		}
		r.Uploads++
	}
	return nil
}
