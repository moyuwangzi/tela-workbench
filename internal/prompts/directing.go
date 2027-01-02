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
			"they face, and one or two landmarks. What they hold, wear or stand beside is complete and in its place in the " +
			"very first frame, unless the text has it arrive. It stays so until a movement you describe changes it.",
		"- Write an action as something visible: which part of the body, which way, how far, how fast, what it touches, and " +
			"how it settles. Turn feelings into eyes, brows, mouth, hands and breathing; do not explain them. Breath itself is invisible: no cloud, mist or vapour at " +
			"the mouth, which looks like smoke, unless the text asks for freezing cold.",
		"- An expression the text names (a smile, tears, fright) has to be seen by the viewer: turn the face towards the " +
			"camera, begin it early enough to last at least a second, and write it at full strength (\"a wide smile that shows " +
			"her teeth and lifts her cheeks\"), not as a hint, unless the text says it is faint.",
		"- One thing leads at a time. Whoever is not acting stays nearly still but alive: a blink, a breath, moving cloth.",
		"- Camera: one idea for the whole shot, either static or a single move with a reason. Do not chain moves.",
		"- A camera move is an action of its own, as important as the subject's. Give the framing it starts from and the " +
			"framing it ends on by name (\"from a medium shot of the two of them, to a close-up of her face; by then the table and his " +
			"hands have left the frame below\"), say what leaves or enters the frame on the way, start it in " +
			"the first second and let it arrive only in the last half second, without a stop on the way. Name the amplitude: a " +
			"push in or pull back the text asks for has large amplitude, even when it is slow or gentle, and only one it calls " +
			"slight has less; medium shows as a modest change, small is hardly visible. In a push in things leave the frame, in " +
			"a pull back new things enter at its edges and nothing leaves. Whatever the text names as the end of the move " +
			"(\"to her and the box\") is still whole inside the frame at the end: say where in the frame it is then. A move changes the whole picture, so " +
			"never write beside it that the frame, the background or the drawing stays still or fixed: only a subject can " +
			"hold its pose while the camera moves.",
		"- Describe a subject's appearance once, and only what this framing shows. After that use its label or a few words; " +
			"do not list the outfit again in every section.",
		fmt.Sprintf("- Length: %s stays under %d words. Spend them on movement, position and light.", body, maxWords(seconds, fullRef)),
	}
	if rule := speechRule(seconds, dialogue); rule != "" {
		r = append(r, rule)
	}
	return "\n\n===== DIRECTING =====\nThese rules decide WHAT you describe; the official guide decides the format.\n" + strings.Join(r, "\n") + lookRules(skill)
}

func speechRule(seconds float64, dialogue string) string {
	s := speechSeconds(dialogue)
	if s == 0 {
		return ""
	}
	return fmt.Sprintf("- The spoken lines take about %.1f of the %s seconds: say when each begins, and give the "+
		"speaker no second big action while speaking.", s, f2(seconds))
}

// lookRules hold one clip to the film's look ("" when none was chosen).
func lookRules(skill skills.Skill) string {
	if skill.ID == "" {
		return ""
	}
	text := "\n\nThe film's look, chosen by the user. Name it at the opening of the description, and never describe the " +
		"video as anything else:\n" + skill.Look + "\n\nHow this look moves and is shot:\n" + skill.Shot
	if skill.Sound != "" {
		text += "\n\nHow it sounds:\n" + skill.Sound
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
func directingProblems(text string, seconds float64, fullRef bool, wish, dialogue string, skill skills.Skill) []string {
	out := append(cameraProblems(text, wish), filmProblems(text, dialogue, skill)...)
	if m := bodyRE.FindStringSubmatch(text); m != nil {
		if n, most := len(strings.Fields(m[1])), maxWords(seconds, fullRef); n > most*13/10 {
			out = append(out, fmt.Sprintf("描述太长：%d 个词，这个时长最多 %d 个", n, most))
		}
	}
	return out
}

// filmProblems: a look that is not the film's, and lines left out or changed.
func filmProblems(text, dialogue string, skill skills.Skill) []string {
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
	return out
}

var (
	// a move the text asks for, in the languages of the interface
	wishMoveRE = regexp.MustCompile(`推近|推进|推向|推到|推镜|拉远|拉开|拉到|拉镜|横移|平移|摇到|摇向|摇镜|跟拍|跟随拍|升起|环绕|俯冲|` +
		`(?i:\b(?:push(?:es)?[- ]in|pull(?:s)?[- ](?:back|out)|zooms?|pans?|tilts?|dolly|tracking shot|orbits?|` +
		`acerca(?:rse)?|aleja(?:rse)?|panorámica|travelling)\b)`)
	moveRE = regexp.MustCompile(`(?i)\b(?:camera|frame|framing|view|lens|shot)\b[^.]{0,80}\b(?:push|pull|pan|tilt|doll(?:y|ie)|track|` +
		`zoom|crane|orbit|follow|glid|slid|drift|ris|descend|mov|widen|tighten|arc|travel|truck|sweep|swoop)(?:s|es|ing|ed)?\b`)
	// the official guide's words for a move; H3 renders a small one as almost none
	tinyMoveRE = regexp.MustCompile(`(?i)\bcamera\b[^.]{0,60}\b(?:small|slight|tiny|minimal) amplitude`)
	// a push or pull without an amplitude comes out weak, or only starts near the end
	wishPushRE = regexp.MustCompile(`推近|推进|推向|推到|推镜|拉远|拉开|拉到|拉镜|(?i:\b(?:push(?:es)?[- ]in|pull(?:s)?[- ](?:back|out)|acerca(?:rse)?|aleja(?:rse)?)\b)`)
	pushRE     = regexp.MustCompile(`(?i)\b(?:push|pull|zoom|doll(?:y|ie))(?:s|es|ing|ed|d)?\b`)
	// tested side by side: a requested push in at medium amplitude comes out as a modest change
	mediumPushRE = regexp.MustCompile(`(?i)\b(?:push|pull)(?:s|es|ing|ed)?\b[^.]{0,80}\b(?:medium|moderate) amplitude`)
	amplitudeRE  = regexp.MustCompile(`(?i)\bamplitude\b`)
	wishTinyRE   = regexp.MustCompile(`轻微|微微|略微|稍微|小幅|(?i:\b(?:slight(?:ly)?|subtle|subtly|barely|ligeramente|leve)\b)`)
	// "the rest of the drawing stays still": beside a move it wins, and the camera barely moves
	frozenRE = regexp.MustCompile(`(?i)\b(?:frame|framing|background|drawing|picture|image|composition|scenery|set|room|camera|` +
		`everything else)\b(?: \w+){0,2} (?:stays?|remains?|holds?|is kept|keeps?|is) (?:completely |perfectly |entirely |absolutely )?` +
		`(?:still|fixed|static|locked|frozen|motionless|unchanged|steady in place)\b`)
)

// cameraProblems: a move the user asked for is missing, or is written away by a frame that stays still.
func cameraProblems(text, wish string) []string {
	body := text
	if m := bodyRE.FindStringSubmatch(text); m != nil {
		body = m[1]
	}
	moves := moveRE.MatchString(body)
	if !moves && wishMoveRE.MatchString(wish) {
		return []string{"没有写出要求的运镜（the camera move the text asks for is missing）"}
	}
	if m := tinyMoveRE.FindString(body); m != "" && wishMoveRE.MatchString(wish) && !wishTinyRE.MatchString(wish) {
		return []string{"要求的运镜写得太小，画面上看不出来（the text asks for this camera move: give it medium or large amplitude）"}
	}
	if wishPushRE.MatchString(wish) && !wishTinyRE.MatchString(wish) && mediumPushRE.MatchString(body) {
		return []string{"要求的推拉幅度写得不够（the text asks for this push or pull: give it large amplitude）"}
	}
	if m := frozenRE.FindString(body); moves && m != "" {
		return []string{fmt.Sprintf("写了运镜，又说画面不动（the camera moves, so do not write %q）", m)}
	}
	if wishPushRE.MatchString(wish) && pushRE.MatchString(body) && !wishTinyRE.MatchString(wish) && !amplitudeRE.MatchString(body) {
		return []string{"没有写运镜的幅度（say how far the camera move goes: medium or large amplitude）"}
	}
	return nil
}

// tooMuchSpeech warns about lines that do not fit the shot; only the user can fix that.
func tooMuchSpeech(seconds float64, dialogue string) []string {
	if s := speechSeconds(dialogue); s > seconds {
		return []string{fmt.Sprintf("台词大约要说 %.0f 秒，这一镜只有 %.1f 秒", math.Ceil(s), seconds)}
	}
	return nil
}
