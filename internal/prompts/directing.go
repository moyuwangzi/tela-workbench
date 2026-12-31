package prompts

import (
	"fmt"
	"math"
	"regexp"
	"strings"
	"unicode"

	"github.com/moyuwangzi/tela-workbench/internal/model"
	"github.com/moyuwangzi/tela-workbench/internal/skills"
)

// Directing rules: what goes into a prompt (the official guide decides its format). They keep a short clip from
// being filled with more than it can show, and hold a film to one look. The steps are fixed: the AI writes, the
// checks below read the answer, and it gets one chance to repair it (writeChecked).

// maxBeats is how many separate actions fit in a clip: about one every two and a half seconds.
func maxBeats(seconds float64) int { return min(6, max(1, int(math.Round(seconds/2.5)))) }

// maxWords bounds the body of a prompt. The official guide gives 350-500 words for full-reference prompts and
// examples of about 100 for the base modes; short clips stay at the low end.
func maxWords(seconds float64, fullRef bool) int {
	if fullRef {
		return int(min(500, max(280, 180+30*seconds)))
	}
	return int(min(320, max(120, 60+20*seconds)))
}

func plural(n int, one string) string {
	if n == 1 {
		return "1 " + one
	}
	return fmt.Sprintf("%d %ss", n, one)
}

// shotDirecting are the rules for one clip, with the film's look when one was chosen.
func shotDirecting(seconds float64, fullRef bool, dialogue string, skill skills.Skill) string {
	body := "integrated_multimodal_description"
	if fullRef {
		body = "detailed_description"
	}
	r := []string{
		fmt.Sprintf("- Budget: %s s has room for at most %s, each one main action by one subject. If the text asks "+
			"for more, keep what the user names, in order, and join small movements into one; never add events, people or "+
			"props the user did not ask for.", f2(seconds), plural(maxBeats(seconds), "action beat")),
		"- Tell the beats in time order and say roughly when each begins (\"in the first second\", \"at about 2.5 " +
			"seconds\"). Cover the clip to its last moment; the last beat comes to rest instead of starting something new.",
		"- Start by placing everything: where each subject stands in the frame (left, centre, right; near, far), which way " +
			"they face, what they hold, and one or two fixed landmarks. It stays so until a movement you describe changes it.",
		"- Write an action as something visible: which part of the body, which way, how far, how fast, what it touches, and " +
			"how it settles. Turn feelings into eyes, brows, mouth, hands and breath; do not explain them.",
		"- One thing leads at a time. Whoever is not acting stays nearly still but alive: a blink, a breath, moving cloth.",
		"- Camera: one idea for the whole shot, either static or a single move with a reason. Do not chain moves.",
		"- Describe a subject's appearance once, and only what this framing shows. After that use its label or a few words; " +
			"do not list the outfit again in every section.",
		fmt.Sprintf("- Length: %s stays under %d words. Spend them on movement, position and light.", body, maxWords(seconds, fullRef)),
	}
	if s := speechSeconds(dialogue); s > 0 {
		r = append(r, fmt.Sprintf("- The spoken lines take about %.1f of the %s seconds: say when each begins, and give the "+
			"speaker no second big action while speaking.", s, f2(seconds)))
	}
	text := "\n\n===== DIRECTING =====\nThese rules decide WHAT you describe; the official guide decides the format.\n" + strings.Join(r, "\n")
	if skill.ID != "" {
		text += "\n\nThe film's look, chosen by the user. Name it at the opening of the description, and never describe the " +
			"video as anything else:\n" + skill.Look + "\n\nHow this look moves and is shot:\n" + skill.Shot
		if skill.Sound != "" {
			text += "\n\nHow it sounds:\n" + skill.Sound
		}
	}
	return text
}

// splitDirecting are the rules for splitting a story.
func splitDirecting(skill skills.Skill) string {
	text := "\n\n===== DIRECTING =====\n" +
		"- One shot holds about one action per two and a half seconds. When a shot needs more, split it or give it time.\n" +
		"- Spoken lines take time: about 4 Chinese characters or 2.5 English words a second, plus a second to react. A " +
		"shot must be long enough for its lines.\n" +
		"- Each shot shows something new: a place, a reaction, a detail or a result. Change the framing from shot to shot.\n" +
		"- In 'text' say where the characters stand and what they hold when it matters, and end each shot in a state the " +
		"next one can start from.\n" +
		"- The first shot raises a question; the last one answers it and holds still for a moment."
	if skill.ID != "" {
		text += "\n\nThe film's look: " + skill.Look + "\n" + skill.Storyboard
	}
	return text
}

// lookOf is the "Visual style" line of a film: the user's words, on top of the chosen look.
func lookOf(doc *model.Project, skill skills.Skill) string {
	style := strings.TrimSpace(doc.Style)
	switch {
	case skill.ID != "" && style != "":
		return skill.Look + " The user adds: " + style
	case skill.ID != "":
		return skill.Look
	case style != "":
		return style
	}
	return "not set: take it from the attached pictures; without pictures choose one that suits the text, and name it"
}

// FilmStyle is a film's look for a still of it (a keyframe picture).
func FilmStyle(doc *model.Project) string {
	if s, ok := skills.Get(doc.Skill); ok {
		return lookOf(doc, s)
	}
	return strings.TrimSpace(doc.Style)
}

// ------------------------------------------------------------------ dialogue

var (
	speakerRE = regexp.MustCompile(`^[^:：，。！？、…,.!?“”"「」（）()]{0,24}\pL[^:：，。！？、…,.!?“”"「」（）()]{0,24}(?:（[^）]*）|\([^)]*\))?\s*[:：]\s*`)
	// the next speaker on the same line: "姐（电话）：… 弟：…"
	nextSpeakerRE = regexp.MustCompile(`\s+([^\s:：，。！？、…,.!?“”"「」（）()]*\pL[^\s:：，。！？、…,.!?“”"「」（）()]*\s?(?:（[^）]*）|\([^)]*\))?[:：])`)
	asideRE       = regexp.MustCompile(`（[^）]*）|\([^)]*\)`)
)

// spokenLines are the words said in a shot's 台词 field: one line each, without the speaker's name and asides.
func spokenLines(dialogue string) []string {
	var out []string
	for _, l := range strings.Split(nextSpeakerRE.ReplaceAllString(dialogue, "\n$1"), "\n") {
		l = asideRE.ReplaceAllString(speakerRE.ReplaceAllString(strings.TrimSpace(l), ""), "")
		if letters(l) != "" {
			out = append(out, strings.TrimSpace(l))
		}
	}
	return out
}

// letters is text without spaces and punctuation, in lower case (the guide has the AI tidy punctuation).
func letters(s string) string {
	return strings.Map(func(r rune) rune {
		if unicode.IsLetter(r) || unicode.IsNumber(r) || unicode.IsMark(r) {
			return unicode.ToLower(r)
		}
		return -1
	}, s)
}

// speechSeconds is about how long the lines take to say.
func speechSeconds(dialogue string) float64 {
	secs := 0.0
	for _, l := range spokenLines(dialogue) {
		word := false
		for _, r := range l {
			switch {
			case unicode.In(r, unicode.Han, unicode.Hiragana, unicode.Katakana, unicode.Hangul):
				secs, word = secs+1/4.5, false
			case unicode.IsLetter(r) || unicode.IsNumber(r) || r == '\'' || r == '’':
				if !word {
					secs, word = secs+1/2.6, true
				}
			default:
				word = false
			}
		}
	}
	return secs
}

// ------------------------------------------------------------------ checks

var bodyRE = regexp.MustCompile(`(?s)(?:integrated_multimodal_description|detailed_description):(.*?)(?:\n\s*overall_soundscape:|$)`)

// directingProblems are what the AI should repair: a look that is not the film's, changed lines, too long a body.
func directingProblems(text string, seconds float64, fullRef bool, dialogue string, skill skills.Skill) []string {
	var out []string
	if c := skill.Contradictions(text); len(c) > 0 {
		out = append(out, "画风和选定的不一致："+strings.Join(c, "、"))
	}
	said := letters(text)
	for _, l := range spokenLines(dialogue) {
		if !strings.Contains(said, letters(l)) {
			out = append(out, "台词漏了或被改动："+prefix(l, 40))
		}
	}
	if m := bodyRE.FindStringSubmatch(text); m != nil {
		if n, most := len(strings.Fields(m[1])), maxWords(seconds, fullRef); n > most*13/10 {
			out = append(out, fmt.Sprintf("描述太长：%d 个词，这个时长最多 %d 个", n, most))
		}
	}
	return out
}

// tooMuchSpeech warns about lines that do not fit the shot; only the user can fix that.
func tooMuchSpeech(seconds float64, dialogue string) []string {
	if s := speechSeconds(dialogue); s > seconds {
		return []string{fmt.Sprintf("台词大约要说 %.0f 秒，这一镜只有 %.1f 秒", math.Ceil(s), seconds)}
	}
	return nil
}
