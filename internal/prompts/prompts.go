// Package prompts writes prompts with the AI provider, for every recipe and for the director.
//
// Video formats follow MiniMax's official H3 prompt-writing skill, downloaded into var/prompt_guides/ by
// internal/guides (not redistributed here):
//
//	base-en.txt  T2VA / I2VA / FL2VA / L2VA  (three core fields)
//	ref-en.txt   full-reference mode (six sections, <Picture N> / <Video N> / <Audio N>)
//
// Stills on the native MiniMax-H3-Image follow its official prompt expander (MiniMax-H3-Image-PE), whose
// prompts the same package downloads into var/prompt_guides/h3_image_pe/. Without them, the older
// single-paragraph rules are used. The rule texts themselves live in texts.json.
package prompts

import (
	"context"
	_ "embed"
	"encoding/json"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"

	"github.com/moyuwangzi/tela-workbench/internal/apperr"
	"github.com/moyuwangzi/tela-workbench/internal/llm"
	"github.com/moyuwangzi/tela-workbench/internal/media"
	"github.com/moyuwangzi/tela-workbench/internal/recipes"
	"github.com/moyuwangzi/tela-workbench/internal/skills"
	"github.com/moyuwangzi/tela-workbench/internal/store"
)

//go:embed texts.json
var textsJSON []byte

var tx struct {
	IdeogramRules      string               `json:"IDEOGRAM_RULES"`
	IdeogramEditSystem string               `json:"IDEOGRAM_EDIT_SYSTEM"`
	ImageRules         string               `json:"IMAGE_RULES"`
	CommonVideoRules   string               `json:"COMMON_VIDEO_RULES"`
	MotionRules        string               `json:"MOTION_RULES"`
	RemakeSwapRules    string               `json:"REMAKE_SWAP_RULES"`
	RemakeEditRules    string               `json:"REMAKE_EDIT_RULES"`
	ExtendRules        string               `json:"EXTEND_RULES"`
	DubRules           string               `json:"DUB_RULES"`
	ControlRules       string               `json:"CONTROL_RULES"`
	SoundRules         map[string]string    `json:"SOUND_RULES"`
	I2VLine            string               `json:"I2V_LINE"`
	SplitSystem        string               `json:"SPLIT_SYSTEM"`
	AnalyzeSystem      string               `json:"ANALYZE_SYSTEM"`
	CardLang           map[string][2]string `json:"CARD_LANG"`
	FrameEditSystem    string               `json:"FRAME_EDIT_SYSTEM"`
	RoleNames          map[string]string    `json:"ROLE_NAMES"`
	BaseFields         []string             `json:"BASE_FIELDS"`
	RefSections        []string             `json:"REF_SECTIONS"`
	T2IRatios          []string             `json:"T2I_RATIOS"`
}

func init() {
	if err := json.Unmarshal(textsJSON, &tx); err != nil {
		panic("prompts/texts.json: " + err.Error())
	}
}

// Writer writes prompts.
type Writer struct {
	LLM     llm.Chatter
	Planner recipes.Planner
	Guides  string // var/prompt_guides
	Derived string
	Library func() (store.Library, error) // the shared actors / scenes / props
	// Directing adds the directing rules, the film's look and their checks (directing.go). Off, the texts are
	// the ones the parity tests recorded.
	Directing bool
}

func (w *Writer) media() *media.Tools { return w.Planner.Media }

// Result is what the page gets back: the prompt, problems the checks still found, whether a retry was needed
// (and for MiniMax-H3-Image's expander the 画幅 it picked, under "aspect").
type Result map[string]any

func f2(x float64) string { return strconv.FormatFloat(x, 'f', 2, 64) }

// ------------------------------------------------------------------ guides

func (w *Writer) guide(name string) (string, error) {
	b, err := os.ReadFile(filepath.Join(w.Guides, name))
	if err != nil {
		return "", llm.Error("缺少官方 prompt 指南 %s：工作台启动时会自动下载，检查网络后重新打开工作台，或运行 workbench fetch-guides", name)
	}
	return string(b), nil
}

// GuidesReady reports whether the official guides have been fetched.
func GuidesReady(dir string) bool {
	for _, n := range []string{"SKILL.md", "base-en.txt", "ref-en.txt"} {
		if st, err := os.Stat(filepath.Join(dir, n)); err != nil || !st.Mode().IsRegular() {
			return false
		}
	}
	return true
}

func (w *Writer) withGuide(rules string, fullRef bool) (string, error) {
	text := rules + "\n\n===== OFFICIAL SKILL =====\n"
	for _, g := range []struct{ head, file string }{{"", "SKILL.md"}, {"\n\n===== OFFICIAL GUIDE (base modes) =====\n", "base-en.txt"},
		{"\n\n===== OFFICIAL GUIDE (full-reference mode) =====\n", "ref-en.txt"}} {
		if g.file == "ref-en.txt" && !fullRef {
			break
		}
		b, err := w.guide(g.file)
		if err != nil {
			return "", err
		}
		text += g.head + b
	}
	return text, nil
}

// ------------------------------------------------------------------ cleanup + checks

func stripFences(text string) string {
	t := strings.TrimSpace(text)
	if strings.HasPrefix(t, "```") {
		if i := strings.IndexByte(t, '\n'); i >= 0 {
			t = t[i+1:]
		} else {
			t = ""
		}
		if j := strings.LastIndex(t, "```"); j >= 0 {
			t = t[:j]
		}
	}
	return strings.TrimSpace(t)
}

func cutAfterParagraph(t, header string) string {
	i := strings.Index(t, header)
	if i < 0 {
		return t
	}
	if j := strings.Index(t[i:], "\n\n"); j >= 0 {
		return t[:i+j]
	}
	return t
}

// clean drops chatter around the prompt (local models sometimes add text before or after it).
func clean(format, text string) string {
	t := stripFences(text)
	if format == "image" || format == "compact" {
		return t
	}
	var start int
	var last string
	if format == "ref" {
		start = strings.Index(t, tx.RefSections[0])
		last = "overall_soundscape:"
		if strings.Contains(t, "non_diegetic_music:") {
			last = "non_diegetic_music:"
		}
	} else {
		start = -1
		for _, m := range []string{tx.I2VLine[:40], "How the reference pictures align", tx.BaseFields[0]} {
			if i := strings.Index(t, m); i >= 0 && (start < 0 || i < start) {
				start = i
			}
		}
		last = tx.BaseFields[len(tx.BaseFields)-1]
	}
	if start > 0 {
		t = t[start:]
	}
	return strings.TrimSpace(cutAfterParagraph(t, last))
}

var tagRE = regexp.MustCompile(`<(Picture|Video|Audio) (\d+)>`)

func usedTags(text string) map[string]bool {
	used := map[string]bool{}
	for _, m := range tagRE.FindAllString(text, -1) {
		used[m] = true
	}
	return used
}

func sortedKeys(m map[string]bool) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

func prefix(s string, n int) string {
	if r := []rune(s); len(r) > n {
		return string(r[:n])
	}
	return s
}

func check(format, text string, tags []string, firstLine string, extra []string) []string {
	problems := []string{}
	if strings.TrimSpace(text) == "" {
		return []string{"输出为空"}
	}
	missing := func(fields []string) []string {
		var out []string
		for _, f := range fields {
			if !strings.Contains(text, f) {
				out = append(out, strings.TrimSuffix(f, ":"))
			}
		}
		return out
	}
	if format == "base" {
		if m := missing(tx.BaseFields); len(m) > 0 {
			problems = append(problems, "缺少字段 "+strings.Join(m, "、"))
		}
	}
	if format == "ref" {
		if m := missing(tx.RefSections); len(m) > 0 {
			problems = append(problems, "缺少段落 "+strings.Join(m, "、"))
		}
	}
	if firstLine != "" && !strings.HasPrefix(strings.TrimLeft(text, " \t\n\r\v\f"), prefix(firstLine, 60)) {
		problems = append(problems, "第一行不是规定的对齐指令")
	}
	used := usedTags(text)
	if format == "base" && firstLine == "" && len(used) > 0 {
		problems = append(problems, "文生视频不应出现 "+strings.Join(sortedKeys(used), "、"))
	}
	if (format == "ref" || format == "image" || format == "compact") && len(tags) > 0 {
		known := map[string]bool{}
		for _, t := range append(append([]string{}, tags...), extra...) {
			known[t] = true
		}
		unknown := map[string]bool{}
		for t := range used {
			if !known[t] {
				unknown[t] = true
			}
		}
		if len(unknown) > 0 {
			problems = append(problems, "引用了不存在的素材 "+strings.Join(sortedKeys(unknown), "、"))
		}
		if format == "ref" {
			var unused []string
			for _, t := range tags {
				if !used[t] {
					unused = append(unused, t)
				}
			}
			if len(unused) > 0 {
				problems = append(problems, "没有用到素材 "+strings.Join(unused, "、"))
			}
		}
	}
	return problems
}

func chatParts(images []string, user string) []llm.Part {
	var parts []llm.Part
	for _, p := range images {
		parts = append(parts, llm.Image(p))
	}
	return append(parts, llm.Text(user))
}

func (w *Writer) chat(ctx context.Context, system, user string, images []string, temperature *float64) (string, error) {
	return w.LLM.Chat(ctx, system, chatParts(images, user), temperature, nil)
}

func (w *Writer) write(ctx context.Context, system, user string, images []string, format string, tags []string,
	firstLine string, extra []string) (Result, error) {
	return w.writeChecked(ctx, system, user, images, format, tags, firstLine, extra, nil)
}

// writeChecked asks for a prompt, checks it (more: checks besides the format) and lets the AI repair it once.
func (w *Writer) writeChecked(ctx context.Context, system, user string, images []string, format string, tags []string,
	firstLine string, extra []string, more func(string) []string) (Result, error) {
	check := func(text string) []string {
		problems := check(format, text, tags, firstLine, extra)
		if more != nil && strings.TrimSpace(text) != "" {
			problems = append(problems, more(text)...)
		}
		return problems
	}
	answer, err := w.chat(ctx, system, user, images, nil)
	if err != nil {
		return nil, err
	}
	text := clean(format, answer)
	if firstLine != "" && format == "base" && !strings.HasPrefix(text, prefix(firstLine, 60)) {
		// the alignment line is fixed text: put it in place rather than spend a retry on it
		if i := strings.Index(text, tx.BaseFields[0]); i >= 0 {
			text = firstLine + "\n\n" + text[i:]
		}
	}
	problems := check(text)
	retried := false
	if len(problems) > 0 {
		retried = true
		fix := user + "\n\nYour previous answer had problems: " + strings.Join(problems, "; ") + ".\nPrevious answer:\n" +
			text + "\n\nRewrite it so it follows the required format exactly."
		answer, err := w.chat(ctx, system, fix, images, nil)
		if err != nil {
			return nil, err
		}
		text = clean(format, answer)
		problems = check(text)
	}
	return Result{"prompt": text, "problems": problems, "retried": retried}, nil
}

// ------------------------------------------------------------------ MiniMax-H3-Image prompt expansion

var peFiles = []string{"t2i_system_prompt.txt", "t2i_task_prompt.txt", "edit_task_prompt.txt"}

func (w *Writer) peDir() string { return filepath.Join(w.Guides, "h3_image_pe") }

func (w *Writer) imagePEReady() bool {
	for _, n := range peFiles {
		if st, err := os.Stat(filepath.Join(w.peDir(), n)); err != nil || !st.Mode().IsRegular() {
			return false
		}
	}
	return true
}

func gcd(a, b int) int {
	for b != 0 {
		a, b = b, a%b
	}
	return a
}

// ratioText is a reduced W:H; a ratio within 1.5 % of a common one is named by it.
func ratioText(w, h float64) string {
	for _, r := range tx.T2IRatios {
		a, b := splitRatio(r)
		if math.Abs((w/h)/(a/b)-1) < 0.015 {
			return r
		}
	}
	g := gcd(int(w), int(h))
	if g == 0 {
		g = 1
	}
	return fmt.Sprintf("%d:%d", int(w)/g, int(h)/g)
}

func splitRatio(r string) (float64, float64) {
	a, b, _ := strings.Cut(r, ":")
	x, _ := strconv.ParseFloat(a, 64)
	y, _ := strconv.ParseFloat(b, 64)
	return x, y
}

// readRatio parses a W:H the expander returned.
func readRatio(r string) (float64, bool) {
	a, b, ok := strings.Cut(r, ":")
	if !ok {
		return 0, false
	}
	x, err1 := strconv.ParseFloat(strings.TrimSpace(a), 64)
	y, err2 := strconv.ParseFloat(strings.TrimSpace(b), 64)
	if err1 != nil || err2 != nil || y == 0 {
		return 0, false
	}
	return x / y, true
}

// closestAspect is the 画幅 option nearest to a W:H the expander returned ("" if it can't be read).
func closestAspect(ratio string) string {
	target, ok := readRatio(ratio)
	if !ok || target <= 0 {
		return ""
	}
	best, bestD := "", math.Inf(1)
	for _, r := range recipes.ImageAspects {
		a, b := splitRatio(r)
		if d := math.Abs(math.Log(target / (a / b))); d < bestD {
			best, bestD = r, d
		}
	}
	return best
}

// pyFormat is Python's str.format with one positional argument.
func pyFormat(tmpl, arg string) string {
	var b strings.Builder
	for i := 0; i < len(tmpl); i++ {
		switch {
		case strings.HasPrefix(tmpl[i:], "{{"):
			b.WriteByte('{')
			i++
		case strings.HasPrefix(tmpl[i:], "}}"):
			b.WriteByte('}')
			i++
		case strings.HasPrefix(tmpl[i:], "{}"):
			b.WriteString(arg)
			i++
		case strings.HasPrefix(tmpl[i:], "{0}"):
			b.WriteString(arg)
			i += 2
		default:
			b.WriteByte(tmpl[i])
		}
	}
	return b.String()
}

func (w *Writer) peJSON(ctx context.Context, system string, parts []llm.Part, keyRatio string, tags []string) (Result, error) {
	read := func(text string) (string, string, []string) {
		data, err := extractJSON(text)
		if err != nil {
			return "", "", []string{"AI 没有按规定输出 JSON"}
		}
		m, _ := data.(map[string]any)
		caption := strings.TrimSpace(pyStr(m["expanded_caption"]))
		ratio := strings.TrimSpace(pyStr(m[keyRatio]))
		probs := []string{}
		if caption == "" {
			probs = append(probs, "expanded_caption 是空的")
		}
		known := map[string]bool{}
		for _, t := range tags {
			known[t] = true
		}
		unknown := map[string]bool{}
		for t := range usedTags(caption) {
			if !known[t] {
				unknown[t] = true
			}
		}
		if len(unknown) > 0 {
			probs = append(probs, "引用了不存在的素材 "+strings.Join(sortedKeys(unknown), "、"))
		}
		return caption, ratio, probs
	}
	answer, err := w.LLM.Chat(ctx, system, parts, nil, nil)
	if err != nil {
		return nil, err
	}
	caption, ratio, probs := read(answer)
	retried := false
	if len(probs) > 0 {
		retried = true
		fix := "Your previous answer had problems: " + strings.Join(probs, "; ") + ". Answer again: output only the " +
			"required two-field JSON object (expanded_caption and " + keyRatio + "), nothing else."
		answer, err := w.LLM.Chat(ctx, system, append(append([]llm.Part{}, parts...), llm.Text(fix)), nil, nil)
		if err != nil {
			return nil, err
		}
		c2, r2, p2 := read(answer)
		if c2 != "" || caption == "" {
			caption, ratio, probs = c2, r2, p2
		}
	}
	return Result{"prompt": caption, "ratio": ratio, "problems": probs, "retried": retried}, nil
}

// pyStr is Python's str(v or "") for what JSON can hold.
func pyStr(v any) string {
	switch x := v.(type) {
	case nil:
		return ""
	case string:
		return x
	case bool:
		if x {
			return "True"
		}
		return ""
	case float64:
		if x == 0 {
			return ""
		}
		if x == math.Trunc(x) && math.Abs(x) < 1e15 {
			return strconv.FormatInt(int64(x), 10)
		}
		return recipes.Repr(x)
	}
	b, _ := json.Marshal(v)
	return string(b)
}

func (w *Writer) imagePE(ctx context.Context, idea string, mats []recipes.Material, aspect string) (Result, error) {
	var pics []recipes.Material
	for _, m := range mats {
		if m.Kind == "image" {
			pics = append(pics, m)
		}
	}
	read := func(name string) (string, error) {
		b, err := os.ReadFile(filepath.Join(w.peDir(), name))
		return string(b), err
	}
	if len(pics) == 0 { // text to image
		system, err := read("t2i_system_prompt.txt")
		if err != nil {
			return nil, err
		}
		task, err := read("t2i_task_prompt.txt")
		if err != nil {
			return nil, err
		}
		in := strings.TrimSpace(idea)
		if in == "" {
			in = "(empty)"
		}
		res, err := w.peJSON(ctx, strings.TrimSpace(system), []llm.Part{llm.Text(pyFormat(task, in))}, "aspect_ratio", nil)
		if err != nil {
			return nil, err
		}
		ratio, _ := res["ratio"].(string)
		known := false
		for _, r := range tx.T2IRatios {
			known = known || r == ratio
		}
		if !known {
			ratio = ""
		}
		res["aspect"] = nil // 画幅「自动」: use the ratio the expander picked for this picture
		if aspect == "auto" && ratio != "" {
			res["aspect"] = nilIfEmpty(closestAspect(ratio))
		}
		delete(res, "ratio")
		return res, nil
	}
	// image editing: the fixed task prompt first (a shared prefix), then each picture after its label
	task, err := read("edit_task_prompt.txt")
	if err != nil {
		return nil, err
	}
	n := len(pics)
	parts := []llm.Part{llm.Text(task), llm.Text(fmt.Sprintf("Reference Image Count:\n%d input image(s), labeled <Picture 1> through <Picture %d>.", n, n))}
	var first media.Info
	for i, m := range pics {
		info, err := w.media().Probe(m.Path)
		if err != nil {
			return nil, err
		}
		if i == 0 {
			first = info
		}
		parts = append(parts, llm.Text(fmt.Sprintf("Reference Media:\n- <Picture %d> [aspect_ratio %s]", i+1,
			ratioText(float64(info.Width), float64(info.Height)))), llm.Image(m.Path))
	}
	selection := aspect
	if aspect == "auto" {
		selection = "adaptive"
	}
	instruction := strings.TrimSpace(idea)
	if instruction == "" {
		instruction = "Improve <Picture 1> while keeping its content."
	}
	parts = append(parts, llm.Text("\nUser Editing Instruction (JSON string):\n"+pyJSONString(instruction)+
		"\n\nUser Aspect Ratio Selection:\n"+selection+"\n\n"+
		"Apply the instructions above to the supplied inputs and reference images. Output only the required two-field JSON object."))
	tags := make([]string, len(pics))
	for i, m := range pics {
		tags[i] = m.Tag
	}
	res, err := w.peJSON(ctx, "", parts, "target_aspect_ratio", tags)
	if err != nil {
		return nil, err
	}
	ratio, _ := res["ratio"].(string)
	delete(res, "ratio")
	res["aspect"] = nil
	if aspect == "auto" && ratio != "" {
		// 「跟随素材」 already follows the source exactly; switch only when the edit asks for another canvas
		if r, ok := readRatio(ratio); ok && first.Height > 0 &&
			math.Abs(r/(float64(first.Width)/float64(first.Height))-1) > 0.03 {
			res["aspect"] = nilIfEmpty(closestAspect(ratio))
		}
	}
	return res, nil
}

func nilIfEmpty(s string) any {
	if s == "" {
		return nil
	}
	return s
}

// pyJSONString is json.dumps(s, ensure_ascii=False): like Go's encoding, without HTML escaping.
func pyJSONString(s string) string {
	var b strings.Builder
	enc := json.NewEncoder(&b)
	enc.SetEscapeHTML(false)
	enc.Encode(s)
	return strings.TrimSuffix(b.String(), "\n")
}

// ------------------------------------------------------------------ recipes

var kindWhat = map[string]string{"image": "a picture", "video": "a video clip", "audio": "an audio clip"}

func materialLines(mats []recipes.Material) string {
	lines := make([]string, len(mats))
	for i, m := range mats {
		lines[i] = "- " + m.Tag + ": " + kindWhat[m.Kind] + " the user put in the '" + m.Label + "' slot"
	}
	return strings.Join(lines, "\n")
}

// sheet is a contact sheet of the part of a video that will actually be used.
func (w *Writer) sheet(path string, start, seconds float64) (string, error) {
	stem := strings.TrimSuffix(filepath.Base(path), filepath.Ext(path))
	out := filepath.Join(w.Derived, fmt.Sprintf("sheet_%s_%s_%s.jpg", stem,
		strconv.FormatFloat(start, 'f', 1, 64), strconv.FormatFloat(seconds, 'f', 1, 64)))
	if _, err := os.Stat(out); err != nil {
		if err := w.media().ContactSheet(path, out, 6, start, seconds); err != nil {
			return "", err
		}
	}
	return out, nil
}

func firstOf(mats []recipes.Material, kind string) *recipes.Material {
	for i := range mats {
		if mats[i].Kind == kind {
			return &mats[i]
		}
	}
	return nil
}

// ForRecipe writes the prompt for a recipe from the user's idea and materials.
// Inpaint is what 局部重绘 adds: the painted mask (a ref, "" = none), and whether the painted part is redrawn
// on its own close up (细节放大重画), when the prompt must describe that part alone.
type Inpaint struct {
	Mask    string
	CloseUp bool
}

func (w *Writer) ForRecipe(ctx context.Context, recipeID, idea string, inputs map[string][]string, seconds float64,
	sound string, videoStart float64, aspect string, inpaint Inpaint) (Result, error) {
	r := recipes.ByID(recipeID)
	if r == nil {
		return nil, llm.Error("未知配方 %s", recipeID)
	}
	mats, err := w.Planner.Materials(r, inputs)
	if err != nil {
		return nil, llm.Error("%s，放好素材后 AI 才能按素材写 prompt", apperr.Message(err))
	}
	var pl *recipes.Plan
	if r.Kind == "video" {
		in := map[string]any{}
		for k, v := range inputs {
			list := make([]any, len(v))
			for i, x := range v {
				list[i] = x
			}
			in[k] = list
		}
		pl, err = w.Planner.Plan(recipeID, map[string]any{"inputs": in, "seconds": seconds, "video_start": videoStart})
		if err != nil {
			return nil, err
		}
		seconds = pl.Seconds
	}
	var images, tags []string
	for _, m := range mats {
		if m.Kind == "image" {
			images = append(images, m.Path)
		}
		tags = append(tags, m.Tag)
	}
	ideaText := strings.TrimSpace(idea)
	if ideaText == "" {
		ideaText = "(no text idea: work from the materials)"
	}
	user := "User idea (may be in Chinese):\n" + ideaText

	if r.Remake != "" {
		vid := firstOf(mats, "video")
		sheet, err := w.sheet(vid.Path, pl.VideoStart, pl.Seconds)
		if err != nil {
			return nil, err
		}
		var audio []string
		soundLine := "The result is silent: say so in overall_soundscape; non_diegetic_music is N/A."
		if sound == "keep" && pl.GuideHasAudio {
			audio = []string{"<Audio 1>"}
			soundLine = "The source soundtrack is kept: overall_soundscape is 'Matches <Audio 1> verbatim.' and non_diegetic_music is N/A."
		}
		if r.Remake == "edit" {
			pins := []string{sheet}
			for _, m := range mats {
				if m.Slot == "pin" {
					pins = append(pins, m.Path)
				}
			}
			system := tx.RemakeEditRules + "\nTarget duration: " + f2(seconds) + " seconds."
			return w.write(ctx, system, user, pins, "compact", []string{"<Video 1>"}, "", audio)
		}
		var chars []recipes.Material
		var imgs []string
		swapTags := []string{"<Video 1>"}
		for _, m := range mats {
			if m.Slot == "character" {
				chars = append(chars, m)
				imgs = append(imgs, m.Path)
				swapTags = append(swapTags, m.Tag)
			}
		}
		system, err := w.withGuide(tx.CommonVideoRules+"\n"+tx.RemakeSwapRules+"\n"+soundLine+"\nTarget duration: "+
			f2(seconds)+" seconds.\nMaterials:\n"+materialLines(chars)+
			"\n- <Video 1>: the source video the user put in the '原视频' slot", true)
		if err != nil {
			return nil, err
		}
		return w.write(ctx, system, user, append(imgs, sheet), "ref", swapTags, "", audio)
	}

	if recipeID == "inpaint" { // 局部重绘: the AI sees the painted mask after the pictures
		system := tx.ImageRules
		if w.Planner.Rules.SlotFor(recipeID, nil) == "image" && w.Planner.Ideogram() {
			system = tx.IdeogramRules
		}
		if inpaint.CloseUp {
			system += "\n" + inpaintCloseUpRules
		} else {
			system += "\n" + inpaintRules
		}
		if len(mats) > 0 {
			system += "\n- The attached pictures are " + strings.Join(tags, ", ") + " in this order."
		}
		pics := images
		if inpaint.Mask != "" {
			if path, err := w.Planner.Refs.Resolve(inpaint.Mask); err == nil {
				pics = append(append([]string{}, images...), path)
				system += "\n- The LAST attached image is not a material: it is the user's mask over <Picture 1>, " +
					"white = the area that is redrawn, black = kept exactly. Describe what goes in the white area."
			}
		}
		return w.write(ctx, system, user, pics, "image", tags, "", nil)
	}
	nativeImage := r.Kind == "image" && w.Planner.Rules.SlotFor(recipeID, nil) == "image"
	if nativeImage && w.Planner.Ideogram() {
		if recipeID == "imgedit" && len(images) == 1 {
			return w.write(ctx, tx.IdeogramEditSystem, user, images, "image", nil, "", nil)
		}
		system := tx.IdeogramRules
		if recipeID == "imgedit" {
			system += "\n- This is an edit of the first image combined with the other images: describe the " +
				"finished picture, naming what comes from each image by position."
		}
		return w.write(ctx, system, user, images, "image", nil, "", nil)
	}
	if nativeImage && w.imagePEReady() {
		return w.imagePE(ctx, idea, mats, aspect)
	}
	if recipeID == "image" || recipeID == "imgedit" {
		system := tx.ImageRules
		if recipeID == "imgedit" {
			system += "\n- This is an EDIT of <Picture 1>: describe the finished edited image. Name what changes, " +
				"and state that everything the user did not mention in <Picture 1> stays exactly the same."
		}
		if len(mats) > 0 {
			system += "\n- The attached pictures are " + strings.Join(tags, ", ") + " in this order. Where a subject, " +
				"outfit or style from a picture should appear, name it with its exact label followed by a " +
				"short description, e.g. '<Picture 1> the young woman with a black bob ...'."
		}
		return w.write(ctx, system, user, images, "image", tags, "", nil)
	}

	cut := ". A clip this short has no time for a cut."
	if seconds > 8 {
		cut = fmt.Sprintf(", or the action needs it; at most %d cuts.", int(math.Floor(seconds/6)))
	}
	base := []string{tx.CommonVideoRules, "Target duration: " + f2(seconds) + " seconds. Timestamps must fit inside it.",
		"Use ONE continuous shot (no cut) unless the user idea explicitly asks for a cut or a new angle" + cut}
	if rule := tx.SoundRules[sound]; rule != "" {
		base = append(base, rule)
	}
	guided := func(fullRef bool) (string, error) {
		rules := strings.Join(base, "\n")
		if w.Directing && !r.Extend && !r.Dub && !r.Control && !r.GuideVideo {
			rules += shotDirecting(seconds, fullRef, "", skills.Skill{})
		}
		return w.withGuide(rules, fullRef)
	}

	// the camera move the idea asks for is checked shot by shot, as in the director
	var camera func(string) []string
	if w.Directing {
		camera = func(text string) []string { return boardCamera(text, ideaText) }
	}
	switch {
	case r.Extend:
		vid := firstOf(mats, "video")
		stem := strings.TrimSuffix(filepath.Base(vid.Path), filepath.Ext(vid.Path))
		last := filepath.Join(w.Derived, "last_"+stem+".png")
		if _, err := os.Stat(last); err != nil {
			if err := w.media().LastFrame(vid.Path, last); err != nil {
				return nil, err
			}
		}
		anchor := float64(recipes.ExtendAnchor) / media.FPS
		total := float64(pl.TotalFrames) / media.FPS
		base[1] = "Target duration: " + f2(total) + " seconds. Timestamps must fit inside it."
		base = append(base, strings.NewReplacer("{anchor:.2f}", f2(anchor), "{total:.2f}", f2(total)).Replace(tx.ExtendRules))
		system, err := guided(false)
		if err != nil {
			return nil, err
		}
		return w.write(ctx, system, user, []string{last}, "base", nil, "", nil)
	case r.Dub:
		vid := firstOf(mats, "video")
		sheet, err := w.sheet(vid.Path, pl.VideoStart, pl.ClipSeconds)
		if err != nil {
			return nil, err
		}
		base = []string{tx.CommonVideoRules, "Target duration: " + f2(pl.ClipSeconds) + " seconds. Timestamps must fit inside it.", tx.DubRules}
		system, err := guided(false)
		if err != nil {
			return nil, err
		}
		return w.write(ctx, system, user, []string{sheet}, "base", nil, "", nil)
	case r.Control:
		vid := firstOf(mats, "video")
		sheet, err := w.sheet(vid.Path, pl.VideoStart, pl.Seconds)
		if err != nil {
			return nil, err
		}
		var pics []recipes.Material
		var picPaths, picTags []string
		for _, m := range mats {
			if m.Kind == "image" {
				pics = append(pics, m)
				picPaths = append(picPaths, m.Path)
				picTags = append(picTags, m.Tag)
			}
		}
		base = append(base, tx.ControlRules)
		if len(pics) == 0 {
			base = append(base, "Mode: T2VA. Start directly with the three core fields; no alignment instruction. The LAST "+
				"attached image is the contact sheet of the structure video: it has no label, never reference it in the prompt.")
			system, err := guided(false)
			if err != nil {
				return nil, err
			}
			return w.write(ctx, system, user, []string{sheet}, "base", nil, "", nil)
		}
		base = append(base, "Mode: full-reference (six sections). The materials, in label order:\n"+materialLines(pics)+
			"\nThe attached pictures are, in order: "+strings.Join(picTags, ", ")+
			", then one unlabeled contact sheet of the structure video (never reference it).")
		system, err := guided(true)
		if err != nil {
			return nil, err
		}
		return w.write(ctx, system, user, append(picPaths, sheet), "ref", picTags, "", nil)
	case recipeID == "t2v":
		base = append(base, "Mode: T2VA. Start directly with the three core fields; no alignment instruction.")
		system, err := guided(false)
		if err != nil {
			return nil, err
		}
		return w.writeChecked(ctx, system, user, nil, "base", nil, "", nil, camera)
	case recipeID == "i2v":
		base = append(base, "Mode: I2VA. The attached image is the first frame <Picture 1>. The first line MUST be "+
			"exactly:\n"+tx.I2VLine+"\nthen a blank line, then the three core fields. Shot 1 starts from "+
			"the composition, subject and scene of <Picture 1> and develops forward.")
		system, err := guided(false)
		if err != nil {
			return nil, err
		}
		return w.writeChecked(ctx, system, user, images, "base", tags, tx.I2VLine, nil, camera)
	case recipeID == "fl2v":
		line := fl2vLine(seconds)
		base = append(base, "Mode: FL2VA with a single shot. The first attached image is the first frame (Picture 1), "+
			"the second is the last frame (Picture 2). The first line MUST be exactly:\n"+line+"\nthen a "+
			"blank line, then the three core fields describing a continuous path from the first frame to the last frame.")
		system, err := guided(false)
		if err != nil {
			return nil, err
		}
		return w.writeChecked(ctx, system, user, images, "base", tags, line, nil, camera)
	}

	if recipeID == "board" {
		return w.boardPrompt(ctx, user, ideaText, mats, images, tags, seconds, sound)
	}

	// full-reference modes
	var picTags []string
	for _, m := range mats {
		if m.Kind == "image" {
			picTags = append(picTags, m.Tag)
		}
	}
	base = append(base, "Mode: full-reference (six sections). The materials, in label order:\n"+materialLines(mats)+
		"\nThe attached pictures are, in order: "+strings.Join(picTags, ", ")+
		". Audio clips cannot be attached; rely on the user's notes for them.")
	if recipeID == "motion" {
		base = append(base, tx.MotionRules)
		vid := firstOf(mats, "video")
		sheet, err := w.sheet(vid.Path, pl.VideoStart, pl.Seconds)
		if err != nil {
			return nil, err
		}
		images = append(images, sheet)
	}
	system, err := guided(true)
	if err != nil {
		return nil, err
	}
	if recipeID == "motion" { // the camera follows the guide video
		camera = nil
	}
	return w.writeChecked(ctx, system, user, images, "ref", tags, "", nil, camera)
}

func fl2vLine(seconds float64) string {
	return "How the reference pictures align with the target video — Picture 1 (from Shot 1) aligns with " +
		"the 0.00-second mark of the target video; Picture 2 (from Shot 1) aligns with the " +
		f2(seconds) + "-second mark of the target video."
}

// ------------------------------------------------------------------ JSON answers

func extractJSON(text string) (any, error) {
	t := stripFences(text)
	start := -1
	for _, i := range []int{strings.Index(t, "{"), strings.Index(t, "[")} {
		if i >= 0 && (start < 0 || i < start) {
			start = i
		}
	}
	end := max(strings.LastIndex(t, "}"), strings.LastIndex(t, "]"))
	if start < 0 || end < start {
		return nil, llm.Error("AI 没有返回可读的结构化结果，再试一次")
	}
	var v any
	if err := json.Unmarshal([]byte(t[start:end+1]), &v); err != nil {
		return nil, llm.Error("AI 返回的结构化结果格式不对，再试一次")
	}
	return v, nil
}

// inpaintRules: 局部重绘 redraws only a painted part of <Picture 1>; the prompt still describes the whole
// finished picture, so the new part matches the rest.
const inpaintRules = "- This is an INPAINT of <Picture 1>: only a painted area is redrawn, everything else stays " +
	"pixel for pixel. Describe the whole finished picture in one paragraph, putting the detail into what the user " +
	"wants in the painted area (shape, material, colour, light and shadow matching the surroundings). When the " +
	"user wants something removed, describe what is there instead (e.g. 'an empty wooden table top'), never the " +
	"removed object."

// inpaintCloseUpRules: with 细节放大重画 tela crops around the painted part and renders that crop as a picture of
// its own, so a prompt about the whole scene would paint the whole scene (a second face) into the crop.
const inpaintCloseUpRules = "- This is a CLOSE-UP INPAINT of <Picture 1>: only the small painted area is redrawn, " +
	"rendered on its own as a close-up crop and pasted back. Describe ONLY what is inside that crop as a close-up " +
	"(e.g. 'close-up of two hands holding white tulips, soft light from the left, blurred window behind'), with " +
	"the photo's style, light and grain. Never describe the whole scene or people who are outside the crop: they " +
	"would be painted into it."
