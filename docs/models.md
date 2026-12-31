# 模型：下载哪些、放在哪

[← 返回 README](../README.md)

可以只下一部分，缺什么就少什么功能。下表每一组都能在体检页一键下载（放大模型是 RelayVSR 2× 和 SeedVR2 3B；Ideogram 要先在 Hugging Face 同意许可、在「设置 › 下载模型」填 token）。其他模型在「设置 › 下载模型」里贴 Hugging Face / Civitai 链接下载，工作台会自动放进对应的子文件夹。

- **新下载的模型**放在 `~/.tela/models`（Windows 是 `C:\Users\<你>\.tela\models`）。想放别处，在 `local.env` 写 `TELA_MODELS=<目录>`。
- **已经装过 ComfyUI**：不用重下，也不用移动。在「设置 › 模型文件夹」里点「浏览…」选 ComfyUI 的文件夹（不用手打路径），工作台和 tela 会一起用两边的模型，不会改动 ComfyUI 里已有的文件。ComfyUI 在 `~/ComfyUI` 的话会自动找到。选了之后，在「设置 › 下载模型」里还可以让新下载的模型直接放进 ComfyUI 的文件夹。
- **自己手动下载**时，按表里「文件」一栏的路径放，比如基模放 `diffusion_models/`、LoRA 放 `loras/`（和 ComfyUI 的 `models` 文件夹一样的结构）。

| 功能 | 文件 | 来源（Hugging Face） |
|---|---|---|
| **必需**：文本编码器、视频/音频 VAE | `text_encoders/qwen3vl_32b_minimax_h3_int8_convrot`、`vae/minimax_h3_video_vae_int8_convrot`、`vae/minimax_h3_audio_vae_fp32` | `Comfy-Org/MiniMax-H3` |
| 文生 / 图生 / 首尾帧 / 续拍 / 配音 | `diffusion_models/minimax_h3_fl2va_pruned_int8_convrot` + `loras/pika_h3_flex_fl2va_v1_bf16` | `Comfy-Org/MiniMax-H3` |
| 全能参考 / 分镜草稿 / 动作迁移 / 导演台 | `diffusion_models/minimax_h3_ref2va_pruned_int8_convrot` + `loras/pika_h3_flex_ref2va_v1_bf16` | `Comfy-Org/MiniMax-H3` |
| 原生高清出图、改图、局部重绘 | `diffusion_models/minimax_h3_image_pruned_int8_convrot` + `vae/minimax_h3_image_vae_fp16` | `Comfy-Org/MiniMax-H3-Image` |
| 模型放大 | `relayvsr_x2…` + `relayvsr_flash_vae_x2_fp32`；`seedvr2_{3b,7b}…` + `seedvr2_ema_vae_fp16` | `Comfy-Org/RelayVSR`、`Comfy-Org/SeedVR2` |
| 模型放大：TaoMate-RefVSR（视频到 2K，tela 0.5.24 起） | `adapter.safetensors` → `loras/taomate_refvsr_adapter`、`upsampler.safetensors` → `latent_upscale_models/taomate_refvsr_upsampler`（体检页一键下载会改好名字），还要有 Ref2VA | `TaoLiveAIGC/TaoMate-RefVSR` |
| Ideogram 4.6 出图、改图、局部重绘（改动幅度和局部重绘要 tela 0.5.24） | `diffusion_models/ideogram_4.6_int8_convrot`、`text_encoders/qwen3vl_8b_int8_convrot`、`vae/flux2-vae` | `ideogram-ai/Ideogram-4.6-dev-Comfy`（要登录并同意非商用许可） |
| 视频换人 / 视频编辑 | `diffusion_models/viggle_remake_{swap,edit}_pruned_int8_convrot` | `Viggle/Viggle-Remake`（`int8/` 下） |
| 结构控制 | `model_patches/minimax_h3_fun_controlnet_union_2.0_pruned_int8_convrot` | `Comfy-Org/MiniMax-H3` |
| 超清 | `latent_upscale_models/minimax_h3_latent_upscaler_3d_conv_v1_bf16` | `LBH-123-AI/Minimax_h3_latent_Upscaler` |

各家的 H3 合并模型放进 `diffusion_models/` 就能在下拉框里选到。
