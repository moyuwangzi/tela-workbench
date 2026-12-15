# Tela 片场

[tela](https://github.com/sfumato-ai/tela)（MiniMax-H3 等模型的 C++/CUDA 推理引擎）的网页工作台：用中文写想法，AI 看着素材写成模型要的英文提示词，排队渲染，再提升画质、拼成短片。

- **创作**：十二种玩法，从出图、改图到文生视频、首尾帧、全能参考、动作迁移、视频换人、续拍、配音、结构控制。
- **导演台**：AI 把故事拆成镜头，每镜勾选出场的演员、场景、道具，逐镜渲染挑最好的一条，一键合成成片。
- **资料库**：演员 / 场景 / 道具所有短片共用，一个演员可以有多张设定图和参考声音。
- 界面有中文 / English / Español，浅色 / 深色主题。

```
浏览器 ──(可选代理)──> 片场 UI 127.0.0.1:7860（FastAPI，本仓库）
                         ├─ 写提示词、拆分镜 ──> 任意 OpenAI 兼容的多模态 LLM（可选）
                         ├─ 截帧、裁剪、拼接 ──> ffmpeg
                         └─ 渲染队列 ─────────> tela serve 127.0.0.1:8765（模型常驻显存，带 API key）
```

## 用 AI agent 安装（推荐）

把下面这段话发给能在你机器上执行命令的编程 agent（Claude Code、Codex、Cursor 等）：

```
请按照 https://github.com/moyuwangzi/tela-workbench 仓库里 guide.md 的步骤，
在这台机器上部署 Tela 片场（tela + 网页工作台）。
安装位置、模型目录、下载哪些模型，先问我再动手；
下载了哪些模型就测试哪些功能，测完告诉我结果和访问地址。
```

agent 会照 [guide.md](guide.md) 来做：

1. 一次问清楚该你决定的事：装在哪、模型放哪、下哪些模型、有没有 LLM、从哪里访问。
2. 只读检查机器：显卡、glibc、磁盘空间。
3. 安装 tela 和网页，下载你选的模型。可以一个都不下，也可以只下一部分；每组模型的大小和解锁的功能都列在菜单里。
4. 下了哪组模型就测哪组功能，删掉测试数据，最后给你一份报告。

密钥（`HF_TOKEN`、LLM 的 key）由你自己填，agent 不经手。

## 手动安装

需要 Linux x86-64（只支持 Linux）、NVIDIA 显卡（24 GB 显存起，48 GB 比较从容）、Python 3.10+、ffmpeg、[tela](https://github.com/sfumato-ai/tela)，以及至少一套 MiniMax-H3 模型（见下文）。

```bash
curl -fsSL https://raw.githubusercontent.com/sfumato-ai/tela/main/install.sh | sh   # 安装 tela
git clone https://github.com/moyuwangzi/tela-workbench.git && cd tela-workbench
python3 -m pip install -r requirements.txt     # 建议放进 venv
cp local.env.example local.env                 # 改模型目录、Python、端口等，不进 git
scripts/fetch_prompt_guides.sh                 # MiniMax 官方提示词指南（不随仓库分发）
scripts/run_ui.sh start                        # 打开 http://127.0.0.1:7860/
```

第一次打开后：「设置 › 渲染引擎」给每一栏选你有的基模和 LoRA；「设置 › 写提示词的 AI」填一个能看图的模型（本地 llama-server / Ollama，或任意 OpenAI 兼容接口）。没有 LLM 也能用，只是提示词要自己写。引擎不用手动启动，提交任务时会自动起来。

停止和日志：`scripts/run_ui.sh stop|log`、`scripts/tela_serve.sh stop|log|status`。经代理访问（比如 JupyterHub 的 `…/proxy/7860/`）时在 `local.env` 设 `WORKBENCH_PUBLIC_URL`。代理或网关限制单个请求大小、上传大文件报 413 时，到「设置 › 上传方式」打开「分块上传」：超过 5 MB 的文件（上传素材、导入短片）会分成 5 MB 的小块依次上传。

### 桌面快捷方式（个人电脑）

在自己的电脑上用，可以加一个快捷方式，点一下就能打开。服务器上用不到。

```bash
scripts/open.sh                         # 网页没运行就先启动，然后用默认浏览器打开
scripts/open.sh stop                    # 停止网页和引擎
scripts/shortcut.sh install             # Linux 应用菜单里加「Tela 片场」
scripts/shortcut.sh install --desktop   # 桌面上也放一个图标
scripts/shortcut.sh remove              # 去掉快捷方式
```

快捷方式点开就是运行 `scripts/open.sh`，右键菜单里有「停止」。浏览器用的是系统默认的那个（`xdg-open`）。引擎不用管，第一个任务会自动启动它。GNOME 的桌面图标第一次可能要右键选「允许启动」。

### 旧系统

系统 glibc 太旧、tela 跑不起来时，可以用 Apptainer：`apptainer build ~/.local/share/tela/tela-ffmpeg.sif scripts/tela.def`，`TELA_CONTAINER=auto` 会自动在容器里跑 tela（tela 本身仍从宿主机的 `TELA_BIN` 读）。

## 模型

按 ComfyUI 的目录结构放在 `TELA_MODELS` 下（默认 `~/ComfyUI/models`），子文件夹也行。可以只下一部分，缺什么就少什么功能。也可以在「设置 › 下载模型」里贴 Hugging Face / Civitai 链接，由工作台下载到对应文件夹。

| 功能 | 文件 | 来源（Hugging Face） |
|---|---|---|
| **必需**：文本编码器、视频/音频 VAE | `text_encoders/qwen3vl_32b_minimax_h3_int8_convrot`、`vae/minimax_h3_video_vae_int8_convrot`、`vae/minimax_h3_audio_vae_fp32` | `Comfy-Org/MiniMax-H3` |
| 文生 / 图生 / 首尾帧 / 续拍 / 配音（FL2VA 栏） | `diffusion_models/minimax_h3_fl2va_pruned_int8_convrot` + 加速 LoRA（比如 `loras/pika_h3_flex_fl2va_v1_bf16`） | `Comfy-Org/MiniMax-H3` |
| 全能参考 / 动作迁移 / 导演台（Ref2VA 栏） | `diffusion_models/minimax_h3_ref2va_pruned_int8_convrot` + `loras/pika_h3_flex_ref2va_v1_bf16` | `Comfy-Org/MiniMax-H3` |
| 原生高清出图、改图 | `diffusion_models/minimax_h3_image_pruned_int8_convrot` + `vae/ostris_h3_image_vae_fp16` | `Comfy-Org/MiniMax-H3-Image`、`ostris/ostris_h3_image_vae` |
| Ideogram 4.6 出图、改图 | `diffusion_models/ideogram_4.6_int8_convrot`、`text_encoders/qwen3vl_8b_int8_convrot`、`vae/flux2-vae` | `ideogram-ai/Ideogram-4.6-dev-Comfy`（要登录并同意非商用许可） |
| 视频换人 / 视频编辑 | `diffusion_models/viggle_remake_{swap,edit}_pruned_int8_convrot` | `Viggle/Viggle-Remake`（`int8/` 下） |
| 结构控制 | `model_patches/minimax_h3_fun_controlnet_union_2.0_pruned_int8_convrot`（基模要用 pruned 版） | `Comfy-Org/MiniMax-H3` |
| 超清 | `latent_upscale_models/minimax_h3_latent_upscaler_3d_conv_v1_bf16` | 社区上传：`LBH-123-AI/Minimax_h3_latent_Upscaler` |
| 模型放大 | `relayvsr_x{2,4}…` + `relayvsr_flash_vae_x{2,4}_fp32`；`seedvr2_{3b,7b}…` + `seedvr2_ema_vae_fp16` | `Comfy-Org/RelayVSR`、`Comfy-Org/SeedVR2` |

各家的 H3 合并模型（比如 10Eros）放进 `diffusion_models/` 就能在下拉框里选到。ESRGAN 类放大模型（`upscale_models/`）另外需要 PyTorch 和 `requirements-upscale.txt`。

## 创作

| 玩法 | 素材 | 说明 |
|---|---|---|
| 出图 | 参考图 0–3 | 出图栏选了出图模型就用它，否则用视频模型出单帧 |
| 改图 | 原图 + 参考图 0–7 | 需要 H3-Image 或 Ideogram |
| 文生视频 | 无 | |
| 图生视频 | 首帧 | |
| 首尾帧 | 首帧 + 尾帧 | |
| 全能参考 | 图 1–4、声音 0–2 | 参考声音就是台词的音色 |
| 动作迁移 | 角色 + 场景（可选）+ 动作视频 | 可保留原视频声音 |
| 视频换人 | 原视频 + 新角色 1–2 张 | Viggle Remake，动作、镜头、原声来自原视频 |
| 视频编辑 | 原视频 + 改好的首帧 | 首帧可以用「AI 改首帧」生成 |
| 续拍 | 视频（≥ 2 秒） | 锁住最后 1.6 秒的画面和声音接着拍，一次最多接约 20 秒 |
| 配音 | 视频（≤ 22 秒） | 画面一帧不改，只生成声音 |
| 结构控制 | 结构视频 + 参考图 0–3 | 自动描轮廓（Canny），或直接用深度 / 骨架视频 |

通用的流程：选玩法 → 放素材 → 用中文写想法 → 「AI 写提示词」（每种玩法右上角有「提示词怎么写」）→ 选画幅、画质、时长 → 生成。每条结果都能「复用参数」「导出帧」「提升画质」，种子总是具体数字，可以复现。二采、放大的结果有「对比原版」，改图（包括「AI 改首帧」）的结果有「对比原图」，都是拖动分割线看前后：

<img src="docs/img/result-edit-compare.webp" width="560" alt="改图结果和原图对比">

- **画质**：草稿 / 标准 / 精细。视频约 0.40 / 0.59 / 0.92 MP；H3-Image 4 / 8 / 16 MP；Ideogram 1 / 2 / 4 MP。单段视频最长 22 秒（H3 的上限），更长的用导演台。
- **超清**：潜空间里放大 2 倍再采最后 2 步，细节是模型画出来的。3 秒 16:9：标准 1024×576 用时 21 秒，超清 2048×1152 用时 57 秒。左边是标准画质插值放大，右边是超清：

  ![标准与超清对比](docs/img/result-ultra.webp)

- **提升画质**：「二采」在约 1.8 倍分辨率上低力度重画一遍；「模型放大」先选 1.5× / 2× / 3× / 4×，再选 SeedVR2（补细节）、RelayVSR（快）或 ESRGAN 类模型。可以在生成前选好，出片后自动排队。
- **续拍**：2.3 秒的纸船视频续了 3.5 秒，前 4 张是原视频：

  ![续拍](docs/img/result-extend.webp)

- **结构控制**：右边是自动描出的轮廓，左边按「换成水彩动画，纸船变成小黄鸭」重拍：

  <img src="docs/img/result-control.webp" width="480" alt="结构控制">

- **Ideogram 4.6**：最擅长把字写对，海报、标志、包装都合适，1024×1024 约 4 秒，不用 CFG 和负面提示词。下面两张都是一次出的：

  ![Ideogram 4.6 海报](docs/img/result-ideogram-posters.webp)

  改图时画幅选「跟随素材」、只放一张原图，没改到的像素会原样保留。「把放映机换成红色热气球」：97.9% 的像素和原图完全相同。

  ![Ideogram 改图](docs/img/result-ideogram-edit.webp)

- **素材页 / 作品页**：多选后批量下载（zip）或删除；用 tela 命令行渲染的文件上传后能读出它的生成参数，一键填回对应玩法。

## 导演台

1. 在演员 / 场景 / 道具页建资料：设定图（可以多张，比如不同服装）、参考声音或环境声；「AI 识别」写出必须保持的特征。
2. 新建短片，从资料库导入本片要用的，写几句故事，「AI 拆分镜」拆成镜头（画面、台词、出场）。
3. 每镜勾选出场的角色和设定图；和上一镜的关系三选一：**硬切**、**接上一镜**（用上一镜最后一帧当首帧）、**无缝续拍**（锁住上一镜最后 1.6 秒接着拍，合成后像一个长镜头）。下面是无缝续拍的接缝，前 3 张是上一镜结尾：

   ![无缝续拍的接缝](docs/img/result-director-extend.webp)

4. 逐镜渲染、挑选，可以批量二采 / 放大，最后「合成成片」（可垫配乐）。已经做好的视频可以用「导入视频」直接当某一镜（上传，或者从作品、素材里选），合成、接上一镜、无缝续拍、模型放大都和渲染出来的一样，只是没有提示词，不能二采。
5. **导出 / 导入**：短片列表里每个短片右下角有「导出」，下载一个 `.tela-film.zip`，里面是短片本身、用到的演员 / 场景 / 道具、所有素材文件和全部候选、成片。在另一台电脑（或分享给别人）的「导演」页点「导入短片」选这个 zip，就会新建一个一样的短片：素材放进素材库（相同的文件只存一份），演员 / 场景 / 道具和已有的完全一样就直接用，否则新建一个，原有的东西都不会被覆盖。导出的文件里不带本机的路径。旁边的「删除」会先确认：短片本身删掉，候选和成片默认留在「作品」页，勾选后一起删；还有任务在排队或渲染的短片不能删。

## 设置

- **渲染引擎**：三栏模型。FL2VA 栏管文生、图生、首尾帧、续拍、配音；Ref2VA 栏管全能参考、动作迁移和带参考图的镜头；出图栏留空就跟着视频栏走。每栏选基模、加速 LoRA，并可以叠加任意多个风格 / 角色 LoRA。采样步数按模型自动配，也可以手填。
- **换 LoRA 要重启引擎**：tela 只在启动时加载 LoRA（经 HTTP 换会被拒绝）。热缓存下重启只要 14–25 秒，冷启动约 1 分半。同一套 LoRA 下换基模不用重启。队列会先跑不用重启的任务，减少切换。下面是同一种子、同一基模，只换叠加的 LoRA：

  ![LoRA 对比](docs/img/result-lora-compare.webp)

- **下载模型**：贴 Hugging Face / Civitai 链接，按路径或类型自动放进对应文件夹。要许可或要登录的，在 `local.env` 写 `HF_TOKEN` / `CIVITAI_TOKEN`，只会发给这两个站点。
- **写提示词的 AI**：可以保存多个供应商，随时切换；key 存在 `var/settings.json`（权限 600），不会发给浏览器。思考型模型要把「最大输出长度」留足。

## 环境变量

都可以写进 `local.env`，命令行上给的优先。带注释的完整列表见 `local.env.example`。

| 变量 | 默认值 | 作用 |
|---|---|---|
| `WORKBENCH_PYTHON` | `python3` | 跑网页的 Python |
| `TELA_BIN` | PATH 里的 `tela`，否则 `~/.local/bin/tela` | tela 程序 |
| `TELA_MODELS` | `~/ComfyUI/models`，否则 `~/.tela/models` | 模型根目录 |
| `TELA_CONTAINER` / `TELA_SIF` | `auto` / `~/.local/share/tela/tela-ffmpeg.sif` | 在 Apptainer 里跑 tela |
| `TELA_FFMPEG_DIR` | PATH 里的 | ffmpeg / ffprobe 所在目录 |
| `TELA_CPUS` / `WORKBENCH_CPUS` | 不限 | 绑核（`taskset` 格式，比如 `0-3`） |
| `TELA_PORT` / `WORKBENCH_PORT` | `8765` / `7860` | 端口 |
| `LLAMA_URL` | `http://127.0.0.1:8080/v1` | 「本地模型」供应商的地址 |
| `LLAMA_ENDPOINT_FILE` / `LLAMA_KEY_FILE` | 不用 / `~/.config/llama/api_key` | 地址会变的服务：从文件读 `host port` 和 key |
| `WORKBENCH_PUBLIC_URL` | 空 | 经代理访问的地址（也加进 Host 白名单） |
| `WORKBENCH_ALLOWED_HOSTS` | `127.0.0.1,localhost` | Host 头白名单 |
| `HF_TOKEN` / `CIVITAI_TOKEN` | 空 | 「下载模型」用 |
| `TELA_SLOT` / `TELA_CHECKPOINT` / `TELA_LORA` / `TELA_STYLES` / `TELA_SERVE_ARGS` | 按设置页 | 手动指定引擎启动时的模型组合（调试用） |

## 开发

```
backend/    main.py（HTTP 接口）recipes.py（玩法与 tela 请求）prompts.py（AI 写提示词）director.py（导演台）
            jobs.py（队列）engine.py（引擎）media.py（ffmpeg）uploads.py downloads.py library.py llm.py config.py
frontend/   纯静态 ES module，全部相对路径（兼容代理）
scripts/    run_ui.sh  tela_serve.sh  tela.sh  open.sh  shortcut.sh  fetch_prompt_guides.sh  upscale.py  i18n/
outputs/    作品，旁边的 .json 是完整记录（参数、提示词、发给 tela 的请求）
var/        运行时数据（不进 git）：上传、项目、任务、设置、API key、日志
```

界面文字照写中文并用 `t("…")` 包起来；译文在 `scripts/i18n/`，改完运行 `python3 scripts/i18n/build.py` 生成 `frontend/i18n/*.json` 并检查漏译。主题颜色在 `frontend/css/app.css` 开头。

## 安全和许可

- 两个服务都只监听 `127.0.0.1`；tela serve 要求 API key（`var/tela_api_key`）。网页本身没有登录，同一台机器上的其他用户能访问，多人共用的机器请注意。
- Host 头不在白名单的请求一律拒绝；上传有大小限制；发给 tela 的路径只来自上传、作品和派生目录。
- 本项目以 [MIT 许可证](LICENSE) 发布。模型和 tela 不在本仓库里，各有各的许可：Ideogram 4.6 dev 是非商用许可；MiniMax-H3-Image-PE 提示词受其社区许可约束（所以由 `fetch_prompt_guides.sh` 下载，不随仓库分发）。界面字体 Figtree 是 SIL OFL 1.1。
