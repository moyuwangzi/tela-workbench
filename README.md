# Tela 片场

[tela](https://github.com/sfumato-ai/tela)（MiniMax-H3 等模型的推理引擎）的网页工作台：用中文写想法，AI 看着素材写成模型要的英文提示词，排队渲染，再提升画质、拼成短片。

- **视频**：文生视频、图生视频、首尾帧、全能参考、分镜草稿、动作迁移、视频换人、视频编辑、续拍、配音、结构控制。
- **图片**：出图、改图、局部重绘。
- **导演台**：AI 把故事拆成镜头，逐镜渲染挑最好的一条，一键合成成片。
- **资料库**：演员 / 场景 / 道具所有短片共用，可以导出成 .zip，在别的工作台导入。
- 界面有中文 / English / Español，浅色 / 深色主题。

**配置要求**：NVIDIA 显卡和驱动，8 GB 显存就能跑（显存越大越从容）；内存 16 GB 可以用，一次视频别太长，要跑模型放大最好 32 GB。

## 用 AI agent 安装（推荐）

把下面这段话发给能在你电脑上执行命令的编程 agent（Claude Code、Codex、Cursor 等）：

```
请按照 https://github.com/moyuwangzi/tela-workbench 仓库里 guide.md 的步骤，
在这台电脑上部署 Tela 片场（tela + 网页工作台）。
安装位置、模型目录、下载哪些模型，先问我再动手；
下载了哪些模型就测试哪些功能，测完告诉我结果和访问地址。
```

agent 会照 [guide.md](guide.md) 先问清楚该你决定的事，再安装 tela、工作台和你选的模型，测试后给你一份报告。密钥（`HF_TOKEN`、LLM 的 key）由你自己填，agent 不经手。

## 下载发布包

1. 安装 tela：

   ```bash
   # Linux
   curl -fsSL https://raw.githubusercontent.com/sfumato-ai/tela/main/install.sh | sh
   ```

   ```powershell
   # Windows（PowerShell）
   irm https://raw.githubusercontent.com/sfumato-ai/tela/main/install.ps1 | iex
   ```

2. 到 [Releases](https://github.com/moyuwangzi/tela-workbench/releases) 下载对应的包，解压：
   - Linux：`tela-workbench-…-linux-amd64.tar.gz`，双击 `workbench`（或在终端里运行 `./workbench`）。
   - Windows：`tela-workbench-…-windows-amd64.zip`，双击 `workbench.exe`。Windows 版还没有人实测过，跑不起来请[提交 issue](https://github.com/moyuwangzi/tela-workbench/issues)，附上「体检」页下载的诊断包。

双击后会在后台启动工作台，用默认浏览器打开 `http://127.0.0.1:7860/`，任务栏（或桌面右上角）出现托盘图标：打开工作台、看渲染和排队的数量、停止引擎释放显存、退出。Linux 上第一次运行还会在应用菜单里加上「Tela 片场」。

作品和设置放在 `~/TelaWorkbench`（Windows 是 `C:\Users\<你>\TelaWorkbench`），和程序放在哪里无关；作品可以在「设置 › 作品文件夹」换到别处。端口等设置写在这个目录下的 `local.env`，可写的项见 `local.env.example`。

## 从源码编译

需要 [Go](https://go.dev/dl/) 1.26+ 和 [Node.js](https://nodejs.org/) 22。

```bash
git clone https://github.com/moyuwangzi/tela-workbench.git && cd tela-workbench
make frontend && make build      # 得到 bin/workbench（网页已打包在里面）
bin/workbench                    # 启动并打开浏览器；数据放在源码目录下（var/、outputs/、local.env）
```

## 使用

### 第一次打开：体检

缺了什么，工作台会先打开**体检**页（以后在「设置」里也能打开），逐项检查显卡、tela、ffmpeg、模型、渲染引擎设置、写提示词的 AI、磁盘和内存，能一键做的直接点：下载 ffmpeg、按组下载官方模型、用已有的模型填好引擎设置。右上角「下载诊断包」可以发给别人帮忙看问题，里面不含密钥和提示词。

「设置 › 写提示词的 AI」填一个能看图的模型（本地 llama-server / Ollama，或任意 OpenAI 兼容接口）。不填也能用，提示词自己写。

### 模型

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

### 视频和图片

左边导航的「视频」和「图片」是两个创作页，各自只列自己的玩法和最近的结果。选玩法 → 放素材 → 用中文写想法 → 「AI 写提示词」（每种玩法右上角有「提示词怎么写」）→ 选画幅、画质、时长 → 生成。每条结果都能「复用参数」「导出帧」「提升画质」，种子总是具体数字，可以复现。

- **画质**：草稿 / 标准 / 精细，视频还有 768p（MiniMax-H3 官方的默认尺寸，16:9 时 1344×768）和 2K 直出（16:9 时 2560×1440，要很大的显存）。显存小就先用草稿。单段视频最长 22 秒，更长的用导演台。
- **超清**：潜空间里放大 2 倍再采最后 2 步，细节是模型画出来的。左边是标准画质插值放大，右边是超清：

  ![标准与超清对比](docs/img/result-ultra.webp)

- **提升画质**：「二采」在更高分辨率上低力度重画一遍；「模型放大」选倍数和模型（SeedVR2 补细节，RelayVSR 快，TaoMate-RefVSR 把视频 2× 放大到 2K、用原作品的参考图补细节）。可以在生成前选好，出片后自动排队。
- **改图 / 局部重绘**：改图的「改动幅度」选「自由改」时原图只当参考；选「中」「贴近原图」会在原图上改，构图和颜色基本不变，结果和原图一样大。局部重绘先在原图上涂出要改的地方（可以撤销、擦掉），只重画涂到的部分；要改的地方很小（脸、手、小字）时打开「细节放大重画」。
- **高级设置**：生成按钮上面展开，导演台的每个镜头也有一份（「用到所有镜头」一次套给全片）。滑块不动就是模型自己的默认值，改过的可以单独恢复。
  - **AI 思考强度**：写提示词时让 AI 想多久。档位向你接的 AI 查询（DeepSeek、OpenRouter、llama.cpp、Ollama 会告诉工作台支持哪几档）；查不到就给通用的几档，接口拒绝时自动去掉这个参数重试。
  - **步数、CFG、时间偏移（shift）、采样器、种子**：默认按模型和加速 LoRA 自动选。CFG 大于 1 又没写负面提示词时，自动补一句通用的。
  - **稀疏注意力（Spark）、参考图缓存**：默认跟随「设置 › 加速」，可以给单个任务单独开关。
- **出片时的实时预览**：tela 0.5.26 起，渲染中的视频卡片上每几秒刷新一张预览，画面方向不对可以早点取消。
- **续拍**：锁住视频最后 1.6 秒的画面和声音接着拍（tela 0.6.0 起给接上的帧加一点噪声，接缝更自然）。2.3 秒的纸船视频续了 3.5 秒，前 4 张是原视频：

  ![续拍](docs/img/result-extend.webp)

### 用自己的语言改提示词

提示词文本框上方的「编辑」打开大窗口：左边是英文原文，右边是译文，可选中文、西班牙文，或选「自定义」填任何语言。点 → 把英文翻译过来，用自己的语言改好，再点 ← 转回英文；没改到的句子尽量保持原来的英文。翻译用「设置」里你接的 AI，只在点按钮时才翻译，不会自动花 token；文本框下面会标出哪边还没转译。生成时用的始终是左边的英文，改完点「保存」。

导演台里没写提示词的镜头，渲染时由 AI 自动写，写好后显示在提示词框里。这时它还是自动的：改了画面描述再渲染，AI 会重新写。喜欢这一版就直接修改它，或点「固定这版」；想恢复自动就点「改回自动」。

### 分镜草稿

在「视频」页选「分镜草稿」：把几格简笔画画在一张图里，加上人物、场景的参考图，再给每格写一句说明，一次拍成多个镜头的视频。火柴人就行，草稿只决定机位、站位、动作和镜头顺序，长相和画风来自参考图，铅笔线不会出现在成片里。

- 从左到右、从上到下，最多 9 格，格子之间留出边框。红线、光、风这类特效用彩色线条画。
- 参考图最多 3 张，每张一样东西；多个怪物可以画在同一张图里。
- 每格大约 2 秒：4 格选 8 到 10 秒，9 格选 20 秒左右，一次最长 22 秒。
- 点「AI 写提示词」：AI 先逐格读草稿，再写成对应数量的镜头，并检查有没有漏掉哪一格。需要能看图的模型。

### 导演台

1. 在演员 / 场景 / 道具页建资料：设定图、参考声音；「AI 识别」写出要保持的特征。卡片可以单张导出（编辑窗口里的「导出」）或整页「导出全部」，连同图片和声音打包成 .zip；另一台工作台点「导入」就能用，已经有的卡片不会重复导入。
2. 新建短片，导入本片要用的资料，写几句故事，「AI 拆分镜」拆成镜头。

   已经想好画面，就在故事下面加一张**分镜草稿**：一张图里画几格简笔画，火柴人就行，最多 24 格。AI 会一格拆成一个镜头，把机位、站位和动作写进画面描述；故事里按格写说明（「1，…。2，…」）更准。总时长按每格至少 2 秒来填。需要能看图的模型。

   **画风**决定 AI 怎么拆镜头、怎么写动作、运镜和声音，有 8 种：日系平涂、真人电影、3D 卡通、剪纸定格、纸片拼贴、手绘加实拍、产品广告、音乐 MV。默认是「AI 自动选」：第一次写提示词时按故事和素材图选一种，并说明理由，不满意随时换。画面描述里写了「推近到脸部特写」「拉远到整条街」，AI 会按起止景别写清楚；只想要一点点，就写「轻微推近」。
3. 每镜勾选出场的角色；和上一镜的关系三选一：**硬切**、**接上一镜**（用上一镜最后一帧当首帧）、**无缝续拍**（合成后像一个长镜头）。下面是无缝续拍的接缝，前 3 张是上一镜结尾：

   ![无缝续拍的接缝](docs/img/result-director-extend.webp)

4. 想更好地控制画面，可以给镜头加**关键帧**：首帧、尾帧，还有最多 3 张中间帧（定在第几秒）。视频会在那一刻正好是那张图，可以和出场的角色一起用。用了参考声音、「出场」里又没勾图时，关键帧会同时当参考图；接着上一镜拍、又没有自己的关键帧时，用上一镜的最后一帧。图可以上传、从作品或素材里选、从出场卡片里挑，也可以「用图片模型画」：按这一镜的描述和出场卡片先画几张，挑满意的用。
5. 点分镜里的镜头，编辑窗口从右边滑出，盖住分镜；左上角的 → 收回去看全部镜头，「上一镜头」「下一镜头」逐个编辑，「增加镜头」在最后加一镜。左边「本片素材」也可以收起来。挑出场角色的图时，点图会放大，可以左右翻看，右上角直接勾选。
6. 候选视频的「更多」里有两个接着做的办法，都不离开导演台。**续拍**：选用这条视频，并在这一镜后面加一个「无缝续拍」的新镜头，写好接下来发生什么再渲染。**重新配音**：弹出小窗口，台词和画面已经填好，改完点「开始配音」；画面一帧不改，新声音的视频出现在这一镜的候选里，听过再选。
7. 逐镜渲染、挑选，最后「合成成片」（可垫配乐）。短片可以导出成 `.tela-film.zip`，在别的电脑上导入。

### 设置

- **渲染引擎**：FL2VA 栏管文生、图生、首尾帧、续拍、配音；Ref2VA 栏管全能参考、分镜草稿、动作迁移和带参考图的镜头；出图栏留空就跟着视频栏走。每栏选基模、加速 LoRA，可以叠加风格 / 角色 LoRA。两栏的 LoRA 不同时，tela 0.5.23 起按任务换 LoRA，不用重启引擎（LoRA 要放在 loras 文件夹最上层；更旧的 tela 或放在子文件夹里的，换一次重启一次，十几秒到一分多钟）。「空闲后释放显存」默认 30 分钟：这么久没有任务，引擎自动把模型移出显存，下次生成时自动重新加载（tela 0.5.26 起）。
- **加速**：「步数缓存（LiteCa）」默认打开，原生 25 步的视频快约 1.7 倍；「由粗到细采样（Spectral）」默认关闭，打开后普通生成再快一些；「稀疏注意力（Spark）」默认打开，视频越长越省时间（1344×768、8 步实测：3 秒的快约 1.15 倍，8 秒以上的快约 1.4 倍）；「参考图缓存」默认关闭，打开后带参考图的镜头再快约 8%。前两项要较新的 tela（0.5.23 / 0.5.24），用不上的任务会自动跳过。
- **模型文件夹**：看新下载的模型放在哪；点「浏览…」选 ComfyUI 的文件夹，和 ComfyUI 共用模型（有 ComfyUI 模型的文件夹会打 ✓）。
- **作品文件夹**：生成的图片和视频存在哪里，可以换（比如换到更大的硬盘）。换的时候选「全部移动」（文件真的搬过去，旧文件夹清空）或「软链接」（旧作品留在原地，新文件夹里放指向它们的链接，以后的新作品存到新文件夹；旧文件夹不能删）。要先等渲染和排队的任务结束，完成后工作台自动重启，中途出错会全部撤回。
- **下载模型**：贴 Hugging Face / Civitai 链接，自动放进对应的子文件夹；可以选下载到 tela 的模型文件夹还是 ComfyUI 的（体检页的一键下载也按这个选择）。要登录或同意许可的，在下面填 Hugging Face / Civitai 的 token（点「怎么拿到这两个 token？」看步骤）。
- **上传方式**：经代理访问、上传大文件报 413 时打开「分块上传」。
- **关于和更新**：有新版本时点「更新到 vX」，自动下载、替换程序并重启，作品和设置不动；旧版本保留，`workbench update --rollback` 可以退回。这里也显示 tela 的版本，tela 有新版本时给出更新命令。

### 命令行

```bash
workbench                         # 启动（需要时）并打开浏览器
workbench status                  # 网页、后台任务、引擎、队列，以及访问地址
workbench stop                    # 全部停止（有任务在排队或渲染时拒绝，加 --force 强制）
workbench log web|runner|engine   # 看日志
workbench update                  # 更新到最新版本
workbench help                    # 全部命令
```

经代理访问（比如 JupyterHub 的 `…/proxy/7860/`）时，在数据文件夹（默认 `~/TelaWorkbench`）的 `local.env` 里写 `WORKBENCH_PUBLIC_URL=浏览器里的地址`，再 `workbench restart`；没写的话打开会看到一页说明，地址已经替你填好。网页没有登录，多人共用的电脑请注意。

## 许可

本项目以 [MIT 许可证](LICENSE) 发布。tela 和模型各有各的许可（Ideogram 4.6 dev 是非商用许可）。发布包里的 `THIRD_PARTY_LICENSES.txt` 列出了程序用到的库的许可证；体检页下载的 ffmpeg 是 GPL 构建。
