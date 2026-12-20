package checkup

import (
	"io/fs"
	"path/filepath"
	"strings"

	"github.com/moyuwangzi/tela-workbench/internal/modeldirs"
)

// File is one model file of a starter set: where it goes, how big it is, and which names count as having it
// (another quantization of the same model is just as good).
type File struct {
	Repo string   `json:"repo"` // Hugging Face repository
	Path string   `json:"path"` // in the repository = under the model folder (diffusion_models/…)
	Size int64    `json:"size"`
	Alts []string `json:"-"` // globs on the file name, in the same folder (subfolders included)
	// From: the file's path in the repository when it is not Path (Viggle keeps it under int8/)
	From string `json:"-"`
}

// URL is the download link.
func (f File) URL() string {
	from := f.Path
	if f.From != "" {
		from = f.From
	}
	return "https://huggingface.co/" + f.Repo + "/resolve/main/" + from
}

// Folder is the model folder the file goes into.
func (f File) Folder() string { return strings.SplitN(f.Path, "/", 2)[0] }

// Group is a starter set: what it unlocks and its files.
type Group struct {
	ID       string `json:"id"`
	Name     string `json:"name"`
	Required bool   `json:"required"`
	Note     string `json:"note,omitempty"` // shown under the name: what else it needs
	Files    []File `json:"files"`
}

const (
	h3       = "Comfy-Org/MiniMax-H3"
	viggle   = "Viggle/Viggle-Remake"
	ideogram = "ideogram-ai/Ideogram-4.6-dev-Comfy"
	refvsr   = "TaoLiveAIGC/TaoMate-RefVSR"
)

// Groups are the sets the 体检 page offers (sizes from the repositories, December 2026).
var Groups = []Group{
	{ID: "base", Name: "必需：文本编码器、视频和音频 VAE", Required: true, Files: []File{
		{h3, "text_encoders/qwen3vl_32b_minimax_h3_int8_convrot.safetensors", 27_140_000_000, []string{"qwen3vl_32b_minimax_h3*"}, ""},
		{h3, "vae/minimax_h3_video_vae_int8_convrot.safetensors", 2_810_000_000, []string{"minimax_h3_video_vae*"}, ""},
		{h3, "vae/minimax_h3_audio_vae_fp32.safetensors", 610_000_000, []string{"minimax_h3_audio_vae*"}, ""},
	}},
	{ID: "fl2va", Name: "文生视频、图生视频、首尾帧、续拍、配音（FL2VA）", Files: []File{
		{h3, "diffusion_models/minimax_h3_fl2va_pruned_int8_convrot.safetensors", 20_970_000_000, []string{"minimax_h3_fl2va*"}, ""},
		{h3, "loras/pika_h3_flex_fl2va_v1_bf16.safetensors", 1_960_000_000, []string{"pika_h3_flex_fl2va*", "minimax_h3_fl2v_turbo*"}, ""},
	}},
	{ID: "ref2va", Name: "全能参考、动作迁移、导演台的参考镜头（Ref2VA）", Files: []File{
		{h3, "diffusion_models/minimax_h3_ref2va_pruned_int8_convrot.safetensors", 20_970_000_000, []string{"minimax_h3_ref2va*"}, ""},
		{h3, "loras/pika_h3_flex_ref2va_v1_bf16.safetensors", 1_960_000_000, []string{"pika_h3_flex_ref2va*", "minimax_h3_ref2v_turbo*"}, ""},
	}},
	{ID: "image", Name: "原生高清出图、改图（MiniMax-H3-Image）", Files: []File{
		{"Comfy-Org/MiniMax-H3-Image", "diffusion_models/minimax_h3_image_pruned_int8_convrot.safetensors", 20_980_000_000, []string{"minimax_h3_image*"}, ""},
		{"Comfy-Org/MiniMax-H3-Image", "vae/minimax_h3_image_vae_fp16.safetensors", 1_170_000_000, []string{"*h3_image_vae*"}, ""},
	}},
	{ID: "ideogram", Name: "Ideogram 4.6 出图（擅长文字）、改图", Files: []File{
		{Repo: ideogram, Path: "diffusion_models/ideogram_4.6_int8_convrot.safetensors", Size: 9_590_000_000, Alts: []string{"ideogram_4.6*"}},
		{Repo: ideogram, Path: "text_encoders/qwen3vl_8b_int8_convrot.safetensors", Size: 9_350_000_000, Alts: []string{"qwen3vl_8b*"}},
		{Repo: ideogram, Path: "vae/flux2-vae.safetensors", Size: 340_000_000, Alts: []string{"flux2*vae*"}},
	}, Note: "不需要「必需」那组。非商用许可：先在 Hugging Face 打开模型页、登录并同意许可，再在「设置 › 下载模型」填 token。"},
	{ID: "swap", Name: "视频换人（Viggle Remake）", Files: []File{
		{Repo: viggle, Path: "diffusion_models/viggle_remake_swap_pruned_int8_convrot.safetensors", Size: 20_970_000_000,
			Alts: []string{"*viggle*swap*"}, From: "int8/viggle_remake_swap_pruned_int8_convrot.safetensors"},
	}},
	{ID: "vedit", Name: "视频编辑（Viggle Remake）", Files: []File{
		{Repo: viggle, Path: "diffusion_models/viggle_remake_edit_pruned_int8_convrot.safetensors", Size: 20_970_000_000,
			Alts: []string{"*viggle*edit*"}, From: "int8/viggle_remake_edit_pruned_int8_convrot.safetensors"},
	}},
	{ID: "control", Name: "结构控制（ControlNet-Union，还要有 FL2VA 或 Ref2VA）", Files: []File{
		{Repo: h3, Path: "model_patches/minimax_h3_fun_controlnet_union_2.0_pruned_int8_convrot.safetensors", Size: 4_530_000_000,
			Alts: []string{"*controlnet*union*"}},
	}},
	{ID: "lift", Name: "超清（潜空间放大，还要有 FL2VA 或 Ref2VA）", Files: []File{
		{Repo: "LBH-123-AI/Minimax_h3_latent_Upscaler", Path: "latent_upscale_models/minimax_h3_latent_upscaler_3d_conv_v1_bf16.safetensors",
			Size: 690_000_000, Alts: []string{"*latent_upscaler*"},
			From: "minimax_h3_latent_upscaler_3d_conv_v1/minimax_h3_latent_upscaler_3d_conv_v1_bf16.safetensors"},
	}},
	{ID: "relayvsr", Name: "模型放大：RelayVSR 2×（快）", Files: []File{
		{"Comfy-Org/RelayVSR", "diffusion_models/relayvsr_x2_lightx2v_int8_convrot.safetensors", 5_160_000_000, []string{"relayvsr_x2*"}, ""},
		{"Comfy-Org/RelayVSR", "vae/relayvsr_flash_vae_x2_fp32.safetensors", 130_000_000, []string{"relayvsr_flash_vae_x2*"}, ""},
	}},
	{ID: "refvsr", Name: "模型放大：TaoMate-RefVSR 2×（视频到 2K，还要有 Ref2VA）", Files: []File{
		{Repo: refvsr, Path: "loras/taomate_refvsr_adapter.safetensors", Size: 2_480_974_048, Alts: []string{"*refvsr*adapter*"},
			From: "adapter.safetensors"},
		{Repo: refvsr, Path: "latent_upscale_models/taomate_refvsr_upsampler.safetensors", Size: 1_382_224_896,
			Alts: []string{"*refvsr*upsampler*"}, From: "upsampler.safetensors"},
	}, Note: "要 tela 0.5.24；许可证和 MiniMax-H3 相同（minimax-h3-community）"},
	{ID: "seedvr2", Name: "模型放大：SeedVR2 3B（细节更好，慢一些）", Files: []File{
		{Repo: "Comfy-Org/SeedVR2", Path: "diffusion_models/seedvr2_3b_int8_convrot.safetensors", Size: 3_460_000_000, Alts: []string{"seedvr2_3b*"}},
		{Repo: "Comfy-Org/SeedVR2", Path: "vae/seedvr2_ema_vae_fp16.safetensors", Size: 500_000_000, Alts: []string{"seedvr2_ema_vae*", "ema_vae_fp16*"}},
	}},
}

// FileState is a file of a group as found on this machine.
type FileState struct {
	File
	URL   string `json:"url"`
	Found string `json:"found"` // the matching file (relative to the model folder), "" = missing
}

// GroupState is a group as found on this machine.
type GroupState struct {
	Group
	Files        []FileState `json:"files"`
	Complete     bool        `json:"complete"`
	MissingBytes int64       `json:"missing_bytes"`
}

// findIn returns the first file under dir whose name matches one of the globs (relative to dir), or "".
func findIn(dir string, globs []string) string {
	found := ""
	filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
		if err != nil || found != "" {
			return nil
		}
		if d.IsDir() || !strings.HasSuffix(d.Name(), ".safetensors") {
			return nil
		}
		for _, g := range globs {
			if ok, _ := filepath.Match(g, d.Name()); ok {
				found, _ = filepath.Rel(dir, p)
				return fs.SkipAll
			}
		}
		return nil
	})
	return found
}

// GroupStates looks for every group's files under the model roots (the main folder first).
func GroupStates(dirs modeldirs.Dirs) []GroupState {
	roots := dirs.Roots()
	out := make([]GroupState, 0, len(Groups))
	for _, g := range Groups {
		gs := GroupState{Group: g, Complete: true}
		for _, f := range g.Files {
			fsx := FileState{File: f, URL: f.URL()}
			for _, root := range roots {
				if fsx.Found = findIn(filepath.Join(root, f.Folder()), f.Alts); fsx.Found != "" {
					break
				}
			}
			if fsx.Found == "" {
				gs.Complete = false
				gs.MissingBytes += f.Size
			}
			gs.Files = append(gs.Files, fsx)
		}
		gs.Group.Files = nil // the states carry them
		out = append(out, gs)
	}
	return out
}
