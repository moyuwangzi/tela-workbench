package prompts

import (
	"context"
	"fmt"
	"math"
	"sort"
	"strconv"
	"strings"

	"github.com/moyuwangzi/tela-workbench/internal/library"
	"github.com/moyuwangzi/tela-workbench/internal/llm"
	"github.com/moyuwangzi/tela-workbench/internal/media"
	"github.com/moyuwangzi/tela-workbench/internal/model"
	"github.com/moyuwangzi/tela-workbench/internal/recipes"
	"github.com/moyuwangzi/tela-workbench/internal/skills"
	"github.com/moyuwangzi/tela-workbench/internal/store"
)

func (w *Writer) library() (store.Library, error) {
	if w.Library == nil {
		return store.Library{}, nil
	}
	return w.Library()
}

func roleName(role string) string {
	if n, ok := tx.RoleNames[role]; ok {
		return n
	}
	return role
}

func orNone(s, none string) string {
	if s == "" {
		return none
	}
	return s
}

func (w *Writer) cardsBrief(doc *model.Project, lib store.Library) string {
	var lines []string
	for _, c := range doc.Cards {
		if c.Role == "music" {
			continue
		}
		lines = append(lines, fmt.Sprintf("- %s (%s, %s): %s", c.Name, roleName(c.Role), c.Type, orNone(c.Note, "no description")))
	}
	if shared := library.Brief(lib, doc.Cast); shared != "" {
		lines = append(lines, shared)
	}
	return orNone(strings.Join(lines, "\n"), "(no cards)")
}

// SplitShot is one shot the AI planned.
type SplitShot struct {
	Title    string          `json:"title"`
	Seconds  int             `json:"seconds"`
	Text     string          `json:"text"`
	Dialogue string          `json:"dialogue"`
	Cards    []string        `json:"cards"`
	Refs     []model.ShotRef `json:"refs"`
	Link     string          `json:"link"`
}

// SplitStory has the AI break a story into shots; with a sketched storyboard (doc.Board) into one shot per panel.
func (w *Writer) SplitStory(ctx context.Context, doc *model.Project, story string, total float64, count int) (map[string]any, error) {
	lib, err := w.library()
	if err != nil {
		return nil, err
	}
	system, style := tx.SplitSystem, orNone(doc.Style, "not set")
	if w.Directing {
		skill, _ := skills.Get(doc.Skill)
		system += splitDirecting(skill)
		if skill.ID != "" {
			style = lookOf(doc, skill)
		}
	}
	user := "Story idea:\n" + strings.TrimSpace(story) + "\n\nVisual style for the whole film: " + style +
		"\nAvailable cards:\n" + w.cardsBrief(doc, lib) + "\n\nTotal duration: about " + strconv.FormatFloat(math.RoundToEven(total), 'f', 0, 64) + " seconds."
	var images []string
	panels := 0
	if doc.Board != "" {
		path, err := w.Planner.Refs.Resolve(doc.Board)
		if err != nil {
			return nil, err
		}
		images = []string{path}
		read, err := w.boardPanels(ctx, user, images, nil, maxFilmPanels)
		if err != nil {
			return nil, err
		}
		panels = len(read)
		system += boardSplit(panels)
		user += panelList(read, "Panel %[1]d = shot %[1]d")
	} else if count > 0 {
		user += fmt.Sprintf(" Use exactly %d shots.", count)
	}
	temp := 0.8
	var obj map[string]any
	var isObj bool
	var shots []any
	for ask := user; ; {
		answer, err := w.chat(ctx, system, ask, images, &temp)
		if err != nil {
			return nil, err
		}
		data, err := extractJSON(answer)
		if err != nil {
			return nil, err
		}
		if obj, isObj = data.(map[string]any); isObj {
			shots, _ = obj["shots"].([]any)
		} else {
			shots, _ = data.([]any)
		}
		if panels == 0 || len(shots) == panels || ask != user {
			break
		}
		ask = user + fmt.Sprintf("\n\nYour previous answer had %s for %s. Answer again with one shot for every panel, in order.",
			plural(len(shots), "shot"), plural(panels, "panel"))
	}
	if len(shots) == 0 {
		return nil, llm.Error("AI 没有给出分镜，再试一次")
	}
	names := map[string]string{}
	for _, c := range doc.Cards {
		if c.Role != "music" {
			names[c.Name] = c.ID
		}
	}
	entries := library.ByName(lib, doc.Cast)
	out := []SplitShot{}
	for i, raw := range shots {
		s, ok := raw.(map[string]any)
		if !ok {
			continue
		}
		secs := 4.0
		if v := pyStr(s["seconds"]); v != "" {
			f, err := strconv.ParseFloat(v, 64)
			if err != nil {
				return nil, llm.Error("AI 给的镜头时长看不懂：%s", v)
			}
			secs = f
		}
		var picked []string
		cards := []string{}
		refs := []model.ShotRef{}
		seen := map[string]bool{}
		list, _ := s["cards"].([]any)
		for _, x := range list {
			n, _ := x.(string)
			picked = append(picked, n)
			if id, ok := names[n]; ok {
				cards = append(cards, id)
			}
		}
		for _, n := range picked {
			if seen[n] {
				continue
			}
			seen[n] = true
			if e, ok := entries[n]; ok {
				if _, own := names[n]; !own {
					if items := library.DefaultItems(e); len(items) > 0 {
						refs = append(refs, model.ShotRef{ID: e.ID, Items: items})
					}
				}
			}
		}
		link := "cut"
		if i > 0 && s["link"] == "chain" {
			link = "chain"
		}
		if w.Directing { // lines the shot has no time for: make it longer
			secs = math.Max(secs, math.Ceil(speechSeconds(pyStr(s["dialogue"]))+0.5))
		}
		out = append(out, SplitShot{Title: prefix(pyStr(s["title"]), 40), Seconds: max(2, min(15, int(secs))),
			Text: pyStr(s["text"]), Dialogue: pyStr(s["dialogue"]), Cards: cards, Refs: refs, Link: link})
	}
	logline := ""
	if isObj {
		logline = pyStr(obj["logline"])
	}
	res := map[string]any{"logline": logline, "shots": out}
	if panels > 0 {
		res["panels"] = panels // the page says so when the AI still missed one
	}
	return res, nil
}

// nextShot is the shot after this one in the film (nil at the end).
func nextShot(doc *model.Project, shot *model.Shot) *model.Shot {
	for i := range doc.Shots {
		if doc.Shots[i].ID == shot.ID && i+1 < len(doc.Shots) {
			return &doc.Shots[i+1]
		}
	}
	return nil
}

// ShotPrompt compiles one storyboard shot into an H3 prompt. Labels follow director.ShotMaterials.
func (w *Writer) ShotPrompt(ctx context.Context, doc *model.Project, shot, prev *model.Shot, chained bool, firstFrame string, extend bool) (string, error) {
	res, err := w.ShotPromptResult(ctx, doc, shot, prev, chained, firstFrame, extend)
	if err != nil {
		return "", err
	}
	p, _ := res["prompt"].(string)
	return p, nil
}

// ShotPromptResult is ShotPrompt with the checks' problems, for the page.
func (w *Writer) ShotPromptResult(ctx context.Context, doc *model.Project, shot, prev *model.Shot, chained bool, firstFrame string, extend bool) (Result, error) {
	lib, err := w.library()
	if err != nil {
		return nil, err
	}
	used := library.ShotCards(lib, doc, shot)
	var pics, voices []library.Material
	for _, c := range used {
		if c.Type == "image" {
			pics = append(pics, c)
		}
		if c.Type == "audio" && (c.Role == "voice" || c.Role == "sound") {
			voices = append(voices, c)
		}
	}
	if len(voices) > 0 && len(pics) == 0 {
		if pic, ok := library.VoicePicture(shot, chained, extend); ok {
			pics = append(pics, pic)
		}
	}
	secs := shot.Seconds
	if secs == 0 {
		secs = 4
	}
	seconds := float64(media.FramesFor(secs)) / media.FPS
	style := orNone(doc.Style, "live-action, cinematic")
	var skill skills.Skill
	if w.Directing {
		skill, _ = skills.Get(doc.Skill)
		style = lookOf(doc, skill)
	}
	story := []string{"Visual style for the whole film: " + style,
		"Film logline: " + orNone(doc.Logline, "(none)"),
		"This shot (" + f2(seconds) + " s): " + shot.Text}
	if shot.Dialogue != "" {
		story = append(story, "Spoken lines (keep verbatim): "+shot.Dialogue)
	}
	if prev != nil {
		story = append(story, "Previous shot: "+prev.Text)
	}
	if next := nextShot(doc, shot); w.Directing && next != nil && next.Text != "" {
		story = append(story, "Next shot (do not show it; only end where it can begin): "+next.Text)
	}
	var names []string
	for _, c := range used {
		names = append(names, "- "+c.Name+": "+c.Note)
	}
	user := strings.Join(story, "\n")
	if len(names) > 0 {
		user += "\nCards in this shot:\n" + strings.Join(names, "\n")
	}
	base := []string{tx.CommonVideoRules, "Target duration: " + f2(seconds) + " seconds.",
		"This is ONE shot of a longer film: keep to a single continuous shot unless the text asks for a cut."}
	if extend {
		anchor := float64(recipes.ExtendAnchor) / media.FPS
		total := float64(media.FramesFor(float64(recipes.ExtendAnchor+media.FramesFor(seconds))/media.FPS)) / media.FPS
		base[1] = "Target duration: " + f2(total) + " seconds."
		base = append(base, "The first "+f2(anchor)+" seconds are the end of the previous shot, locked as they are (picture and "+
			"sound); the shot carries on from there without a cut, in the same place and light, continuing the "+
			"action, the camera move and the sound. Describe what happens from "+f2(anchor)+" s on.")
	} else if chained {
		base = append(base, "The shot continues directly from the final frame of the previous shot (supplied to the model "+
			"as the first frame): no cut at the start, same place, light and positions; continue the action.")
	}
	// keyframes, numbered as tela does: the cast pictures, then the frames pinned in between, then the opening
	// frame (the shot's own, or the previous shot's last frame), then the closing frame
	first, last, mids := shot.Keyframes(chained, extend)
	type keyPic struct {
		path, what string
		at         float64
		label      bool // false: the previous shot's frame, never named in the prompt
	}
	var keys []keyPic
	for _, k := range mids {
		keys = append(keys, keyPic{k.Src, "a keyframe the video must show exactly", k.At, true})
	}
	switch {
	case first != "":
		keys = append(keys, keyPic{first, "the opening frame", 0, true})
	case chained: // without the frame itself when the page asks for a prompt ahead of the render
		keys = append(keys, keyPic{firstFrame, "the previous shot's final frame (the shot continues from it)", 0, false})
	}
	if last != "" {
		keys = append(keys, keyPic{last, "the closing frame", seconds, true})
	}
	for i := range keys {
		if !keys[i].label {
			continue
		}
		p, err := w.Planner.Refs.Resolve(keys[i].path)
		if err != nil {
			return nil, err
		}
		keys[i].path = p
	}
	keyPaths := func() []string {
		var out []string
		for _, k := range keys {
			if k.path != "" {
				out = append(out, k.path)
			}
		}
		return out
	}
	panels, boardTag := 0, ""
	if shot.Board != "" { // the sketch goes after the cast, as the render sends it (web.projectRender)
		path, err := w.Planner.Refs.Resolve(shot.Board)
		if err != nil {
			return nil, err
		}
		var seen, labels []string
		for i, c := range pics {
			p, err := w.Planner.Refs.Resolve(c.Src)
			if err != nil {
				return nil, err
			}
			seen, labels = append(seen, p), append(labels, fmt.Sprintf("<Picture %d>", i+1))
		}
		boardTag = fmt.Sprintf("<Picture %d>", len(pics)+1)
		ask := "The user's text for this drawing:\n" + shot.Text
		if shot.Dialogue != "" {
			ask += "\nSpoken lines: " + shot.Dialogue
		}
		if len(names) > 0 {
			ask += "\nWho and what appears, in picture order:\n" + strings.Join(names, "\n")
		}
		read, err := w.boardPanels(ctx, ask, append(seen, path), append(labels, boardTag), maxPanels)
		if err != nil {
			return nil, err
		}
		panels = len(read)
		user += panelList(read, "Panel %[1]d = [Shot %[1]d]")
		pics = append(pics, library.Material{Type: "image", Src: shot.Board, Name: "storyboard", Role: "board",
			Note: "a rough drawing of the framing, never shown in the video"})
		base[2] = fmt.Sprintf("This is one piece of a longer film, made from the storyboard %s: exactly %s.", boardTag, plural(panels, "shot"))
	}
	guided := func(fullRef bool) (string, error) {
		rules := strings.Join(base, "\n")
		if panels > 0 {
			rules += shotBoard(panels, seconds, boardTag, shot.Dialogue, chained || first != "", skill)
		} else if w.Directing {
			rules += shotDirecting(seconds, fullRef, shot.Dialogue, skill)
		}
		return w.withGuide(rules, fullRef)
	}
	write := func(system string, images []string, format string, tags []string, firstLine string, extra []string) (Result, error) {
		if panels > 0 {
			length := seconds
			if extend { // cut times count from the start of the locked part
				length += float64(recipes.ExtendAnchor) / media.FPS
			}
			res, err := w.writeChecked(ctx, system, user, images, format, tags, firstLine, extra, func(text string) []string {
				return append(append(boardProblems(text, panels, length, boardTag), boardCamera(text, shot.Text)...),
					filmProblems(text, shot.Dialogue, skill)...)
			})
			if err == nil {
				res["panels"] = panels
				res["problems"] = append(append(res["problems"].([]string), tooManyPanels(panels, seconds)...), tooMuchSpeech(seconds, shot.Dialogue)...)
			}
			return res, err
		}
		if !w.Directing {
			return w.write(ctx, system, user, images, format, tags, firstLine, extra)
		}
		res, err := w.writeChecked(ctx, system, user, images, format, tags, firstLine, extra, func(text string) []string {
			return directingProblems(text, seconds, format == "ref", shot.Text, shot.Dialogue, skill)
		})
		if err == nil {
			res["problems"] = append(res["problems"].([]string), tooMuchSpeech(seconds, shot.Dialogue)...)
		}
		return res, err
	}
	if len(pics) > 0 || len(voices) > 0 {
		var images []string
		for i, c := range pics {
			if c.Src == "" { // the end of the shot before (library.VoicePicture)
				if firstFrame != "" {
					images = append(images, firstFrame)
				} else {
					pics[i].Note += notAttached("")
				}
				continue
			}
			p, err := w.Planner.Refs.Resolve(c.Src)
			if err != nil {
				return nil, err
			}
			images = append(images, p)
		}
		images = append(images, keyPaths()...)
		var lines, tags, picTags, keyTags, keyLines []string
		for i, c := range pics {
			role := "reference"
			if n, ok := tx.RoleNames[c.Role]; ok {
				role = n
			}
			lines = append(lines, fmt.Sprintf("- <Picture %d>: card '%s' (%s) — %s", i+1, c.Name, role, c.Note))
			picTags = append(picTags, fmt.Sprintf("<Picture %d>", i+1))
		}
		for i, k := range keys {
			n := len(pics) + i + 1
			if !k.label {
				keyLines = append(keyLines, fmt.Sprintf("- Picture %d (no label, never reference it): %s%s", n, k.what, notAttached(k.path)))
				continue
			}
			tag := fmt.Sprintf("<Picture %d>", n)
			keyTags = append(keyTags, tag)
			keyLines = append(keyLines, fmt.Sprintf("- %s: %s at %s s", tag, k.what, f2(k.at)))
		}
		switch {
		case len(keyTags) == 0 && firstFrame != "": // only the shot before: as it always read
			base = append(base, "The LAST attached image is the previous shot's final frame. It has no label: never "+
				"reference it, just continue from it.")
		case len(keyTags) > 0:
			base = append(base, "After the cards come keyframes, pictures the video must pass through at fixed times:\n"+
				strings.Join(keyLines, "\n")+"\nIn detailed_description follow them in time order and say when the shot "+
				"reaches each one (for example \"at 2.00 s the frame matches <Picture 3>\"); the action between them must "+
				"lead naturally from one to the next. Do not list keyframes in subject_definitions.")
		}
		for i, c := range voices {
			role := "None" // Python's str(ROLE_NAMES.get(role)) for a role it does not know
			if n, ok := tx.RoleNames[c.Role]; ok {
				role = n
			}
			lines = append(lines, fmt.Sprintf("- <Audio %d>: card '%s' (%s) — %s", i+1, c.Name, role, c.Note))
			tags = append(tags, fmt.Sprintf("<Audio %d>", i+1))
		}
		base = append(base, "Mode: full-reference (six sections). Materials in label order:\n"+strings.Join(lines, "\n")+
			"\nThe attached pictures are, in order: "+strings.Join(append(append([]string{}, picTags...), keyTags...), ", ")+
			". Characters keep fully_preserved identity and outfit; locations keep their look.")
		system, err := guided(true)
		if err != nil {
			return nil, err
		}
		return write(system, images, "ref", append(picTags, tags...), "", keyTags)
	}
	switch {
	case extend:
		var frameOnly []string
		if firstFrame != "" {
			frameOnly = []string{firstFrame}
		}
		base = append(base, "Mode: T2VA. Start directly with the three core fields; no alignment instruction. The attached "+
			"image is the previous shot's final frame, for reference only: never label or reference it.")
		system, err := guided(false)
		if err != nil {
			return nil, err
		}
		return write(system, frameOnly, "base", nil, "", nil)
	case len(keys) == 1 && keys[0].at == 0 && len(mids) == 0, len(keys) == 0 && chained:
		// one opening frame: image-to-video
		what := "the shot's opening frame; the shot starts from it and develops forward"
		if first == "" {
			what = "the previous shot's final frame"
		}
		base = append(base, "Mode: I2VA. The first line MUST be exactly:\n"+tx.I2VLine+"\nthen a blank line, then the three "+
			"core fields. <Picture 1> is "+what+".")
		system, err := guided(false)
		if err != nil {
			return nil, err
		}
		return write(system, keyPaths(), "base", []string{"<Picture 1>"}, tx.I2VLine, nil)
	case len(keys) > 0:
		var descr []string
		type numbered struct {
			n  int
			at float64
		}
		var order []numbered
		for i, k := range keys {
			order = append(order, numbered{i + 1, k.at})
			descr = append(descr, fmt.Sprintf("Picture %d is %s (%s s)%s", i+1, k.what, f2(k.at), notAttached(k.path)))
		}
		sort.SliceStable(order, func(a, b int) bool { return order[a].at < order[b].at })
		var parts []string
		for _, o := range order {
			parts = append(parts, fmt.Sprintf("Picture %d (from Shot 1) aligns with the %s-second mark of the target video", o.n, f2(o.at)))
		}
		line := "How the reference pictures align with the target video — " + strings.Join(parts, "; ") + "."
		base = append(base, "Mode: keyframes with a single shot ("+strings.Join(descr, "; ")+"). The first line MUST be "+
			"exactly:\n"+line+"\nthen a blank line, then the three core fields describing one continuous shot that "+
			"passes through the keyframes in time order.")
		system, err := guided(false)
		if err != nil {
			return nil, err
		}
		var tags []string
		for i := range keys {
			tags = append(tags, fmt.Sprintf("<Picture %d>", i+1))
		}
		return write(system, keyPaths(), "base", tags, line, nil)
	}
	base = append(base, "Mode: T2VA. Start directly with the three core fields; no alignment instruction.")
	system, err := guided(false)
	if err != nil {
		return nil, err
	}
	return write(system, nil, "base", nil, "", nil)
}

// KeyframePrompt writes the prompt of a 关键帧 picture drawn for a shot, from the idea and the cast pictures.
func (w *Writer) KeyframePrompt(ctx context.Context, idea string, inputs map[string][]string, aspect string) (string, error) {
	res, err := w.ForRecipe(ctx, "image", idea, inputs, 0, "", 0, aspect, Inpaint{})
	if err != nil {
		return "", err
	}
	p, _ := res["prompt"].(string)
	return p, nil
}

// DubPrompt writes the prompt of a director 重新配音 (the whole take, its picture kept).
func (w *Writer) DubPrompt(ctx context.Context, idea string, inputs map[string][]string) (string, error) {
	res, err := w.ForRecipe(ctx, "dub", idea, inputs, 0, "generate", 0, "auto", Inpaint{})
	if err != nil {
		return "", err
	}
	p, _ := res["prompt"].(string)
	return p, nil
}

func notAttached(path string) string {
	if path == "" {
		return ", not attached here"
	}
	return ""
}

var cardRoles = map[string]bool{"character": true, "scene": true, "prop": true, "style": true}

// AnalyzeCard has the AI name and describe a picture as a card, in the interface language.
func (w *Writer) AnalyzeCard(ctx context.Context, path, lang string) (map[string]any, error) {
	l, ok := tx.CardLang[lang]
	if !ok {
		l = tx.CardLang["zh"]
	}
	system := strings.NewReplacer("{lang}", l[0], "{examples}", l[1]).Replace(tx.AnalyzeSystem)
	temp := 0.3
	answer, err := w.chat(ctx, system, "Describe this picture.", []string{path}, &temp)
	if err != nil {
		return nil, err
	}
	data, err := extractJSON(answer)
	if err != nil {
		return nil, err
	}
	m, ok := data.(map[string]any)
	if !ok {
		return nil, llm.Error("AI 返回的结构化结果格式不对，再试一次")
	}
	role, _ := m["role"].(string)
	if !cardRoles[role] {
		role = "character"
	}
	return map[string]any{"name": prefix(pyStr(m["name"]), 40), "role": role, "note": pyStr(m["note"])}, nil
}

// FrameEditPrompt writes the prompt of an 「AI 改首帧」 job from the user's idea and the grabbed frame.
func (w *Writer) FrameEditPrompt(ctx context.Context, idea, frame string, ideogram bool) (string, error) {
	system := tx.FrameEditSystem
	if ideogram {
		system = tx.IdeogramEditSystem
	}
	res, err := w.write(ctx, system, "The edit (may be in Chinese): "+idea, []string{frame}, "image", nil, "", nil)
	if err != nil {
		return "", err
	}
	p, _ := res["prompt"].(string)
	return p, nil
}
