// Package sharing is 导演台「导出 / 导入」: one short film as a self-contained zip, to share it or move it to
// another machine.
//
// The package (stored zip, built while it downloads):
//
//	manifest.json   format, version, title, which takes are in it, old ref -> file for every material file
//	project.json    the film itself (story, shots, cards, music)
//	library.json    the actors / scenes / props it uses, with their reference files
//	takes.json      the finished takes (and the newest film) as cleaned job records
//	media/<file>    every material file: card files, library reference files
//	takes/<file>    the takes' videos / pictures and their posters
//
// Nothing machine-specific goes out: job records keep a whitelist of fields (prompt, seed, steps, model
// name …), never the request sent to tela, which holds absolute paths.
//
// Import makes a new film and never overwrites anything: material files become uploads (content-addressed,
// so a file already here is stored once), each actor / scene / prop either joins an identical one already
// in the library (same kind, name and files) or is added as a new entry, and takes get new ids. The format
// is the old workbench's, so films exported there import here.
package sharing

import (
	"archive/zip"
	"bytes"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"sort"
	"strings"
	"time"

	"github.com/moyuwangzi/tela-workbench/internal/apperr"
	"github.com/moyuwangzi/tela-workbench/internal/director"
	"github.com/moyuwangzi/tela-workbench/internal/jobs"
	"github.com/moyuwangzi/tela-workbench/internal/media"
	"github.com/moyuwangzi/tela-workbench/internal/model"
	"github.com/moyuwangzi/tela-workbench/internal/refs"
	"github.com/moyuwangzi/tela-workbench/internal/store"
	"github.com/moyuwangzi/tela-workbench/internal/textutil"
	"github.com/moyuwangzi/tela-workbench/internal/uploads"
	"github.com/moyuwangzi/tela-workbench/internal/zipstream"
)

const (
	Format   = "tela-workbench/film"
	Version  = 1
	MaxTotal = 40 << 30 // unpacked size an import may claim
	maxJSON  = 32 << 20
)

var (
	memberRE  = regexp.MustCompile(`^(media|takes)/[A-Za-z0-9][A-Za-z0-9._-]{0,120}$`)
	jsonFiles = []string{"manifest.json", "project.json", "library.json", "takes.json"}
	kinds     = []string{"actor", "scene", "prop"}

	// what a take keeps on the way out (job records hold absolute paths elsewhere, e.g. in tela_request)
	keepJob = []string{"id", "recipe", "kind", "title", "width", "height", "duration", "created", "started", "finished",
		"shot", "parent", "loras", "slot", "output", "poster"}
	keepParams = []string{"prompt", "idea", "negative", "seconds", "aspect", "quality", "sound", "seed", "steps", "cfg",
		"title", "prompt_auto", "upscale_scale", "sampler", "shift", "spark", "spark_keep", "ref_cache", "effort"}
	keepRequest = []string{"model", "seed", "steps", "cfg", "sampler", "size", "frames", "upscaler", "upscale_model", "scale"}
	// the job fields an imported take may bring (the page's fields)
	publicFields = []string{"id", "recipe", "kind", "title", "params", "status", "progress", "stage", "error",
		"output", "poster", "width", "height", "duration", "created", "started", "finished", "parent", "project",
		"shot", "starred", "tela_request", "slot", "loras"}
)

func fail(format string, a ...any) error { return apperr.User(format, a...) }

// Service exports and imports films.
type Service struct {
	DB       *store.DB
	Refs     refs.Roots
	Tmp      string
	Director director.Service
	Uploads  uploads.Service
	Jobs     *jobs.Service
}

// ------------------------------------------------------------------ export

func toMap(v any) map[string]any {
	b, _ := json.Marshal(v)
	var m map[string]any
	json.Unmarshal(b, &m)
	return m
}

func dump(v any) []byte {
	var b bytes.Buffer
	enc := json.NewEncoder(&b)
	enc.SetEscapeHTML(false)
	enc.SetIndent("", " ")
	enc.Encode(v)
	return bytes.TrimSuffix(b.Bytes(), []byte("\n"))
}

func (s *Service) castEntries(doc *model.Project) (map[string][]*model.Entry, error) {
	lib, err := s.DB.GetLibrary()
	if err != nil {
		return nil, err
	}
	out := map[string][]*model.Entry{}
	for _, k := range kinds {
		out[k] = []*model.Entry{}
		for _, e := range lib[k] {
			if slices.Contains(doc.Cast[k], e.ID) {
				out[k] = append(out[k], e)
			}
		}
	}
	return out, nil
}

func (s *Service) isOutput(name string) bool {
	if name == "" {
		return false
	}
	st, err := os.Stat(filepath.Join(s.Refs.Outputs, name))
	return err == nil && st.Mode().IsRegular()
}

func (s *Service) takes(pid string, doc *model.Project, everything bool) ([]*model.Job, error) {
	all, err := s.DB.ListJobs(pid, 100000)
	if err != nil {
		return nil, err
	}
	var done []*model.Job
	for _, j := range all {
		if j.Status == model.Done && s.isOutput(j.Output) {
			done = append(done, j)
		}
	}
	if everything {
		return done, nil
	}
	var keep []*model.Job
	seen := map[string]bool{}
	add := func(j *model.Job) {
		if !seen[j.ID] {
			seen[j.ID] = true
			keep = append(keep, j)
		}
	}
	for i := range doc.Shots {
		take, err := s.Director.CurrentTake(pid, &doc.Shots[i])
		if err != nil {
			return nil, err
		}
		if take != nil {
			add(take)
		}
	}
	for _, j := range done { // newest first: the newest film
		if j.Kind == "film" {
			add(j)
			break
		}
	}
	return keep, nil
}

func cleanJob(j *model.Job, mediaRefs map[string]string, kept map[string]bool) map[string]any {
	all := toMap(j)
	out := map[string]any{}
	for _, k := range keepJob {
		out[k] = all[k]
	}
	if p, _ := out["parent"].(string); !kept[p] {
		out["parent"] = nil
	}
	params := map[string]any{}
	for _, k := range keepParams {
		if v, ok := j.Params[k]; ok {
			params[k] = v
		}
	}
	if in, ok := j.Params["inputs"].(map[string]any); ok {
		inputs := map[string]any{}
		for k, v := range in {
			list, ok := v.([]any)
			if !ok {
				continue
			}
			var kept []any
			for _, r := range list {
				if s, ok := r.(string); ok && mediaRefs[s] != "" {
					kept = append(kept, s)
				}
			}
			if len(kept) > 0 {
				inputs[k] = kept
			}
		}
		if len(inputs) > 0 {
			params["inputs"] = inputs
		}
	}
	out["params"] = params
	clean := map[string]any{}
	for _, k := range keepRequest {
		v, ok := j.TelaRequest[k]
		if !ok {
			continue
		}
		switch v.(type) {
		case []any, map[string]any:
			continue
		}
		clean[k] = v
	}
	if m, ok := clean["model"].(string); ok {
		clean["model"] = path.Base(m)
	}
	out["tela_request"] = clean
	return out
}

// Export is the zip entries for a film and the file name to offer.
func (s *Service) Export(pid string, everything bool) ([]zipstream.Entry, string, error) {
	doc, err := s.Director.Load(pid)
	if err != nil {
		return nil, "", err
	}
	cast, err := s.castEntries(doc)
	if err != nil {
		return nil, "", err
	}
	var refList []string
	for _, c := range doc.Cards {
		refList = append(refList, c.Src)
	}
	for _, k := range kinds {
		for _, e := range cast[k] {
			for _, it := range e.Items {
				refList = append(refList, it.Src)
			}
		}
	}
	for _, sh := range doc.Shots { // keyframes and sketches
		for _, k := range sh.Keys {
			refList = append(refList, k.Src)
		}
		if sh.Board != "" {
			refList = append(refList, sh.Board)
		}
	}
	if doc.Board != "" {
		refList = append(refList, doc.Board)
	}
	mediaMap := map[string]string{} // old ref -> path inside the zip
	var mediaOrder []string
	files := map[string]string{}
	var fileOrder []string
	addFile := func(arc, p string) {
		if _, ok := files[arc]; !ok {
			fileOrder = append(fileOrder, arc)
		}
		files[arc] = p
	}
	missing := []string{}
	for _, ref := range refList {
		if _, done := mediaMap[ref]; done || slices.Contains(missing, ref) {
			continue
		}
		p, err := s.Refs.Resolve(ref)
		if err != nil {
			missing = append(missing, ref)
			continue
		}
		arc := "media/" + filepath.Base(p)
		mediaMap[ref] = arc
		mediaOrder = append(mediaOrder, ref)
		addFile(arc, p)
	}
	takes, err := s.takes(pid, doc, everything)
	if err != nil {
		return nil, "", err
	}
	kept := map[string]bool{}
	for _, j := range takes {
		kept[j.ID] = true
	}
	records := []map[string]any{}
	for _, j := range takes {
		rec := cleanJob(j, mediaMap, kept)
		for key, name := range map[string]string{"output": j.Output, "poster": j.Poster} {
			if s.isOutput(name) {
				addFile("takes/"+name, filepath.Join(s.Refs.Outputs, name))
			} else {
				rec[key] = ""
			}
		}
		records = append(records, rec)
	}
	library := 0
	for _, k := range kinds {
		library += len(cast[k])
	}
	takesMode := "chosen"
	if everything {
		takesMode = "all"
	}
	manifest := orderedMedia(mediaOrder, mediaMap)
	man := map[string]any{"format": Format, "version": Version, "exported": float64(time.Now().UnixNano()) / 1e9,
		"title": doc.Title, "takes": takesMode, "media": manifest, "missing": missing,
		"counts": map[string]int{"shots": len(doc.Shots), "takes": len(records), "library": library, "media": len(mediaMap)}}
	entries := []zipstream.Entry{
		{Data: dump(man), Name: "manifest.json"}, {Data: dump(doc), Name: "project.json"},
		{Data: dump(cast), Name: "library.json"}, {Data: dump(records), Name: "takes.json"}}
	for _, arc := range fileOrder {
		entries = append(entries, zipstream.Entry{Path: files[arc], Name: arc})
	}
	return entries, doc.Title + ".tela-film.zip", nil
}

// orderedMedia keeps the manifest's ref -> file map in the order the refs were met.
type orderedPairs [][2]string

func orderedMedia(order []string, m map[string]string) orderedPairs {
	out := orderedPairs{}
	for _, r := range order {
		out = append(out, [2]string{r, m[r]})
	}
	return out
}

func (o orderedPairs) MarshalJSON() ([]byte, error) {
	var b bytes.Buffer
	b.WriteByte('{')
	for i, p := range o {
		if i > 0 {
			b.WriteByte(',')
		}
		k, _ := json.Marshal(p[0])
		v, _ := json.Marshal(p[1])
		b.Write(k)
		b.WriteByte(':')
		b.Write(v)
	}
	b.WriteByte('}')
	return b.Bytes(), nil
}

// ------------------------------------------------------------------ import

func readJSON(f *zip.File) (any, error) {
	if f.UncompressedSize64 > maxJSON {
		return nil, fail("%s 太大，不像是导出的短片", f.Name)
	}
	rc, err := f.Open()
	if err != nil {
		return nil, fail("压缩包内容不完整：%v", err)
	}
	defer rc.Close()
	var v any
	if err := json.NewDecoder(io.LimitReader(rc, maxJSON)).Decode(&v); err != nil {
		return nil, fail("压缩包内容不完整：%s 读不了（%v）", f.Name, err)
	}
	return v, nil
}

func check(zr *zip.Reader) (map[string]*zip.File, error) {
	byName := map[string]*zip.File{}
	var total uint64
	for _, f := range zr.File {
		if strings.HasSuffix(f.Name, "/") {
			continue
		}
		if !slices.Contains(jsonFiles, f.Name) && !memberRE.MatchString(f.Name) {
			n := []rune(f.Name)
			return nil, fail("压缩包里有不认识的文件：%s", string(n[:min(len(n), 80)]))
		}
		total += f.UncompressedSize64
		byName[f.Name] = f
	}
	if total > MaxTotal {
		return nil, fail("压缩包解开后太大")
	}
	for _, n := range jsonFiles {
		if byName[n] == nil {
			return nil, fail("不是导出的短片：缺少 %s", n)
		}
	}
	return byName, nil
}

func str(v any) string {
	s, _ := v.(string)
	return s
}

func cut(s string, n int) string {
	r := []rune(s)
	if len(r) > n {
		return string(r[:n])
	}
	return s
}

func newEntryID() string {
	b := make([]byte, 4)
	rand.Read(b)
	return hex.EncodeToString(b)
}

func sameEntry(e *model.Entry, name string, items []model.Item) bool {
	if e.Name != name || len(e.Items) != len(items) {
		return false
	}
	a, b := make([]string, len(e.Items)), make([]string, len(items))
	for i := range items {
		a[i], b[i] = e.Items[i].Src, items[i].Src
	}
	sort.Strings(a)
	sort.Strings(b)
	return slices.Equal(a, b)
}

// importer holds what one import has made so far, to undo it if it fails halfway.
type importer struct {
	s     *Service
	files map[string]*zip.File
	work  string
	pid   string
	added []*model.Job
}

func (im *importer) extract(arc string) (string, error) {
	f := im.files[arc]
	if f == nil || !memberRE.MatchString(arc) {
		return "", nil
	}
	dest := filepath.Join(im.work, strings.ReplaceAll(arc, "/", "__"))
	rc, err := f.Open()
	if err != nil {
		return "", fail("压缩包内容不完整：%v", err)
	}
	defer rc.Close()
	out, err := os.Create(dest)
	if err != nil {
		return "", err
	}
	if _, err := io.Copy(out, io.LimitReader(rc, int64(f.UncompressedSize64)+1)); err != nil {
		out.Close()
		return "", fail("压缩包内容不完整：%v", err)
	}
	return dest, out.Close()
}

// Import makes a new film from an exported package and returns its listing row.
func (s *Service) Import(zipPath string) (director.Summary, error) {
	zf, err := zip.OpenReader(zipPath)
	if err != nil {
		return director.Summary{}, fail("不是有效的 zip 文件")
	}
	defer zf.Close()
	work := filepath.Join(s.Tmp, "import-"+newEntryID())
	if err := os.MkdirAll(work, 0o755); err != nil {
		return director.Summary{}, err
	}
	defer os.RemoveAll(work)
	im := &importer{s: s, work: work}
	if err := im.run(&zf.Reader); err != nil {
		// leave nothing half-made behind: the empty film and the takes' files
		if im.pid != "" {
			for _, j := range im.added {
				s.DB.DeleteJob(j.ID)
				s.Jobs.Delete(j)
			}
			s.Director.Delete(im.pid)
		}
		if _, ok := apperr.As(err); ok {
			return director.Summary{}, err
		}
		return director.Summary{}, fail("压缩包内容不完整：%v", err)
	}
	list, err := s.Director.Listing()
	if err != nil {
		return director.Summary{}, err
	}
	for _, p := range list {
		if p.ID == im.pid {
			return p, nil
		}
	}
	return director.Summary{}, errors.New("导入的短片不见了")
}

func (im *importer) run(zr *zip.Reader) error {
	s := im.s
	files, err := check(zr)
	if err != nil {
		return err
	}
	im.files = files
	read := func(name string) (any, error) { return readJSON(files[name]) }
	manV, err := read("manifest.json")
	if err != nil {
		return err
	}
	manifest, _ := manV.(map[string]any)
	if manifest == nil || manifest["format"] != Format {
		return fail("不是导出的短片（格式不对）")
	}
	if v, _ := manifest["version"].(float64); v > Version {
		return fail("这个短片是用更新版本的片场导出的，请先更新")
	}
	docV, err := read("project.json")
	if err != nil {
		return err
	}
	doc, ok := docV.(map[string]any)
	if !ok {
		return fail("压缩包内容不完整：project.json 不是一个短片")
	}
	castV, err := read("library.json")
	if err != nil {
		return err
	}
	recV, err := read("takes.json")
	if err != nil {
		return err
	}
	records, _ := recV.([]any)

	// material files -> uploads (content-addressed: a file already here is not stored twice)
	refMap := map[string]string{}
	mediaM, _ := manifest["media"].(map[string]any)
	for old, arcV := range mediaM {
		arc := fmt.Sprint(arcV)
		f, err := im.extract(arc)
		if err != nil {
			return err
		}
		if f != "" && media.KindOf(f) != "" {
			st, err := s.Uploads.StoreFile(f, path.Base(arc))
			if err != nil {
				return err
			}
			refMap[old] = str(st["ref"])
			os.Remove(f)
		}
	}

	// actors / scenes / props: reuse an identical entry, otherwise add a new one
	entryMap := map[string]string{}
	itemMap := map[string]map[string]string{}
	cast, _ := castV.(map[string]any)
	err = s.DB.UpdateLibrary(func(lib store.Library) error {
		for _, kind := range kinds {
			list, _ := cast[kind].([]any)
			for _, ev := range list {
				e, ok := ev.(map[string]any)
				if !ok {
					return errors.New("资料库条目格式不对")
				}
				eid, ok := e["id"].(string)
				if !ok {
					return errors.New("资料库条目缺少 id")
				}
				var items []model.Item
				itemsV, _ := e["items"].([]any)
				for _, iv := range itemsV {
					it, ok := iv.(map[string]any)
					if !ok {
						continue
					}
					src, ok := refMap[str(it["src"])]
					if !ok {
						continue
					}
					items = append(items, model.Item{ID: str(it["id"]), Type: str(it["type"]), Src: src, Label: str(it["label"])})
				}
				if items == nil {
					items = []model.Item{}
				}
				var same *model.Entry
				for _, x := range lib[kind] {
					if sameEntry(x, str(e["name"]), items) {
						same = x
						break
					}
				}
				itemMap[eid] = map[string]string{}
				if same != nil {
					bySrc := map[string]string{}
					for _, it := range same.Items {
						bySrc[it.Src] = it.ID
					}
					for _, it := range items {
						if id, ok := bySrc[it.Src]; ok {
							itemMap[eid][it.ID] = id
						} else {
							itemMap[eid][it.ID] = it.ID
						}
					}
					entryMap[eid] = same.ID
					continue
				}
				now := float64(time.Now().UnixNano()) / 1e9
				name := str(e["name"])
				if name == "" {
					name = "未命名"
				}
				ne := &model.Entry{ID: newEntryID(), Name: cut(name, 30), Note: cut(str(e["note"]), 600), Items: items,
					Created: now, Updated: now}
				lib[kind] = append(lib[kind], ne)
				entryMap[eid] = ne.ID
				for _, it := range items {
					itemMap[eid][it.ID] = it.ID
				}
			}
		}
		return nil
	})
	if err != nil {
		return err
	}

	// the film itself: a new id, every reference pointed at what was just stored
	created, err := s.Director.New(str(doc["title"]))
	if err != nil {
		return err
	}
	im.pid = created.ID
	others, err := s.Director.Listing()
	if err != nil {
		return err
	}
	title := str(doc["title"])
	if title == "" {
		title = "未命名短片"
	}
	title = cut(title, 70)
	for _, p := range others {
		if p.ID != im.pid && p.Title == title {
			title += "（导入）"
			break
		}
	}
	cards := []any{}
	cardsV, _ := doc["cards"].([]any)
	for _, cv := range cardsV {
		c, ok := cv.(map[string]any)
		if !ok {
			continue
		}
		if src, ok := refMap[str(c["src"])]; ok {
			nc := map[string]any{}
			for k, v := range c {
				nc[k] = v
			}
			nc["src"] = src
			cards = append(cards, nc)
		}
	}
	docCast, _ := doc["cast"].(map[string]any)
	newCast := map[string]any{}
	for _, k := range kinds {
		ids := []any{}
		list, _ := docCast[k].([]any)
		for _, i := range list {
			if id, ok := entryMap[str(i)]; ok {
				ids = append(ids, id)
			}
		}
		newCast[k] = ids
	}
	var shots []map[string]any
	shotsV, _ := doc["shots"].([]any)
	for _, sv := range shotsV {
		sh, ok := sv.(map[string]any)
		if !ok {
			return errors.New("镜头格式不对")
		}
		ns := map[string]any{}
		for k, v := range sh {
			ns[k] = v
		}
		newRefs := []any{}
		refsV, _ := sh["refs"].([]any)
		for _, rv := range refsV {
			r, ok := rv.(map[string]any)
			if !ok {
				continue
			}
			rid := str(r["id"])
			nid, ok := entryMap[rid]
			if !ok {
				continue
			}
			items := []any{}
			list, _ := r["items"].([]any)
			for _, i := range list {
				iid := str(i)
				if m, ok := itemMap[rid][iid]; ok {
					iid = m
				}
				items = append(items, iid)
			}
			newRefs = append(newRefs, map[string]any{"id": nid, "items": items})
		}
		ns["refs"] = newRefs
		newKeys := []any{}
		keysV, _ := sh["keys"].([]any)
		for _, kv := range keysV {
			if k, ok := kv.(map[string]any); ok {
				if src, ok := refMap[str(k["src"])]; ok {
					nk := map[string]any{"src": src, "pos": k["pos"], "at": k["at"]}
					newKeys = append(newKeys, nk)
				}
			}
		}
		ns["keys"], ns["board"] = newKeys, refMap[str(sh["board"])]
		shots = append(shots, ns)
	}

	// takes: new ids, their files copied into outputs/
	jobMap := map[string]string{}
	for _, rv := range records {
		if r, ok := rv.(map[string]any); ok && str(r["id"]) != "" {
			jobMap[str(r["id"])] = textutil.JobID()
		}
	}
	for _, rv := range records {
		r, ok := rv.(map[string]any)
		if !ok || jobMap[str(r["id"])] == "" || str(r["output"]) == "" {
			continue
		}
		jid := jobMap[str(r["id"])]
		src, err := im.extract("takes/" + str(r["output"]))
		if err != nil {
			return err
		}
		if src == "" || media.KindOf(src) == "" {
			continue
		}
		outName := jid + strings.ToLower(filepath.Ext(str(r["output"])))
		if err := moveFile(src, filepath.Join(s.Refs.Outputs, outName)); err != nil {
			return err
		}
		poster := ""
		if p := str(r["poster"]); p != "" {
			pf, err := im.extract("takes/" + p)
			if err != nil {
				return err
			}
			if pf != "" {
				if err := moveFile(pf, filepath.Join(s.Refs.Outputs, jid+".jpg")); err != nil {
					return err
				}
				poster = jid + ".jpg"
			}
		}
		params := map[string]any{}
		if p, ok := r["params"].(map[string]any); ok {
			for k, v := range p {
				params[k] = v
			}
		}
		if in, ok := params["inputs"].(map[string]any); ok {
			ni := map[string]any{}
			for k, v := range in {
				list, ok := v.([]any)
				if !ok {
					continue
				}
				refs := []any{}
				for _, x := range list {
					if m, ok := refMap[str(x)]; ok {
						refs = append(refs, m)
					}
				}
				ni[k] = refs
			}
			params["inputs"] = ni
		}
		jm := map[string]any{"parent": nil, "project": nil, "shot": nil, "starred": false, "started": nil,
			"finished": nil, "progress": 100.0, "stage": "", "error": ""}
		for _, k := range publicFields {
			if v, ok := r[k]; ok {
				jm[k] = v
			}
		}
		recipe := str(r["recipe"])
		if recipe == "" {
			recipe = "import"
		}
		kind := str(r["kind"])
		if kind != "image" && kind != "video" && kind != "film" {
			kind = "video"
		}
		var shot any = r["shot"]
		if kind == "film" {
			shot = nil
		}
		var parent any
		if p, ok := jobMap[str(r["parent"])]; ok && str(r["parent"]) != "" {
			parent = p
		}
		createdAt, _ := r["created"].(float64)
		if createdAt == 0 {
			createdAt = float64(time.Now().UnixNano()) / 1e9
		}
		tr, _ := r["tela_request"].(map[string]any)
		if tr == nil {
			tr = map[string]any{}
		}
		for k, v := range map[string]any{"id": jid, "recipe": recipe, "kind": kind, "params": params, "status": model.Done,
			"progress": 100.0, "stage": "", "error": "", "output": outName, "poster": poster, "project": im.pid,
			"shot": shot, "parent": parent, "starred": false, "tela_request": tr, "origin": "import", "created": createdAt} {
			jm[k] = v
		}
		b, _ := json.Marshal(jm)
		var j model.Job
		if err := json.Unmarshal(b, &j); err != nil {
			return fmt.Errorf("作品记录格式不对（%v）", err)
		}
		im.added = append(im.added, &j)
	}
	if len(im.added) > 0 {
		if err := s.DB.InsertJobs(im.added); err != nil {
			return err
		}
	}
	shotsOut := []any{}
	for _, sh := range shots {
		if c, ok := jobMap[str(sh["chosen"])]; ok && str(sh["chosen"]) != "" {
			sh["chosen"] = c
		} else {
			sh["chosen"] = nil
		}
		shotsOut = append(shotsOut, sh)
	}
	cur, err := s.Director.Load(im.pid)
	if err != nil {
		return err
	}
	save := toMap(cur)
	for _, k := range []string{"aspect", "quality", "sound", "style", "skill", "skill_why", "story", "logline"} {
		if v, ok := doc[k]; ok {
			save[k] = v
		}
	}
	save["board"] = refMap[str(doc["board"])]
	music, _ := doc["music"].(map[string]any)
	if music == nil {
		music = map[string]any{}
	}
	save["title"], save["cards"], save["cast"], save["shots"], save["music"] = title, cards, newCast, shotsOut, music
	_, err = s.Director.Save(im.pid, save)
	return err
}

// moveFile renames, or copies when the work folder is on another disk than outputs/.
func moveFile(src, dst string) error {
	if err := os.Rename(src, dst); err == nil {
		return nil
	}
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.Create(dst + ".part")
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, in); err != nil {
		out.Close()
		os.Remove(dst + ".part")
		return err
	}
	if err := out.Close(); err != nil {
		return err
	}
	os.Remove(src)
	return os.Rename(dst+".part", dst)
}
