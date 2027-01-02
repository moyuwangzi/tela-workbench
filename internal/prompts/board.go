package prompts

import (
	"context"
	"fmt"
	"regexp"
	"strconv"
	"strings"

	"github.com/moyuwangzi/tela-workbench/internal/llm"
	"github.com/moyuwangzi/tela-workbench/internal/recipes"
	"github.com/moyuwangzi/tela-workbench/internal/skills"
)

// 分镜草稿: a rough drawing of the panels guides one video of several shots. Two fixed steps: the AI reads the
// drawing panel by panel, then writes the prompt from that list, which also says how many shots there must be.

const (
	maxPanels     = 9
	maxFilmPanels = 24  // 导演台: every panel becomes a shot of its own
	panelMin      = 1.2 // seconds a panel needs at least
)

const boardReadSystem = `You read a rough storyboard drawing for a film crew.
%s

The LAST attached picture is the storyboard. %s
Output ONLY JSON: {"panels": [{"framing": "view size, height and angle", "placement": "who and what is where, how large, facing which way, cut off by which edge", "action": "the pose or movement, with the user's words for this panel taken in", "lines": "coloured lines: what they are and how they run, or empty", "camera": "the camera move the user asks for, or empty"}]}
Write in English, short and exact.`

// boardPanels has the AI read the drawing, the last of images (at most limit panels).
func (w *Writer) boardPanels(ctx context.Context, user string, images []string, tags []string, limit int) ([]map[string]any, error) {
	others := "There are no other pictures."
	if len(tags) > 1 {
		others = "The pictures before it, " + strings.Join(tags[:len(tags)-1], ", ") + ", show how the people, things and places really look."
	}
	system, temp := fmt.Sprintf(boardReadSystem, skills.Board.Read, others), 0.2
	for try := 0; ; try++ {
		answer, err := w.chat(ctx, system, user, images, &temp)
		if err != nil {
			return nil, err
		}
		data, _ := extractJSON(answer)
		obj, _ := data.(map[string]any)
		list, _ := obj["panels"].([]any)
		var out []map[string]any
		for _, x := range list {
			if p, ok := x.(map[string]any); ok && (pyStr(p["framing"]) != "" || pyStr(p["placement"]) != "") {
				out = append(out, p)
			}
		}
		if len(out) > limit {
			return nil, llm.Error("草稿里有 %d 格，一次最多 %d 格，分成两张画", len(out), limit)
		}
		if len(out) > 0 {
			return out, nil
		}
		if try == 1 {
			return nil, llm.Error("AI 没看懂这张分镜草稿：格子之间留出边框，再试一次")
		}
	}
}

// panelList is the drawing as read, for the call that writes from it. head names panel %d.
func panelList(panels []map[string]any, head string) string {
	text := "\n\nThe storyboard, read panel by panel:"
	for i, p := range panels {
		text += "\n" + fmt.Sprintf(head, i+1)
		for _, k := range []string{"framing", "placement", "action", "lines", "camera"} {
			if v := strings.TrimSpace(pyStr(p[k])); v != "" {
				text += "; " + k + ": " + v
			}
		}
	}
	return text
}

// boardSplit are the rules for splitting a story whose storyboard is drawn already. The prompt of each shot is
// written later from its 'text' alone, so the text has to carry what the panel shows.
func boardSplit(panels int) string {
	return "\n\n===== STORYBOARD =====\n" + fmt.Sprintf("The user has drawn the storyboard, so the shots are decided: plan exactly %s, "+
		"panel 1 is shot 1 and so on, in the same order, none left out, merged or added. This goes before every rule above "+
		"about how many shots there are and how the framing changes.\n", plural(panels, "shot")) +
		"- 'text' begins with the panel's framing: view size, height and angle. Then who and what is where in the frame (left, " +
		"centre, right; near, far), how large, facing which way and cut off by which edge; then the action; then the camera. " +
		"Whoever films the shot reads only 'text' and never sees the drawing: leave out nothing the panel decides.\n" +
		"- Say what a figure or a coloured line stands for (a person by card name, a thread, light, wind). Never write of a panel, " +
		"a sketch, a stick figure or a drawn line.\n" +
		"- The story decides what happens and what is said, the drawing decides framing and placement.\n" +
		"- Give the camera a move only when the story or the panel asks for one; otherwise say that it stays still.\n" +
		"- Use 'chain' only when two panels show the same framing with the action going on; every other panel is a 'cut'.\n" +
		"- Here a shot may be as short as 2 seconds: 2 for a look or a detail, 3 or more for a movement that has to be understood. " +
		"Add the seconds up before you answer: they make the requested total. Only when even 2 seconds each is more than the " +
		"total, go over it rather than drop a panel."
}

func (w *Writer) boardPrompt(ctx context.Context, user, idea string, mats []recipes.Material, images, tags []string,
	seconds float64, sound string) (Result, error) {
	var pics []string
	for _, m := range mats {
		if m.Kind == "image" {
			pics = append(pics, m.Tag)
		}
	}
	board := pics[len(pics)-1] // the slots put the drawing after the other pictures
	panels, err := w.boardPanels(ctx, user, images, pics, maxPanels)
	if err != nil {
		return nil, err
	}
	n := len(panels)
	rules := strings.Join([]string{tx.CommonVideoRules,
		"Target duration: " + f2(seconds) + " seconds. Timestamps must fit inside it.",
		fmt.Sprintf("This is ONE video of exactly %s, made from the storyboard %s.", plural(n, "shot"), board),
		tx.SoundRules[sound],
		"Mode: full-reference (six sections). The materials, in label order:\n" + materialLines(mats) +
			"\nThe attached pictures are, in order: " + strings.Join(pics, ", ") + ". Audio clips cannot be attached; rely on the user's notes for them.",
	}, "\n") + "\n\n===== STORYBOARD =====\n" + skills.Board.Write + fmt.Sprintf("\n- Length: detailed_description stays under %d words.", boardWords(n))
	system, err := w.withGuide(rules, true)
	if err != nil {
		return nil, err
	}
	user += panelList(panels, "Panel %[1]d = [Shot %[1]d]")
	res, err := w.writeChecked(ctx, system, user, images, "ref", tags, "", nil, func(text string) []string {
		return append(boardProblems(text, n, seconds, board), boardCamera(text, idea)...)
	})
	if err != nil {
		return nil, err
	}
	res["panels"] = n
	res["problems"] = append(res["problems"].([]string), tooManyPanels(n, seconds)...)
	return res, nil
}

// tooManyPanels warns about panels that do not fit the time; only the user can fix that.
func tooManyPanels(panels int, seconds float64) []string {
	if need := float64(panels) * panelMin; seconds < need {
		return []string{fmt.Sprintf("%d 格至少要 %.0f 秒，现在只有 %.1f 秒，镜头会一闪而过", panels, need+0.5, seconds)}
	}
	return nil
}

// shotBoard are the rules for a 导演台 shot that has a sketch of its own (board is its label): the panels are the
// cuts inside this one shot. They take the place of shotDirecting, which is about a single framing.
// opening: the first frame is fixed by a keyframe or by the shot before.
func shotBoard(panels int, seconds float64, board, dialogue string, opening bool, skill skills.Skill) string {
	text := "\n\n===== STORYBOARD =====\n" + skills.Board.Write +
		fmt.Sprintf("\n- Length: detailed_description stays under %d words.", boardWords(panels))
	if panels == 1 {
		text += "\n- The drawing has one panel: the whole clip is [Shot 1] without a cut, framed as drawn. Its timing and end belong to the one action."
	}
	if opening {
		text += "\n- The very first frame is given by another picture. Panel 1 is where [Shot 1] goes from there, by the action or a " +
			"camera move and without a cut; when the two show the same framing, simply stay in it."
	}
	if rule := speechRule(seconds, dialogue); rule != "" {
		text += "\n" + rule
	}
	return text + lookRules(skill)
}

// boardCamera checks the camera shot by shot (any prompt with [Shot k] marks): one shot may stand still while the next one moves.
func boardCamera(text, wish string) []string {
	m := bodyRE.FindStringSubmatch(text)
	if m == nil {
		return nil
	}
	if !moveRE.MatchString(m[1]) {
		return cameraProblems(text, wish)
	}
	for i, shot := range shotRE.Split(m[1], -1) {
		if !moveRE.MatchString(shot) {
			continue
		}
		if p := cameraProblems(shot, wish); len(p) > 0 {
			return []string{fmt.Sprintf("[Shot %d] %s", i, p[0])}
		}
	}
	return nil
}

func boardWords(panels int) int { return min(700, 200+60*panels) }

var (
	shotRE = regexp.MustCompile(`\[Shot (\d+)\]\s*(?:At (?:(\d+):)?(\d+):(\d+(?:\.\d+)?))?`)
	// the cut time may also be written without minutes: "At 2.5 seconds"
	shotSecRE = regexp.MustCompile(`^\s*At (?:about )?(\d+(?:\.\d+)?) ?s`)
)

// boardProblems: every panel is one shot, in order, with its cut time inside the video, and the drawing is
// declared as a storyboard.
func boardProblems(text string, panels int, seconds float64, board string) []string {
	var out []string
	m := bodyRE.FindStringSubmatch(text)
	if m == nil {
		return nil // the missing section is reported already
	}
	next, last := 1, 0.0
	for _, at := range shotRE.FindAllStringSubmatchIndex(m[1], -1) {
		group := func(i int) string {
			if at[2*i] < 0 {
				return ""
			}
			return m[1][at[2*i]:at[2*i+1]]
		}
		if k, _ := strconv.Atoi(group(1)); k != next { // a mention of an earlier shot, not the start of one
			continue
		}
		t, ok := 0.0, false
		if s := group(4); s != "" {
			f, _ := strconv.ParseFloat(s, 64)
			mm, _ := strconv.Atoi(group(3))
			t, ok = float64(mm)*60+f, true
		} else if s := shotSecRE.FindStringSubmatch(m[1][at[1]:]); s != nil {
			t, _ = strconv.ParseFloat(s[1], 64)
			ok = true
		}
		if next > 1 && (!ok || t <= last || t >= seconds) {
			out = append(out, fmt.Sprintf("[Shot %d] 的切换时间不对（start it with its cut time, later than the shot before and inside the %.2f s）", next, seconds))
		}
		if ok {
			last = t
		}
		next++
	}
	if next-1 != panels {
		out = append(out, fmt.Sprintf("草稿有 %d 格，写了 %d 个镜头（one [Shot k] per panel, in order）", panels, next-1))
	}
	if !regexp.MustCompile(regexp.QuoteMeta(board) + `[^.\n]{0,40}storyboard`).MatchString(text) {
		out = append(out, "没有说明 "+board+" 是分镜草稿（define it as a storyboard reference）")
	}
	return out
}
