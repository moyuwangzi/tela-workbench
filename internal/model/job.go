package model

// Job statuses.
const (
	Queued    = "queued"
	Running   = "running"
	Done      = "done"
	Failed    = "failed"
	Cancelled = "cancelled"
)

// Lora is one LoRA the engine had loaded for a take.
type Lora struct {
	File     string  `json:"file"`
	Strength float64 `json:"strength"`
}

// Job is one render (a take), a finishing pass of one, an imported video or an assembled film.
//
//	kind "image" / "video": a recipe render (also director shots and refine / upscale passes)
//	kind "film":            director shots joined into one video (ffmpeg only)
type Job struct {
	ID       string   `json:"id"`
	Recipe   string   `json:"recipe"`
	Kind     string   `json:"kind"`
	Title    string   `json:"title"`
	Params   Params   `json:"params"`
	Status   string   `json:"status"`
	Progress float64  `json:"progress"`
	Stage    string   `json:"stage"`
	Error    string   `json:"error"`
	Output   string   `json:"output"`
	Poster   string   `json:"poster"`
	Width    OptInt   `json:"width"`
	Height   OptInt   `json:"height"`
	Duration OptFloat `json:"duration"`
	Created  float64  `json:"created"`
	Started  OptFloat `json:"started"`
	Finished OptFloat `json:"finished"`
	Parent   OptStr   `json:"parent"`
	Project  OptStr   `json:"project"`
	Shot     OptStr   `json:"shot"`
	Starred  bool     `json:"starred"`

	TelaRequest  map[string]any `json:"tela_request"`
	TelaResponse map[string]any `json:"tela_response,omitempty"`
	Slot         OptStr         `json:"slot"`
	Loras        []Lora         `json:"loras"`

	// Origin says who made it: "director" (a storyboard shot), "frame_edit" (AI 改首帧), "import" (导入短片).
	Origin string `json:"origin,omitempty"`
	// Bypassed counts how often younger jobs that suit the loaded engine went first (see runner.pick).
	Bypassed int `json:"bypassed,omitempty"`
	// Live is when the runner last saved tela's live preview of this render (unix seconds; tela 0.5.26), 0 when
	// there is none: the page shows it while the render runs (GET /api/jobs/{id}/preview).
	Live float64 `json:"live,omitempty"`
	// EditSrc caches the size of the picture an edit started from, for 「对比原图」.
	EditSrc map[string]any `json:"edit_src,omitempty"`

	// CancelRequested is set by the web process and read by the runner; stored in its own column.
	CancelRequested bool `json:"-"`
}

// Active reports whether the job is waiting or rendering.
func (j *Job) Active() bool { return j.Status == Queued || j.Status == Running }
