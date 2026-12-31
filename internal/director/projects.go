// Package director is the storyboard: films made of shots, each shot rendered as an ordinary recipe job.
// Takes are never stored in the film: they are the jobs tagged with project/shot, which keeps the browser's
// saves and the render queue from overwriting each other.
package director

import (
	"errors"
	"math"
	"strconv"
	"strings"

	"github.com/moyuwangzi/tela-workbench/internal/apperr"
	"github.com/moyuwangzi/tela-workbench/internal/library"
	"github.com/moyuwangzi/tela-workbench/internal/media"
	"github.com/moyuwangzi/tela-workbench/internal/model"
	"github.com/moyuwangzi/tela-workbench/internal/recipes"
	"github.com/moyuwangzi/tela-workbench/internal/refs"
	"github.com/moyuwangzi/tela-workbench/internal/skills"
	"github.com/moyuwangzi/tela-workbench/internal/store"
	"github.com/moyuwangzi/tela-workbench/internal/textutil"
)

var (
	rolesImage = []string{"character", "scene", "prop", "style"}
	rolesAudio = []string{"voice", "music", "sound"}
)

// Service manages films.
type Service struct {
	DB   *store.DB
	Refs refs.Roots
}

func checkID(pid string) error {
	s := strings.ReplaceAll(pid, "-", "")
	if s == "" {
		return apperr.User("项目编号无效")
	}
	for _, c := range s {
		if !(c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9') {
			return apperr.User("项目编号无效")
		}
	}
	return nil
}

// New makes an empty film.
func (s Service) New(title string) (*model.Project, error) {
	now := textutil.Now()
	title = strings.TrimSpace(title)
	if title == "" {
		title = "未命名短片"
	}
	p := &model.Project{ID: textutil.HexID(8), Title: title, Created: now, Updated: now, Rev: 1,
		Aspect: "9:16", Quality: "standard", Sound: "generate", Music: model.Music{Volume: 0.35},
		Skill: skills.Auto, LibraryMigrated: true}
	p.Normalize()
	return p, s.DB.PutProject(p)
}

// Load reads a film.
func (s Service) Load(pid string) (*model.Project, error) {
	if err := checkID(pid); err != nil {
		return nil, err
	}
	p, err := s.DB.GetProject(pid)
	if errors.Is(err, store.ErrNotFound) {
		return nil, apperr.User("项目不存在")
	}
	return p, err
}

// Delete removes a film (its takes stay in 作品).
func (s Service) Delete(pid string) error {
	if err := checkID(pid); err != nil {
		return err
	}
	return s.DB.DeleteProject(pid)
}

// Summary is one film in the list.
type Summary struct {
	ID      string  `json:"id"`
	Title   string  `json:"title"`
	Updated float64 `json:"updated"`
	Shots   int     `json:"shots"`
	Seconds float64 `json:"seconds"`
	Cover   *string `json:"cover"`
}

// Listing is every film, last changed first, with the poster of its first finished take as the cover.
func (s Service) Listing() ([]Summary, error) {
	projects, err := s.DB.ListProjects()
	if err != nil {
		return nil, err
	}
	out := []Summary{}
	for _, p := range projects {
		sum := Summary{ID: p.ID, Title: p.Title, Updated: p.Updated, Shots: len(p.Shots)}
		for _, sh := range p.Shots {
			sum.Seconds += sh.Seconds
		}
		jobs, err := s.DB.ListJobs(p.ID, 300)
		if err != nil {
			return nil, err
		}
		for i := len(jobs) - 1; i >= 0; i-- { // newest first: the last done one is the oldest
			if jobs[i].Status == model.Done && jobs[i].Poster != "" {
				u := refs.URL("o:" + string(jobs[i].Poster))
				sum.Cover = &u
				break
			}
		}
		out = append(out, sum)
	}
	return out, nil
}

// str is Python's str(v or "")[:n] for what JSON can hold.
func str(v any, n int) string {
	switch x := v.(type) {
	case string:
		return textutil.Trunc(x, n)
	case float64:
		if x == 0 {
			return ""
		}
		if x == math.Trunc(x) && math.Abs(x) < 1e15 { // a JSON integer
			return textutil.Trunc(strconv.FormatInt(int64(x), 10), n)
		}
		return textutil.Trunc(recipes.Repr(x), n)
	case bool:
		if x {
			return "True"
		}
	}
	return ""
}

// num is float(v) clamped to lo..hi, default when it is not a number.
func num(v any, def, lo, hi float64) float64 {
	var x float64
	switch t := v.(type) {
	case float64:
		x = t
	case bool:
		if t {
			x = 1
		}
	case string:
		f, err := strconv.ParseFloat(strings.TrimSpace(t), 64)
		if err != nil {
			return def
		}
		x = f
	default:
		return def
	}
	if math.IsNaN(x) {
		return def
	}
	return math.Max(lo, math.Min(hi, x))
}

func obj(v any) map[string]any {
	m, _ := v.(map[string]any)
	if m == nil {
		return map[string]any{}
	}
	return m
}

func list(v any) []any {
	l, _ := v.([]any)
	return l
}

func oneOf(v any, choices ...string) (string, bool) {
	s, ok := v.(string)
	if !ok {
		return "", false
	}
	for _, c := range choices {
		if s == c {
			return s, true
		}
	}
	return "", false
}

// Save checks and stores the film the page sends (a whole document; takes are not part of it).
func (s Service) Save(pid string, doc map[string]any) (*model.Project, error) {
	cur, err := s.Load(pid)
	if err != nil {
		return nil, err
	}
	cards := []model.Card{}
	ids := map[string]bool{}
	for _, raw := range list(doc["cards"]) {
		c := obj(raw)
		typ, roles := "image", rolesImage
		if c["type"] == "audio" {
			typ, roles = "audio", rolesAudio
		}
		src := str(c["src"], 200)
		if _, err := s.Refs.Resolve(src); err != nil { // must point at an existing upload or result
			return nil, err
		}
		card := model.Card{ID: str(c["id"], 16), Type: typ, Src: src, Name: str(c["name"], 30), Note: str(c["note"], 600)}
		if card.ID == "" {
			card.ID = textutil.HexID(6)
		}
		if card.Name == "" {
			card.Name = "未命名"
		}
		var ok bool
		if card.Role, ok = oneOf(c["role"], roles...); !ok {
			card.Role = roles[0]
		}
		ids[card.ID] = true
		cards = append(cards, card)
	}

	lib, err := s.DB.GetLibrary()
	if err != nil {
		return nil, err
	}
	castIn := cur.Cast
	if m, ok := doc["cast"].(map[string]any); ok {
		castIn = map[string][]string{}
		for _, k := range model.LibraryKinds {
			for _, id := range list(m[k]) {
				if s, ok := id.(string); ok {
					castIn[k] = append(castIn[k], s)
				}
			}
		}
	}
	cast := library.CleanCast(lib, castIn)
	inCast := map[string]bool{}
	for _, v := range cast {
		for _, id := range v {
			inCast[id] = true
		}
	}
	cleanRefs := func(raw any) []model.ShotRef {
		out := []model.ShotRef{}
		seen := map[string]bool{}
		for _, r := range list(raw) {
			m := obj(r)
			eid := str(m["id"], 16)
			items := []string{}
			for _, it := range list(m["items"]) {
				if model.Truthy(it) {
					items = append(items, str(it, 16))
				}
			}
			if len(items) > library.MaxItems {
				items = items[:library.MaxItems]
			}
			if eid != "" && inCast[eid] && !seen[eid] && len(items) > 0 {
				seen[eid] = true
				out = append(out, model.ShotRef{ID: eid, Items: items})
			}
		}
		return out
	}

	shots := []model.Shot{}
	for _, raw := range list(doc["shots"]) {
		sh := obj(raw)
		shot := model.Shot{ID: str(sh["id"], 16), Title: str(sh["title"], 60),
			Seconds: num(sh["seconds"], 4.0, 1.0, 20.0), Text: str(sh["text"], 4000),
			Dialogue: str(sh["dialogue"], 1000), Cards: []string{}, Refs: cleanRefs(sh["refs"]),
			Prompt: str(sh["prompt"], 20000), Chosen: model.OptStr(str(sh["chosen"], 40)),
			Adv: model.CleanShotAdv(sh["adv"])}
		if shot.ID == "" {
			shot.ID = textutil.HexID(6)
		}
		if shot.Keys, err = s.cleanKeys(sh["keys"], shot.Seconds); err != nil {
			return nil, err
		}
		for _, c := range list(sh["cards"]) {
			if id, ok := c.(string); ok && ids[id] {
				shot.Cards = append(shot.Cards, id)
			}
		}
		var ok bool
		if shot.Link, ok = oneOf(sh["link"], "chain", "extend"); !ok {
			shot.Link = "cut"
		}
		shots = append(shots, shot)
	}
	if len(shots) > 0 {
		shots[0].Link = "cut"
	}

	out := *cur
	if t := str(doc["title"], 80); t != "" {
		out.Title = t
	}
	if a, ok := doc["aspect"].(string); ok {
		if _, known := recipes.Aspects[a]; known {
			out.Aspect = a
		}
	}
	if q, ok := doc["quality"].(string); ok {
		if _, known := recipes.VideoMP()[q]; known {
			out.Quality = q
		}
	}
	if v, ok := oneOf(doc["sound"], "generate", "none"); ok {
		out.Sound = v
	}
	music := obj(doc["music"])
	out.Music = model.Music{Volume: num(music["volume"], 0.35, 0, 1)}
	if c, ok := music["card"].(string); ok && ids[c] {
		out.Music.Card = model.OptStr(c)
	}
	out.Style, out.Story, out.Logline = str(doc["style"], 1000), str(doc["story"], 4000), str(doc["logline"], 600)
	if v, ok := doc["board"].(string); ok { // a drawing deleted since drops out, like a keyframe
		if out.Board = str(v, 200); out.Board != "" {
			if path, err := s.Refs.Resolve(out.Board); err != nil || media.KindOf(path) != "image" {
				out.Board = ""
			}
		}
	}
	if v, ok := doc["skill"].(string); ok { // one this version does not have is dropped
		s, _ := skills.Get(v)
		if out.Skill = s.ID; v == skills.Auto {
			out.Skill = v
		}
	}
	if out.SkillWhy = str(doc["skill_why"], 200); out.Skill == "" || out.Skill == skills.Auto {
		out.SkillWhy = ""
	}
	out.Cards, out.Shots, out.Cast, out.LibraryMigrated = cards, shots, cast, true
	out.Updated, out.Rev = textutil.Now(), cur.Rev+1
	out.Normalize()
	return &out, s.DB.PutProject(&out)
}

// ShotIndex finds a shot in a film.
func ShotIndex(p *model.Project, sid string) (int, error) {
	for i, sh := range p.Shots {
		if sh.ID == sid {
			return i, nil
		}
	}
	return -1, apperr.User("镜头不存在（可能已被删除）")
}

// Takes are a shot's jobs, newest first.
func (s Service) Takes(pid, sid string) ([]*model.Job, error) {
	all, err := s.DB.ListJobs(pid, 300)
	if err != nil {
		return nil, err
	}
	var out []*model.Job
	for _, j := range all {
		if string(j.Shot) == sid {
			out = append(out, j)
		}
	}
	return out, nil
}

// MaxMidKeys bounds the keyframes inside a shot (besides its first and last frame).
const MaxMidKeys = 3

// cleanKeys keeps one first and one last frame and up to MaxMidKeys frames in between, each a picture that
// exists; a frame in between sits at least 0.3 s from either end.
func (s Service) cleanKeys(raw any, seconds float64) ([]model.ShotKey, error) {
	out := []model.ShotKey{}
	seen := map[string]bool{}
	mids := 0
	for _, r := range list(raw) {
		m := obj(r)
		pos, ok := oneOf(m["pos"], "first", "last", "mid")
		src := str(m["src"], 200)
		if !ok || src == "" || (pos != "mid" && seen[pos]) {
			continue
		}
		// a picture deleted since (or not a picture) drops out rather than block every save of the film
		if path, err := s.Refs.Resolve(src); err != nil || media.KindOf(path) != "image" {
			continue
		}
		k := model.ShotKey{Src: src, Pos: pos}
		if pos == "mid" {
			if mids >= MaxMidKeys {
				continue
			}
			mids++
			k.At = math.Round(num(m["at"], seconds/2, 0, seconds)*10) / 10
			k.At = math.Min(math.Max(k.At, 0.3), math.Max(0.3, seconds-0.3))
		}
		seen[pos] = true
		out = append(out, k)
	}
	return out, nil
}

// CurrentTake is the chosen take if it is done, else the newest plain take (as the storyboard shows it).
func (s Service) CurrentTake(pid string, shot *model.Shot) (*model.Job, error) {
	takes, err := s.Takes(pid, shot.ID)
	if err != nil {
		return nil, err
	}
	var done, plain []*model.Job
	for _, j := range takes {
		if j.Status == model.Done && j.Kind != "film" {
			if j.ID == string(shot.Chosen) {
				return j, nil
			}
			done = append(done, j)
			if j.Parent == "" {
				plain = append(plain, j)
			}
		}
	}
	switch {
	case len(plain) > 0:
		return plain[0], nil
	case len(done) > 0:
		return done[0], nil
	}
	return nil, nil
}

// MaxPics and MaxAudios bound what one shot may send.
const MaxPics, MaxAudios = 4, 2

// ShotMaterials are a shot's pictures and voices, checked against what one render takes.
func ShotMaterials(lib store.Library, doc *model.Project, shot *model.Shot) (pics, voices []library.Material, err error) {
	for _, c := range library.ShotCards(lib, doc, shot) {
		switch {
		case c.Type == "image":
			pics = append(pics, c)
		case c.Type == "audio" && (c.Role == "voice" || c.Role == "sound"):
			voices = append(voices, c)
		}
	}
	name := shot.Title
	if name == "" {
		name = "镜头"
	}
	if len(pics) > MaxPics {
		return nil, nil, apperr.User("「%s」选了 %d 张图，一个镜头最多 %d 张：在出场里点开演员、场景或道具，少勾几张", name, len(pics), MaxPics)
	}
	if len(voices) > MaxAudios {
		return nil, nil, apperr.User("「%s」选了 %d 段声音，一个镜头最多 %d 段", name, len(voices), MaxAudios)
	}
	return pics, voices, nil
}
