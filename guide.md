# 部署指南：从零装好 Tela 片场

这份指南写给代替用户部署的 AI agent（人照着做也行）。目标：在一台有 NVIDIA 显卡的 Linux 或 Windows 电脑上装好 tela 和片场工作台，按用户下载的模型逐项验证，最后交给用户一个能用的地址。

功能说明和配置项见 [README.md](README.md)。

---

## 0. 规则

- **先问再做**。下面第 1 节的问题，凡是用户没说清楚的都要问，不要自己假定路径。安装位置、模型目录、要下哪些模型，都是用户的决定。
- **把问题一次问完**，用一条消息列出来，并给出推荐的默认值，方便用户直接回答「都按默认」。
- **下载前说清楚大小和许可**。模型动辄 20 GB 一个，确认磁盘够、用户同意再下。要登录或同意许可的仓库（比如 Ideogram 4.6）由用户自己去网页同意。
- **不碰密钥**。Hugging Face / Civitai 的 token 让用户在网页「设置 › 下载模型」里自己填（或自己写进 `local.env` 的 `HF_TOKEN`、`CIVITAI_TOKEN`）；LLM 的 key 让用户在网页「设置」里填。不要在命令输出里打印它们，不要提交进 git。
- **不用 sudo、不改系统**，除非用户明确同意。装东西优先装在用户目录。
- **共享机器上守规矩**：用户说了 CPU 核数或显卡的限制，就写进 `local.env`（`TELA_CPUS` / `WORKBENCH_CPUS`），不要超。
- **测试只用测试数据**，测完删掉测试产生的作品，不动用户已有的东西。

---

## 1. 要问用户的问题

| # | 问题 | 推荐默认值 |
|---|---|---|
| 1 | 仓库克隆到哪个目录？ | `~/tela-workbench` |
| 2 | tela 已经装了吗？没装的话装到哪？ | 装到 `~/.local`（程序在 `~/.local/bin/tela`） |
| 3 | 构建要用 Go 和 Node.js：机器上已经有了吗？没有的话装到哪？ | 装在用户目录：`~/.local/go`、`~/.local/node` |
| 4 | 模型放在哪？已经有 ComfyUI 的 `models/` 吗？ | 新下载的放 `~/.tela/models`；已有 ComfyUI 的模型就直接用它的 `models/`（不用移动） |
| 5 | 要下载哪些模型？（把第 4 节的菜单和大小给用户看，可以一个都不下） | 只下「基础 + FL2VA」，约 53 GB |
| 6 | 模型目录所在磁盘有多少空间？（agent 可以自己用 `df -h` 查，再请用户确认） | — |
| 7 | 有没有给 AI 写提示词用的多模态 LLM（OpenAI 兼容接口，本地或云端）？ | 没有也能用，只是提示词要自己写 |
| 8 | 浏览器从哪里访问？本机、SSH 隧道，还是 JupyterHub 这类代理？ | 本机 `http://127.0.0.1:7860/` |
| 9 | 机器是不是多人共用？有没有 CPU 核数、端口的限制？ | 不限；端口 7860 / 8765 |

用户的回答记下来，后面每一步都按它来。

---

## 2. 检查机器（只读）

```bash
nvidia-smi --query-gpu=name,memory.total,memory.used,driver_version --format=csv
ldd --version | head -1          # glibc 版本：tela 的预编译版需要较新的 glibc
go version                       # 1.26 以上；只有构建时需要
node --version                   # 20.19+ 或 22.12+；只有构建时需要
which ffmpeg ffprobe             # 没有也行，见下
df -h <模型目录所在磁盘>
which apptainer singularity 2>/dev/null
```

- **系统**：Linux 按本指南做；Windows 按下面「用户是 Windows 时」做；macOS 没有 NVIDIA 显卡，跑不了 tela，如实告诉用户不支持。
- **显卡**：Ampere（sm_86）、Ada（sm_89）、Blackwell（sm_120）有预编译版。8 GB 显存就能跑，显存越大越从容。
- **内存**：16 GB 可以用，一次视频别太长；要跑模型放大最好 32 GB。
- **glibc 太旧**（tela 报 `GLIBC_2.xx not found`）：用 Apptainer 镜像跑 tela，见第 3 节。
- **ffmpeg**：没有也行，工作台装好后在体检页一键下载静态版（不用 sudo）；也可以用 Apptainer 镜像里的那份。

把发现的问题告诉用户，再继续。

### 用户是 Windows 时

判断方法：命令行是 PowerShell 或 cmd，`$env:OS` 是 `Windows_NT`。在 WSL 里运行的不算 Windows（`uname` 返回 Linux），按 Linux 的步骤做。

Windows 用发布包，不用构建：

1. 先告诉用户：Windows 版还没有人实测过，遇到问题请到 GitHub 提交 issue，附上「体检」页下载的诊断包。
2. 安装 tela（PowerShell，装到 `%LOCALAPPDATA%\tela`，并加进用户的 PATH）：

   ```powershell
   irm https://raw.githubusercontent.com/sfumato-ai/tela/main/install.ps1 | iex
   tela doctor
   ```

3. 从 https://github.com/moyuwangzi/tela-workbench/releases 下载 `tela-workbench-…-windows-amd64.zip`，解压到问题 1 的目录。数据放在 `%USERPROFILE%\TelaWorkbench`，`local.env` 也写在那里。
4. 模型按第 5 节下载（`hf` 命令在 PowerShell 里一样能用，把 `$M` 换成 `$env:M` 或直接写路径）。
5. 启动：`.\workbench.exe start`，然后按第 6、7 节配置和测试；命令里的 `bin/workbench` 换成 `.\workbench.exe`，`curl` 换成 `curl.exe`（Windows 10 起自带）。ffmpeg 缺的话用体检页的一键下载。

---

## 3. 安装 tela

```bash
curl -fsSL https://raw.githubusercontent.com/sfumato-ai/tela/main/install.sh | TELA_INSTALL_DIR=<问题2的目录> sh
<目录>/bin/tela --version
<目录>/bin/tela doctor           # 检查 GPU、显存、内存、模型、ffmpeg
```

`TELA_VERSION` 可以指定版本（默认最新）。

**glibc 太旧时**：tela 程序照常装在宿主机，再建一个带新 glibc 和 ffmpeg 的 Apptainer 镜像，在容器里跑它：

```bash
apptainer build ~/.local/share/tela/tela-ffmpeg.sif <仓库>/scripts/tela.def
```

然后在 `local.env` 里写 `TELA_CONTAINER=auto`（镜像在默认位置时就会自动用它；不在默认位置就另写 `TELA_SIF=<路径>`）。

---

## 4. 安装片场工作台

没有 Go 或 Node 时，装到用户目录（不用 sudo），装完把 `bin` 加进这次会话的 PATH：

```bash
# Go：https://go.dev/dl/ 的 linux-amd64 包
curl -fsSL https://go.dev/dl/go1.26.0.linux-amd64.tar.gz | tar -xz -C ~/.local && export PATH=~/.local/go/bin:$PATH
# Node.js：https://nodejs.org/ 的 linux-x64 包（22 LTS），解压后改名为 ~/.local/node
export PATH=~/.local/node/bin:$PATH
```

版本号以官网上的最新版为准。Go 发现 `go.mod` 要求更新的版本时会自己下载对应的工具链。

```bash
git clone https://github.com/moyuwangzi/tela-workbench.git <问题1的目录>
cd <问题1的目录>
make frontend && make build        # 网页（npm ci + vite）和程序（go build），得到 bin/workbench
bin/workbench version
cp local.env.example local.env
bin/workbench fetch-guides         # MiniMax 官方提示词指南，下到 var/prompt_guides/（几百 KB；网页启动时缺了也会自己下）
```

构建好以后运行只要 `bin/workbench`（网页已经打包在里面），Go 和 Node 只在构建和更新时用到。

按第 1 节的回答编辑 `local.env`，只改需要的行：

```bash
TELA_BIN=<tela 路径>                  # 不在 PATH 里时
TELA_MODELS=<模型目录>                # 新下载的模型放这里；不写就是 ~/.tela/models
COMFYUI_MODELS=<ComfyUI 的 models 目录>  # 已有 ComfyUI 的模型时；在 ~/ComfyUI/models 的话不用写
TELA_CPUS=0-7  WORKBENCH_CPUS=0-7      # 有限制时
WORKBENCH_PUBLIC_URL=https://…/proxy/7860/   # 经代理访问时，末尾的 / 不能少
LLAMA_URL=http://127.0.0.1:8080/v1     # 本地 LLM 的地址（可选）
```

多人共用、内存有限的会话（比如 JupyterHub、HTCondor、Slurm 作业）建议再加一行 `WORKBENCH_MEM_LIMIT_GB=<会话内存上限减 1 左右>`（体检页的「内存」一项会给出建议值）：任务把内存用到这个数时，工作台会先停掉它并说明原因，而不是让系统把整个会话停掉。

可选：「提升画质」里的 ESRGAN 类放大模型由程序里带的 `upscale.py` 运行，需要 Python 和 PyTorch。先建一个环境、按 CUDA 版本装好 PyTorch，再 `pip install -r requirements-upscale.txt`，然后在 `local.env` 里写 `WORKBENCH_PYTHON=<这个环境的 python>`。tela 自带的 SeedVR2 / RelayVSR 不需要这一步。

---

## 5. 模型

把下面的菜单（带大小）给用户，让用户选。**一个都不下也可以**：那样就只验证网页和 tela 能启动，不跑生成（第 7 节）。

| 组 | 解锁的功能 | 大小 |
|---|---|---|
| **A 基础**（B–F 都要它） | 文本编码器、视频和音频 VAE | 30.6 GB |
| **B FL2VA** | 文生视频、图生视频、首尾帧、续拍、配音；出图（用视频模型出单帧） | 22.9 GB |
| **C Ref2VA** | 全能参考、动作迁移、导演台带参考的镜头 | 22.9 GB |
| **D H3-Image** | 原生高清出图（4–16 MP）、改图 | 22.2 GB |
| **E Ideogram 4.6** | 出图（擅长文字）、改图；**不需要 A**；非商用许可，要登录并同意 | 19.3 GB |
| **F Viggle Remake** | 视频换人、视频编辑 | 42 GB（两个各 21 GB） |
| **G ControlNet** | 结构控制（需要 B 或 C） | 4.5 GB |
| **H 潜空间放大** | 超清（需要 B 或 C） | 0.7 GB |
| **I 放大模型** | 模型放大：RelayVSR ×2 5.3 GB、SeedVR2 3B 4 GB | 4–9 GB |

推荐的起步组合：A + B（约 53 GB）。再加 C 就有了导演台的主要功能。除了 SeedVR2 7B，每一组都可以在工作台装好后到体检页一键下载（不用装 `hf`；F 的换人和编辑分开下；E 要先在 Hugging Face 同意许可，并在「设置 › 下载模型」填 token）。

下载用 `hf`（`pip install -U huggingface_hub`；旧版叫 `huggingface-cli download`）。`M` 是用户的模型目录：

```bash
M=<模型目录>
# A 基础
hf download Comfy-Org/MiniMax-H3 text_encoders/qwen3vl_32b_minimax_h3_int8_convrot.safetensors \
  vae/minimax_h3_video_vae_int8_convrot.safetensors vae/minimax_h3_audio_vae_fp32.safetensors --local-dir "$M"
# B FL2VA（Pika 加速 LoRA，6 步）
hf download Comfy-Org/MiniMax-H3 diffusion_models/minimax_h3_fl2va_pruned_int8_convrot.safetensors \
  loras/pika_h3_flex_fl2va_v1_bf16.safetensors --local-dir "$M"
# C Ref2VA
hf download Comfy-Org/MiniMax-H3 diffusion_models/minimax_h3_ref2va_pruned_int8_convrot.safetensors \
  loras/pika_h3_flex_ref2va_v1_bf16.safetensors --local-dir "$M"
# D H3-Image
hf download Comfy-Org/MiniMax-H3-Image diffusion_models/minimax_h3_image_pruned_int8_convrot.safetensors --local-dir "$M"
hf download ostris/ostris_h3_image_vae ostris_h3_image_vae_fp16.safetensors --local-dir "$M/vae"
# E Ideogram 4.6（先让用户在网页上同意许可，并在「设置 › 下载模型」里填 Hugging Face 的 token，或运行 hf auth login）
hf download ideogram-ai/Ideogram-4.6-dev-Comfy diffusion_models/ideogram_4.6_int8_convrot.safetensors \
  text_encoders/qwen3vl_8b_int8_convrot.safetensors vae/flux2-vae.safetensors --local-dir "$M"
# F Viggle Remake（文件在仓库的 int8/ 下，下完挪进 diffusion_models/）
hf download Viggle/Viggle-Remake int8/viggle_remake_swap_pruned_int8_convrot.safetensors \
  int8/viggle_remake_edit_pruned_int8_convrot.safetensors --local-dir "$M/diffusion_models"
mv "$M"/diffusion_models/int8/viggle_remake_*.safetensors "$M/diffusion_models/" && rmdir "$M/diffusion_models/int8"
# G ControlNet
hf download Comfy-Org/MiniMax-H3 model_patches/minimax_h3_fun_controlnet_union_2.0_pruned_int8_convrot.safetensors --local-dir "$M"
# H 潜空间放大（社区上传）
hf download LBH-123-AI/Minimax_h3_latent_Upscaler \
  minimax_h3_latent_upscaler_3d_conv_v1/minimax_h3_latent_upscaler_3d_conv_v1_bf16.safetensors --local-dir "$M/latent_upscale_models"
mv "$M"/latent_upscale_models/minimax_h3_latent_upscaler_3d_conv_v1/*.safetensors "$M/latent_upscale_models/"   # 必须放在顶层
# I 放大模型
hf download Comfy-Org/RelayVSR diffusion_models/relayvsr_x2_lightx2v_int8_convrot.safetensors \
  vae/relayvsr_flash_vae_x2_fp32.safetensors --local-dir "$M"
hf download Comfy-Org/SeedVR2 diffusion_models/seedvr2_3b_int8_convrot.safetensors \
  vae/seedvr2_ema_vae_fp16.safetensors --local-dir "$M"
```

注意事项：

- 大文件放后台下，下完核对大小。`hf` 会用 `.cache` 断点续传。
- `hf download --local-dir` 会保留仓库里的子目录，所以上面的命令都把文件落在了正确的文件夹里（F、H 组要挪一下）。基模、LoRA、ControlNet 放在子文件夹里也找得到，Ideogram 的文本编码器和 VAE 也会自动找到；潜空间放大和放大模型必须放在各自文件夹的顶层。
- 用户已有其他 H3 合并模型（比如 10Eros）时，放进 `diffusion_models/` 就行，不用再下 B / C 的基模。
- 用户已有 ComfyUI 的模型时不用重下、也不用移动：在 `local.env` 写 `COMFYUI_MODELS`，或让用户在网页「设置 › 模型文件夹」里选 ComfyUI 的文件夹。工作台和 tela 会一起用两边的模型，同名文件优先用 `TELA_MODELS` 里的；不会改动那里已有的文件。用户想让新下载的模型也放进 ComfyUI，在「设置 › 下载模型」里选「ComfyUI 的模型文件夹」。
- 下完运行 `tela doctor`，确认模型被识别。

---

## 6. 启动和配置

```bash
cd <仓库>
bin/workbench start                            # 网页和后台任务进程；等网页能访问了才返回，并打印地址
bin/workbench status                           # 两个进程、引擎、队列
curl -s http://127.0.0.1:7860/api/status       # 能返回 JSON 就行
```

引擎（tela serve）不用手动启动，第一个任务会让后台任务进程把它起来。全新安装的默认模型是 10Eros，用户多半没有，所以要按实际下载的模型设置三栏。最简单的是让体检按已有的模型自动填：

```bash
curl -s -X POST http://127.0.0.1:7860/api/checkup/fix -H 'content-type: application/json' -d '{"action":"engine"}'   # 返回改了哪几栏（下了 D 或 E 也会填好出图栏）
```

也可以让用户在网页「设置 › 渲染引擎」里选，或者自己指定：

```bash
curl -s -X POST http://127.0.0.1:7860/api/engine -H 'content-type: application/json' -d '{
  "action": "save",
  "fl2va":  {"checkpoint": "minimax_h3_fl2va_pruned_int8_convrot.safetensors",  "lora": "pika_h3_flex_fl2va_v1_bf16.safetensors",  "styles": []},
  "ref2va": {"checkpoint": "minimax_h3_ref2va_pruned_int8_convrot.safetensors", "lora": "pika_h3_flex_ref2va_v1_bf16.safetensors", "styles": []},
  "image":  {"checkpoint": "", "lora": "none", "styles": []}
}'
```

- 没下 C 时，请求里不写 `ref2va` 这一栏（FL2VA 的基模放进 Ref2VA 栏会被拒绝），C 组的测试跳过。
- `image` 留空表示出图跟着视频栏走。下了 D 填 `minimax_h3_image_pruned_int8_convrot.safetensors`，下了 E 填 `ideogram_4.6_int8_convrot.safetensors`。文件在子文件夹里时，写相对 `diffusion_models/` 的路径，比如 `ideogram/ideogram_4.6_int8_convrot.safetensors`。
- 名字以 `GET /api/engine` 返回的 `available` 列表为准。保存时不配套的组合会被拒绝，并说明原因。

装完以后打开网页的「体检」页（`#/checkup`，或 `curl -s http://127.0.0.1:7860/api/checkup?fresh=1`）对一遍：每项是 `ok` / `warn` / `fail`，`fail` 都要处理。缺 ffmpeg 可以 `curl -s -X POST …/api/checkup/fix -H 'content-type: application/json' -d '{"action":"ffmpeg"}'`（下载静态版，放进数据目录的 `var/tools/ffmpeg`，不用 sudo）。

LLM：请用户打开网页「设置 › 写提示词的 AI」，选「本地 llama」或新建 OpenAI 兼容接口，填地址和 key、获取模型、保存。模型要能看图；思考型模型要把「最大输出长度」留足。

---

## 7. 测试流

原则：**下了哪些组就测哪些，没下的不测**。每项测试提交一个最小的任务（草稿画质、2 秒），等它完成，检查输出，记下结果。测完删除测试任务。

### 7.1 总是要做的（不需要任何模型）

```bash
curl -s -o /dev/null -w '%{http_code}\n' http://127.0.0.1:7860/      # 200
curl -s http://127.0.0.1:7860/api/status                             # engine / guides_ready / queue
curl -s http://127.0.0.1:7860/api/recipes | python3 -c 'import json,sys; print([r["id"] for r in json.load(sys.stdin)["recipes"]])'
<tela> --version && <tela> doctor
```

- `guides_ready` 为 `true` 才说明官方提示词指南下好了（第 4 节的 `fetch-guides`，或网页启动时自动下载；失败原因在 `bin/workbench log web`）。
- 用户能打开网页，看到左下角的状态灯，就算通过。
- **一个模型都没下时，到这里就结束。** 告诉用户哪些功能要下哪组模型。

### 7.2 提交任务和等待

所有生成测试都走同一个接口。素材格子的名字（`inputs` 的键）以 `GET /api/recipes` 返回的 `slots[].key` 为准。素材有两种来源：用 `POST /api/upload` 上传后返回的 `ref`（`u:…`），或者用前面测试的产物，写成 `o:<输出文件名>`。

```python
# test_flow.py —— 用法：python3 test_flow.py   （按需要改 TESTS）
import json, time, urllib.request
B = "http://127.0.0.1:7860/"
def api(path, body=None, method=None):
    req = urllib.request.Request(B + path, data=None if body is None else json.dumps(body).encode(),
                                 method=method or ("POST" if body is not None else "GET"),
                                 headers={"content-type": "application/json"})
    return json.load(urllib.request.urlopen(req, timeout=60))
def run(recipe, prompt, **params):
    job = api("api/jobs", {"recipe": recipe, "prompt": prompt, "quality": "draft", "seconds": 2, "seed": 1, **params})[0]
    for _ in range(600):                              # 最多 30 分钟；第一次要加载模型
        j = next(x for x in api("api/jobs") if x["id"] == job["id"])
        if j["status"] in ("done", "failed", "cancelled"):
            print(recipe, j["status"], j.get("output"), j.get("error") or "")
            return j
        time.sleep(3)
    raise TimeoutError(recipe)
```

每个完成的任务都要检查：

- `status` 是 `done`。
- `outputs/<output>` 文件存在。
- 视频用 `ffprobe` 看时长、尺寸、有没有音轨；图片看尺寸。
- 截一帧看一眼画面，不是黑屏、不是噪点。

### 7.3 按下载的组测试

| 下载了 | 测试（依次） | 通过标准 |
|---|---|---|
| A + B | `image`（出图，16:9）→ `t2v`（文生视频）→ `i2v`，`first` 用 `o:<出图结果>` → `extend`，`video` 用 `o:<t2v 结果>` → `dub`，同一个视频 | 都 `done`；`extend` 比原视频长；`dub` 的画面和原视频一致、有音轨 |
| + C | `ref`，`refs` 用 `o:<出图结果>` → `motion`，`character` 用出图结果、`video` 用 t2v 结果 | 画面里能认出参考图里的主体 |
| + D | 出图栏设成 H3-Image 后，跑 `image` 和 `imgedit`（`source` 用出图结果） | 出图约 4 MP；改图只改了提示词说的地方 |
| + E | 出图栏设成 Ideogram 后，跑 `image`，提示词里放一段引号文字，比如 `a poster with the headline "HELLO"`；再跑 `imgedit` | 文字写对；改图时未改动的地方和原图一致 |
| + F | `swap`：`video` 用 t2v 结果，`character` 用出图结果；`vedit`：`video` 用 t2v 结果，`pin` 用改过的首帧 | 动作和镜头跟原视频一致 |
| + G | `control`，`video` 用 t2v 结果 | 轮廓跟原视频一致 |
| + H | `t2v`，`quality` 设成 `"ultra"` | 尺寸是标准画质的 2 倍 |
| + I | `POST /api/jobs/<t2v 的 id>/upscale`，body `{"model": "tela:relayvsr", "scale": 2}` 或 `{"model": "tela:seedvr2", "scale": 2}`（可用的名字见 `GET /api/engine` 返回的 `available.upscalers`） | 新任务 `done`，尺寸翻倍 |
| 配置了 LLM | `POST /api/prompt`，body `{"recipe": "t2v", "idea": "一只猫在窗台上打哈欠", "seconds": 2}`，返回 `task`；再轮询 `GET /api/tasks/<task>`，直到 `status` 为 `done` | `result.prompt` 是英文且符合格式，`problems` 为空 |

- 提示词可以自己写英文，不依赖 LLM。各玩法的格式见网页「提示词怎么写」，或 `GET /api/recipes` 里的 `guide`。
- 第一个任务要加载模型（半分钟到几分钟），后面就快了。换栏位、换 LoRA 会重启引擎，属于正常现象。
- 失败时看 `j["error"]`、`bin/workbench log engine 100`（引擎）和 `bin/workbench log runner 100`（后台任务进程），修好再测同一项。

### 7.4 收尾

- 删除测试任务：`DELETE /api/jobs/<id>`。只删测试时记下的 id，它们的输出文件会一起删掉。
- 如果用测试图上传过素材，用 `DELETE /api/uploads/<name>` 删掉。
- 给用户一份报告，包括：
  - 装在哪：仓库、tela、模型目录；装了 ESRGAN 放大的话还有 Python 环境。
  - 访问地址。
  - 每组模型的测试结果（通过 / 失败 / 没下载所以没测）。
  - 还缺哪些模型，对应少了哪些功能。
  - 启动和停止的命令。

### 7.5 最后问一句：要不要快捷方式

报告交给用户之后，再问一句：「要不要在桌面或应用菜单里加一个快捷方式？」由用户决定，不要自己加。

- **服务器、远程机器、经代理访问的**：不需要，跳过。
- **个人电脑**：有了快捷方式，点一下就会在网页没运行时先启动它，然后用**默认浏览器**打开 `http://127.0.0.1:7860/`。引擎不用管，第一个任务会自动起来。

**Windows**：没有自动的快捷方式。请用户右键 `workbench.exe`，选「固定到开始屏幕」或「固定到任务栏」；点它就是需要时先启动、再用默认浏览器打开，任务栏右下角出现托盘图标。

**Linux 桌面**（GNOME、KDE、XFCE 等）：

```bash
bin/workbench shortcut install             # 应用菜单里加「Tela 片场」
bin/workbench shortcut install --desktop   # 桌面上也放一个图标
bin/workbench shortcut remove              # 去掉
```

- 点菜单项就是运行 `bin/workbench`（不带命令）：需要时先启动，用默认浏览器（`xdg-open`）打开，并显示托盘图标（打开、渲染和排队数、停止引擎、退出；有任务时「退出」不打断它们）。后台进程意外退出时托盘会把它重启。
- 右键菜单项有「停止」（`bin/workbench quit`），会关掉网页、后台任务进程、引擎和托盘；有任务在排队或渲染时不停，只提示。
- 纯 GNOME 要装 AppIndicator 扩展才有托盘（Ubuntu 自带）；没有托盘也能用。
- 验证：
  - 请用户在应用菜单里点一次，看浏览器是否打开工作台、托盘图标是否出现。
  - 再右键选「停止」，然后点一次，看能不能从停止状态重新启动。
  - GNOME 的桌面图标第一次可能要右键选「允许启动」。

---

## 8. 日常使用

```bash
bin/workbench                                     # 需要时先启动，再用默认浏览器打开（有桌面时显示托盘图标）
bin/workbench start | status                      # 启动 / 查看（会打印访问地址）
bin/workbench stop [web|runner|engine]            # 停止；有任务在排队或渲染时拒绝，--force 强制
bin/workbench restart [web|runner]                # 只重启网页（web）任何时候都可以，任务不受影响
bin/workbench log web|runner|engine|tray 100      # 日志
bin/workbench queue                               # 队列里有几个任务
```

网页「设置 › 渲染引擎」里也能启动、停止、释放显存。机器重启或会话结束后，重新运行 `bin/workbench start` 即可。

更新到新版本：`git pull && make frontend && make build`，然后 `bin/workbench restart`（有任务时会拒绝，等队列空了再重启；只重启网页可以随时 `bin/workbench restart web`）。用发布包的话，网页「设置 › 关于和更新」一键更新，或运行 `workbench update`（`--rollback` 退回上一个版本）；数据在 `~/TelaWorkbench` 不动。

---

## 9. 常见问题

| 现象 | 原因和处理 |
|---|---|
| 不知道哪里没装好 | 网页「设置 › 打开体检」逐项看；要别人帮忙时下载诊断包发过去（不含 key 和提示词） |
| `GLIBC_2.xx not found` | 系统太旧：用 Apptainer 镜像（第 3 节） |
| 浏览器打开是 403，或页面说「工作台还不认这个地址」 | 经代理访问但没设 `WORKBENCH_PUBLIC_URL`：照页面上给出的那一行写进 `local.env`，再 `workbench restart` |
| 换作品文件夹用「软链接」失败 | Windows 要先在系统设置里打开「开发者模式」，或者改用「全部移动」 |
| 代理地址打开是空白或 404 | 地址末尾少了 `/` |
| 引擎起不来 | 看 `bin/workbench log engine`：多半是模型名不对、缺文本编码器或 VAE、显存被别的程序占了 |
| 网页提示「后台任务进程没有运行」 | `bin/workbench start`；还起不来就看 `bin/workbench log runner` |
| `stop` / `restart` 说有任务 | 正常：等任务做完，或在网页里取消；确实要停就加 `--force`（正在渲染的任务会失败，排队的下次启动接着跑） |
| 打开是「网页还没有构建」 | 构建时漏了网页：`make frontend && make build`，再 `bin/workbench restart web` |
| 双击后端口不是 7860 | 7860 被别的程序占了，自动换了一个；`workbench status` 显示实际地址。想固定端口就在 `local.env` 写 `WORKBENCH_PORT`（被占时会报错而不是换） |
| 没有托盘图标 | 纯 GNOME 要装 AppIndicator 扩展；没有托盘时从应用菜单右键「停止」；`workbench log tray` 看原因 |
| 任务失败，说内存快用完了 | `WORKBENCH_MEM_LIMIT_GB` 的内存保护起作用了：先停掉引擎、关掉别的程序再提交，或把上限调高（不要超过会话的真实上限） |
| `checkpoint not found` | 设置里选的文件不在 `TELA_MODELS` 或 ComfyUI 文件夹的 `diffusion_models/` 下（子文件夹要写相对路径） |
| 下拉框里没有 ComfyUI 的模型 | ComfyUI 不在 `~/ComfyUI`：到「设置 › 模型文件夹」点「浏览…」选它的文件夹 |
| 换了 LoRA 第一条任务很慢 | 正常：tela 只在启动时加载 LoRA，要重启引擎 |
| 显存不够 | 关掉别的 GPU 程序；或在设置里「释放显存」；放大和生成不会同时跑 |
| AI 写提示词超时或返回空 | LLM 没连上（设置页「重新检测」），或思考型模型的输出长度不够 |
| 下载 Ideogram 403 | 还没在 Hugging Face 网页上同意许可，或没在「设置 › 下载模型」里填 token |
