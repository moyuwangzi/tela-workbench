// Package checkup is the 体检 page: is everything the workbench needs on this machine (GPU and driver, tela,
// ffmpeg, models, engine slots, the prompt AI, prompt guides, disk, memory), and a fix for what is not —
// download a static ffmpeg, a starter set of models, the guides; fill the engine slots with what is there;
// or the command / page that fixes it. A diagnostics zip (no keys, no prompts) helps others help.
//
// Messages are Chinese with fmt verbs; the browser translates them like every server message.
package checkup

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/moyuwangzi/tela-workbench/internal/config"
	"github.com/moyuwangzi/tela-workbench/internal/engine"
	"github.com/moyuwangzi/tela-workbench/internal/media"
	"github.com/moyuwangzi/tela-workbench/internal/osutil"
	"github.com/moyuwangzi/tela-workbench/internal/prompts"
	"github.com/moyuwangzi/tela-workbench/internal/settings"
)

// Statuses of a check.
const (
	OK   = "ok"
	Warn = "warn" // works, but something is missing or risky
	Fail = "fail" // the workbench cannot render until this is fixed
)

// Fix is one way to fix a check: an action the server runs, a command to copy, a link, or a page.
type Fix struct {
	Kind    string `json:"kind"` // action | command | link | page
	Label   string `json:"label"`
	Action  string `json:"action,omitempty"`  // ffmpeg | guides | engine
	Command string `json:"command,omitempty"` // kind command
	URL     string `json:"url,omitempty"`     // kind link: a web address; kind page: a route of the page (#/…)
}

// Check is one line of the report.
type Check struct {
	ID     string   `json:"id"`
	Title  string   `json:"title"`
	Status string   `json:"status"`
	Detail string   `json:"detail"`
	Lines  []string `json:"lines,omitempty"`
	Fixes  []Fix    `json:"fixes,omitempty"`
}

// Report is the whole check-up.
type Report struct {
	Checks     []Check        `json:"checks"`
	Groups     []GroupState   `json:"groups"`
	Counts     map[string]int `json:"counts"`
	ModelsDir  string         `json:"models_dir"` // where downloads go (the main folder, or ComfyUI's if chosen)
	ComfyDir   string         `json:"comfy_dir"`  // the ComfyUI models folder read too, "" if none
	ModelsFree int64          `json:"models_free"`
	Time       float64        `json:"time"`
	Jobs       []JobState     `json:"jobs"`
}

// Checker runs the checks for one install.
type Checker struct {
	Cfg *config.Config
	// DownloadDir is the model folder downloads go to (nil = the main one): the free space shown is its
	DownloadDir func() string
	Rules       engine.Rules
	Tools       *media.Tools
	// LLMStatus is the prompt AI's status (llm.Client.Status): ok, model, base_url, error.
	LLMStatus func(ctx context.Context) map[string]any
	// Doctor runs `tela doctor --json` (nil = RunDoctor); tests replace it.
	Doctor func(ctx context.Context) (*Doctor, []byte, error)

	Jobs Jobs
}

// how tela and ffmpeg are installed on this system
var (
	installTela   = "curl -fsSL https://raw.githubusercontent.com/sfumato-ai/tela/main/install.sh | sh"
	installFFmpeg = "sudo apt install ffmpeg"
	installWhere  = "在终端里运行这条命令安装 tela，装好后点「重新检查」"
)

func init() {
	if osutil.Windows {
		installTela = "irm https://raw.githubusercontent.com/sfumato-ai/tela/main/install.ps1 | iex"
		installFFmpeg = "winget install Gyan.FFmpeg"
		installWhere = "在 PowerShell 里运行这条命令安装 tela，装好后重新打开工作台"
	}
}

// GB formats bytes as "12 GB" (or "0.6 GB" below 10 GB).
func GB(b int64) string {
	g := float64(b) / 1e9
	if g < 10 {
		return strconv.FormatFloat(g, 'f', 1, 64) + " GB"
	}
	return strconv.FormatFloat(g, 'f', 0, 64) + " GB"
}

// memGB formats memory in binary GB (1 GB = 2^30 bytes), as WORKBENCH_MEM_LIMIT_GB and the system tools count it.
func memGB(b int64) string { return strconv.FormatInt((b+(1<<29))>>30, 10) + " GB" }

// Run does every check. raw is tela doctor's own output (for the diagnostics zip), nil when it did not run.
func (c *Checker) Run(ctx context.Context) (Report, []byte) {
	doctor := c.Doctor
	if doctor == nil {
		doctor = func(ctx context.Context) (*Doctor, []byte, error) { return RunDoctor(ctx, c.Cfg) }
	}
	d, raw, derr := doctor(ctx)
	groups := GroupStates(c.Rules.Models)
	dl := c.Cfg.Models
	if c.DownloadDir != nil {
		dl = c.DownloadDir()
	}
	r := Report{Groups: groups, ModelsDir: dl, ComfyDir: c.Rules.Models.Comfy(), ModelsFree: freeBytes(dl),
		Time: float64(time.Now().UnixNano()) / 1e9, Counts: map[string]int{}, Jobs: c.Jobs.States()}
	r.Checks = []Check{
		c.gpu(d, derr),
		c.tela(d, derr),
		c.ffmpeg(),
		c.models(groups),
		c.engineSlots(),
		c.ai(ctx),
		c.guides(),
		c.disk(r.ModelsFree),
		c.memory(),
	}
	for _, ch := range r.Checks {
		r.Counts[ch.Status]++
	}
	return r, raw
}

// ---------------------------------------------------------------- GPU

func (c *Checker) gpu(d *Doctor, derr error) Check {
	ch := Check{ID: "gpu", Title: "显卡和驱动"}
	driver := Fix{Kind: "link", Label: "下载 NVIDIA 驱动", URL: "https://www.nvidia.com/drivers"}
	if d != nil && d.GPU.Name != "" {
		total, free := d.GPU.VramTotalMB/1024, d.GPU.VramFreeMB/1024
		switch {
		case !d.GPU.OK:
			why := d.GPU.KernelImageError
			if why == "" {
				why = d.GPU.Support
			}
			ch.Status, ch.Detail, ch.Fixes = Fail, fmt.Sprintf("tela 用不了这块显卡（%s）：%s", d.GPU.Name, why), []Fix{driver}
		case d.GPU.VramTotalMB < 7*1024:
			ch.Status, ch.Detail = Warn, fmt.Sprintf("%s，显存 %d GB：少于 8 GB，视频很可能跑不动", d.GPU.Name, total)
		default:
			ch.Status, ch.Detail = OK, fmt.Sprintf("%s，显存 %d GB（空闲 %d GB），驱动支持 CUDA %s", d.GPU.Name, total, free, cudaVersion(d.GPU.DriverVersion))
		}
		return ch
	}
	// tela could not tell: ask the driver itself
	out, err := exec.Command("nvidia-smi", "--query-gpu=name,memory.total,driver_version", "--format=csv,noheader,nounits").Output()
	if err != nil {
		ch.Status, ch.Detail, ch.Fixes = Fail, "没找到 NVIDIA 显卡驱动（nvidia-smi）", []Fix{driver}
		return ch
	}
	f := strings.Split(strings.SplitN(strings.TrimSpace(string(out)), "\n", 2)[0], ", ")
	if len(f) < 3 {
		ch.Status, ch.Detail = Warn, strings.TrimSpace(string(out))
		return ch
	}
	mb, _ := strconv.Atoi(strings.TrimSpace(f[1]))
	ch.Status, ch.Detail = OK, fmt.Sprintf("%s，显存 %d GB，驱动 %s", f[0], mb/1024, f[2])
	if mb > 0 && mb < 7*1024 {
		ch.Status, ch.Detail = Warn, fmt.Sprintf("%s，显存 %d GB：少于 8 GB，视频很可能跑不动", f[0], mb/1024)
	}
	if derr != nil {
		ch.Lines = []string{"tela 装好后会再检查一遍这块显卡能不能用"}
	}
	return ch
}

// ---------------------------------------------------------------- tela

func (c *Checker) tela(d *Doctor, derr error) Check {
	ch := Check{ID: "tela", Title: "tela 引擎"}
	if why := c.Cfg.TelaProblem(); why != "" {
		ch.Status, ch.Detail = Fail, why
		ch.Fixes = []Fix{{Kind: "command", Label: installWhere, Command: installTela},
			{Kind: "link", Label: "tela 的说明", URL: "https://github.com/sfumato-ai/tela"}}
		return ch
	}
	if derr != nil {
		ch.Status, ch.Detail = Fail, fmt.Sprintf("tela 运行出错：%s", derr.Error())
		if strings.Contains(derr.Error(), "GLIBC") {
			ch.Lines = []string{"系统的 glibc 太旧：用 Apptainer 镜像运行 tela，见 README 的「旧系统」一节"}
		}
		return ch
	}
	ch.Status, ch.Detail = OK, "tela "+d.Version
	if c.Cfg.Container {
		ch.Detail = fmt.Sprintf("tela %s（在 Apptainer 镜像里运行）", d.Version)
	}
	// what the workbench would use from a newer tela; it works without them
	for _, f := range newerTela {
		if !engine.TelaAtLeast(d.Version, f.version) {
			ch.Lines = append(ch.Lines, fmt.Sprintf("要 tela %s：%s", f.version, f.what))
		}
	}
	if len(ch.Lines) > 0 {
		ch.Status = Warn
		ch.Lines = append([]string{"能用，但这些功能要更新 tela 才有："}, ch.Lines...)
		ch.Fixes = []Fix{{Kind: "command", Label: "更新 tela：重新运行安装命令，然后重启工作台", Command: installTela}}
	}
	return ch
}

// newerTela: what the workbench uses from recent tela versions, and from which.
var newerTela = []struct{ version, what string }{
	{engine.TelaRequestLoras, "两个视频模型用不同 LoRA 时不用重启引擎"},
	{engine.TelaSpectral, "由粗到细采样（Spectral）"},
	{engine.TelaLiteCa, "步数缓存（LiteCa），25 步视频快约 1.7 倍"},
	{engine.TelaRefVSR, "模型放大用 TaoMate-RefVSR、Ideogram 改图和局部重绘"},
	{engine.TelaIdleUnload, "引擎空闲一段时间后自动释放显存、出片时看实时预览，以及新版的提速"},
	{engine.TelaPrefixNoiseAug, "续拍的接缝更自然"},
}

// ---------------------------------------------------------------- ffmpeg

func (c *Checker) ffmpeg() Check {
	ch := Check{ID: "ffmpeg", Title: "ffmpeg"}
	where, dir := c.Tools.Where()
	switch where {
	case "":
		ch.Status, ch.Detail = Fail, "没找到 ffmpeg 和 ffprobe：读素材、截帧、合成短片都要用"
		ch.Fixes = []Fix{{Kind: "action", Label: "一键下载 ffmpeg（约 65 MB，放在工作台自己的目录里）", Action: "ffmpeg"},
			{Kind: "command", Label: "或者用系统的软件包安装", Command: installFFmpeg}}
		return ch
	case "container":
		ch.Status, ch.Detail = OK, "用 tela 镜像里的 ffmpeg"
		return ch
	}
	version := ""
	if out, err := exec.Command(filepath.Join(dir, osutil.Exe("ffmpeg")), "-version").Output(); err == nil {
		if f := strings.Fields(strings.SplitN(string(out), "\n", 2)[0]); len(f) >= 3 {
			version = f[2]
		}
	} else {
		ch.Status, ch.Detail = Fail, fmt.Sprintf("%s 里的 ffmpeg 运行不了：%v", dir, err)
		return ch
	}
	ch.Status = OK
	if where == "managed" {
		ch.Detail = fmt.Sprintf("ffmpeg %s（工作台下载的）", version)
	} else {
		ch.Detail = fmt.Sprintf("ffmpeg %s（%s）", version, dir)
	}
	return ch
}

// ---------------------------------------------------------------- models

func (c *Checker) models(groups []GroupState) Check {
	ch := Check{ID: "models", Title: "模型"}
	comfy := c.Rules.Models.Comfy()
	looked := fmt.Sprintf("在找：%s", c.Cfg.Models)
	if comfy != "" {
		looked = fmt.Sprintf("在找：%s 和 ComfyUI 的 %s", c.Cfg.Models, comfy)
	}
	elsewhere := Fix{Kind: "page", Label: "已经有 ComfyUI 的模型：去「设置 › 模型文件夹」选它", URL: "/settings"}
	if st, err := os.Stat(c.Cfg.Models); (err != nil || !st.IsDir()) && comfy == "" {
		ch.Status = Fail
		ch.Detail = fmt.Sprintf("模型目录 %s 还不存在：下面的「下载」会自动建好", c.Cfg.Models)
		ch.Fixes = []Fix{elsewhere}
		return ch
	}
	avail := c.Rules.Available()
	video := 0
	for _, ck := range avail.Checkpoints {
		if r := engine.RoleOf(ck); r == "fl2va" || r == "ref2va" || r == "all" {
			video++
		}
	}
	base := groups[0]
	switch {
	case !base.Complete:
		ch.Status, ch.Detail, ch.Fixes = Fail, "缺少必需的文本编码器或 VAE：在下面下载「必需」这一组", []Fix{elsewhere}
	case video == 0:
		ch.Status, ch.Detail, ch.Fixes = Fail, "还没有视频基模：在下面下载「FL2VA」这一组", []Fix{elsewhere}
	default:
		ch.Status, ch.Detail = OK, fmt.Sprintf("%d 个基模、%d 个 LoRA，在 %s", len(avail.Checkpoints), len(avail.Loras), c.Cfg.Models)
		if comfy != "" {
			ch.Detail = fmt.Sprintf("%d 个基模、%d 个 LoRA，在 %s 和 %s", len(avail.Checkpoints), len(avail.Loras), c.Cfg.Models, comfy)
		}
	}
	if ch.Status == Fail {
		ch.Lines = []string{looked}
	}
	return ch
}

// ---------------------------------------------------------------- engine slots

// slotUsable: the slot's checkpoint is in the model folder and fits the slot.
func slotUsable(slot string, s settings.Slot, avail engine.Available) bool {
	if s.Checkpoint == "" {
		return false
	}
	have := false
	for _, ck := range avail.Checkpoints {
		if ck == s.Checkpoint {
			have = true
		}
	}
	return have && engine.SlotProblem(slot, s.Checkpoint, s.Lora) == ""
}

// pickSlot chooses a checkpoint and LoRA for a video slot from what is installed ("" = nothing fits):
// the official pruned INT8 first, else any checkpoint for this slot, else a hybrid; the official speed LoRA.
func pickSlot(slot string, avail engine.Available) (string, string) {
	var ck string
	official := "minimax_h3_" + slot + "_pruned_int8_convrot.safetensors"
	for _, role := range []string{"official", slot, "all"} {
		for _, c := range avail.Checkpoints {
			if (role == "official" && filepath.Base(c) == official) || (role != "official" && engine.RoleOf(c) == role) {
				ck = c
				break
			}
		}
		if ck != "" {
			break
		}
	}
	if ck == "" {
		return "", ""
	}
	lora := "none"
	for _, prefix := range []string{"pika_h3_flex_" + slot, "minimax_h3_" + strings.TrimSuffix(slot, "a") + "_turbo"} {
		for _, l := range avail.Loras {
			if strings.HasPrefix(filepath.Base(l), prefix) && engine.SlotProblem(slot, ck, l) == "" {
				return ck, l
			}
		}
	}
	return ck, lora
}

var slotTitle = map[string]string{"fl2va": "FL2VA", "ref2va": "Ref2VA", "image": "出图"}

// pickImage is the image model for an empty 出图 slot: the official MiniMax-H3-Image first, else another
// H3-Image, else Ideogram; "" when none is installed.
func pickImage(avail engine.Available) string {
	var h3, other string
	for _, c := range avail.Checkpoints {
		switch base := strings.ToLower(filepath.Base(c)); {
		case engine.RoleOf(c) != "image":
		case base == "minimax_h3_image_pruned_int8_convrot.safetensors":
			return c
		case strings.Contains(base, "h3_image") || strings.Contains(base, "h3-image"):
			if h3 == "" {
				h3 = c
			}
		case other == "":
			other = c
		}
	}
	if h3 != "" {
		return h3
	}
	return other
}

func (c *Checker) engineSlots() Check {
	ch := Check{ID: "engine", Title: "渲染引擎设置"}
	avail := c.Rules.Available()
	eng := c.Rules.Engine()
	fixable, broken := false, map[string]bool{}
	for _, slot := range []string{"fl2va", "ref2va"} {
		s := eng[slot]
		if slotUsable(slot, s, avail) {
			continue
		}
		broken[slot] = true
		if s.Checkpoint == "" {
			ch.Lines = append(ch.Lines, fmt.Sprintf("%s 栏还没选模型", slotTitle[slot]))
		} else {
			ch.Lines = append(ch.Lines, fmt.Sprintf("%s 栏选的 %s 不在模型目录里，或者不适合这一栏", slotTitle[slot], s.Checkpoint))
		}
		if ck, _ := pickSlot(slot, avail); ck != "" {
			fixable = true
		}
	}
	imageOnly := false
	if im := eng["image"]; im.Checkpoint != "" && !slotUsable("image", im, avail) {
		ch.Lines = append(ch.Lines, fmt.Sprintf("出图栏选的 %s 不在模型目录里（留空就跟着视频栏走）", im.Checkpoint))
		fixable = true
	} else if im.Checkpoint == "" && pickImage(avail) != "" {
		ch.Lines = append(ch.Lines, fmt.Sprintf("装了出图模型 %s，但出图栏还没选：改图用不了", filepath.Base(pickImage(avail))))
		fixable, imageOnly = true, len(ch.Lines) == 1
	}
	switch {
	case len(ch.Lines) == 0:
		ch.Status = OK
		ch.Detail = fmt.Sprintf("FL2VA：%s；Ref2VA：%s", filepath.Base(eng["fl2va"].Checkpoint), filepath.Base(eng["ref2va"].Checkpoint))
	case broken["fl2va"]:
		ch.Status, ch.Detail = Fail, "大部分玩法用的 FL2VA 栏现在用不了"
	case imageOnly:
		ch.Status, ch.Detail = Warn, "出图栏还没选：改图用不了"
	default:
		ch.Status, ch.Detail = Warn, "有的栏位用不了，用到它的玩法会失败"
	}
	if ch.Status != OK {
		if fixable {
			ch.Fixes = append(ch.Fixes, Fix{Kind: "action", Label: "用已有的模型自动填好", Action: "engine"})
		}
		ch.Fixes = append(ch.Fixes, Fix{Kind: "page", Label: "去「设置 › 渲染引擎」手动选", URL: "/settings"})
	}
	return ch
}

// FillEngine puts installed models into the video slots that cannot be used, and an installed image model
// into an empty 出图 slot (or one whose model is gone; none installed: cleared). It returns the slots it changed.
func (c *Checker) FillEngine() ([]string, error) {
	avail := c.Rules.Available()
	eng := c.Rules.Engine()
	changes := map[string]*settings.Slot{}
	var changed []string
	for _, slot := range []string{"fl2va", "ref2va"} {
		if slotUsable(slot, eng[slot], avail) {
			continue
		}
		if ck, lora := pickSlot(slot, avail); ck != "" {
			changes[slot] = &settings.Slot{Checkpoint: ck, Lora: lora}
			changed = append(changed, slot)
		}
	}
	if im := eng["image"]; im.Checkpoint != "" && !slotUsable("image", im, avail) {
		changes["image"] = &settings.Slot{Checkpoint: pickImage(avail), Lora: "none"}
		changed = append(changed, "image")
	} else if im.Checkpoint == "" {
		if ck := pickImage(avail); ck != "" {
			changes["image"] = &settings.Slot{Checkpoint: ck, Lora: "none"}
			changed = append(changed, "image")
		}
	}
	if len(changes) == 0 {
		return nil, nil
	}
	_, err := c.Rules.Settings.SaveEngine(changes)
	return changed, err
}

// ---------------------------------------------------------------- the prompt AI, guides

func (c *Checker) ai(ctx context.Context) Check {
	ch := Check{ID: "ai", Title: "写提示词的 AI（可选）"}
	if c.LLMStatus == nil {
		ch.Status, ch.Detail = Warn, "没有配置"
		return ch
	}
	ctx, cancel := context.WithTimeout(ctx, 8*time.Second)
	defer cancel()
	st := c.LLMStatus(ctx)
	if ok, _ := st["ok"].(bool); ok {
		model, _ := st["model"].(string)
		base, _ := st["base_url"].(string)
		ch.Status, ch.Detail = OK, fmt.Sprintf("%s（%s）", model, base)
		return ch
	}
	why, _ := st["error"].(string)
	ch.Status, ch.Detail = Warn, fmt.Sprintf("没连上：%s。不用 AI 也能用，提示词自己写", why)
	ch.Fixes = []Fix{{Kind: "page", Label: "去「设置 › 写提示词的 AI」", URL: "/settings"}}
	return ch
}

func (c *Checker) guides() Check {
	ch := Check{ID: "guides", Title: "官方提示词指南"}
	if prompts.GuidesReady(c.Cfg.Guides) {
		ch.Status, ch.Detail = OK, "已下载"
		return ch
	}
	ch.Status, ch.Detail = Warn, "还没下载：让 AI 写视频提示词时要用"
	ch.Fixes = []Fix{{Kind: "action", Label: "下载指南（几百 KB）", Action: "guides"}}
	return ch
}

// ---------------------------------------------------------------- disk, memory

// freeBytes is the free space where dir is, or would be (the nearest folder above it that exists).
func freeBytes(dir string) int64 {
	for d := dir; ; d = filepath.Dir(d) {
		if st, err := os.Stat(d); err == nil && st.IsDir() {
			return osutil.FreeBytes(d)
		}
		if filepath.Dir(d) == d {
			return -1
		}
	}
}

func (c *Checker) disk(modelsFree int64) Check {
	ch := Check{ID: "disk", Title: "磁盘空间"}
	data := freeBytes(c.Cfg.Root)
	ch.Detail = fmt.Sprintf("作品和数据目录剩 %s，模型目录剩 %s", GB(data), GB(modelsFree))
	switch {
	case data >= 0 && data < 2e9:
		ch.Status = Fail
		ch.Lines = []string{"作品目录快满了：渲染会失败。删掉不要的作品，或者把数据目录放到大一点的盘上（WORKBENCH_ROOT）"}
	case data >= 0 && data < 20e9:
		ch.Status = Warn
		ch.Lines = []string{"作品目录剩的不多：一条精细视频几十到几百 MB"}
	default:
		ch.Status = OK
	}
	return ch
}

// sessionLimit is how much memory this session may use (0 = no limit known): the smallest cgroup memory.max on
// the way up, else a batch system's allocation — HTCondor (it kills a job over its share without a cgroup limit)
// or Slurm.
func sessionLimit() int64 {
	if v := cgroupLimit(); v > 0 {
		return v
	}
	if ad := os.Getenv("_CONDOR_JOB_AD"); ad != "" {
		if b, err := os.ReadFile(ad); err == nil {
			for _, key := range []string{"MemoryProvisioned", "RequestMemory"} {
				for _, line := range strings.Split(string(b), "\n") {
					k, v, ok := strings.Cut(line, "=")
					if ok && strings.TrimSpace(k) == key {
						if mb, err := strconv.ParseInt(strings.TrimSpace(v), 10, 64); err == nil && mb > 0 {
							return mb << 20
						}
					}
				}
			}
		}
	}
	if mb, err := strconv.ParseInt(os.Getenv("SLURM_MEM_PER_NODE"), 10, 64); err == nil && mb > 0 {
		return mb << 20
	}
	return 0
}

func cgroupLimit() int64 {
	dir := ""
	if b, err := os.ReadFile("/proc/self/cgroup"); err == nil {
		for _, line := range strings.Split(string(b), "\n") {
			if p, ok := strings.CutPrefix(line, "0::"); ok {
				dir = filepath.Join("/sys/fs/cgroup", p)
			}
		}
	}
	var limit int64
	for d := dir; d != "" && strings.HasPrefix(d, "/sys/fs/cgroup/"); d = filepath.Dir(d) {
		b, err := os.ReadFile(filepath.Join(d, "memory.max"))
		if err != nil {
			continue
		}
		if v, err := strconv.ParseInt(strings.TrimSpace(string(b)), 10, 64); err == nil && (limit == 0 || v < limit) {
			limit = v
		}
	}
	return limit
}

func totalRAM() int64 { return osutil.TotalRAM() }

func (c *Checker) memory() Check {
	ch := Check{ID: "memory", Title: "内存"}
	total, limit := totalRAM(), sessionLimit()
	guard := "没开"
	if c.Cfg.MemLimitBytes > 0 {
		guard = memGB(c.Cfg.MemLimitBytes)
	}
	switch {
	case limit > 0 && limit < total:
		ch.Detail = fmt.Sprintf("这个会话最多能用 %s（整台机器 %s），内存保护：%s", memGB(limit), memGB(total), guard)
		ch.Status = OK
		if c.Cfg.MemLimitBytes == 0 {
			ch.Status = Warn
			ch.Lines = []string{fmt.Sprintf("超过上限整个会话会被系统停掉。建议在 local.env 里写 WORKBENCH_MEM_LIMIT_GB=%d，快到上限时工作台先停掉任务", max(1, limit/(1<<30)-1))}
		}
	case total > 0 && total < 15<<30:
		ch.Status, ch.Detail = Warn, fmt.Sprintf("内存 %s：少于 16 GB，可能不够", memGB(total))
	case total > 0 && total < 31<<30:
		ch.Status, ch.Detail = OK, fmt.Sprintf("内存 %s，内存保护：%s", memGB(total), guard)
		ch.Lines = []string{"一次视频别太长；要跑模型放大最好有 32 GB"}
	default:
		ch.Status, ch.Detail = OK, fmt.Sprintf("内存 %s，内存保护：%s", memGB(total), guard)
	}
	return ch
}

// ---------------------------------------------------------------- background jobs (ffmpeg, guides)

// JobState is a fix running in the background.
type JobState struct {
	ID     string `json:"id"` // ffmpeg | guides
	Status string `json:"status"`
	Done   int64  `json:"done"`
	Total  int64  `json:"total"`
	Error  string `json:"error"`
}

// Jobs keeps one background job per kind.
type Jobs struct {
	mu   sync.Mutex
	jobs map[string]*JobState
}

// Start runs fn in the background unless a job of that kind is running; fn reports progress.
func (j *Jobs) Start(id string, fn func(progress func(done, total int64)) error) (JobState, bool) {
	j.mu.Lock()
	defer j.mu.Unlock()
	if j.jobs == nil {
		j.jobs = map[string]*JobState{}
	}
	if cur := j.jobs[id]; cur != nil && cur.Status == "running" {
		return *cur, false
	}
	st := &JobState{ID: id, Status: "running"}
	j.jobs[id] = st
	go func() {
		err := fn(func(done, total int64) {
			j.mu.Lock()
			st.Done, st.Total = done, total
			j.mu.Unlock()
		})
		j.mu.Lock()
		defer j.mu.Unlock()
		if err != nil {
			st.Status, st.Error = "failed", err.Error()
		} else {
			st.Status = "done"
		}
	}()
	return *st, true
}

// States lists the jobs, by kind.
func (j *Jobs) States() []JobState {
	j.mu.Lock()
	defer j.mu.Unlock()
	out := []JobState{}
	for _, s := range j.jobs {
		out = append(out, *s)
	}
	sort.Slice(out, func(a, b int) bool { return out[a].ID < out[b].ID })
	return out
}
