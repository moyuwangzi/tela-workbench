# Tela 片场

[tela](https://github.com/sfumato-ai/tela)（MiniMax-H3 等模型的推理引擎）的网页工作台：用中文写想法，AI 看着素材写成模型要的英文提示词，排队渲染，再提升画质、拼成短片。

![视频页](docs/img/ui-video.webp)

- **视频**：文生视频、图生视频、首尾帧、全能参考、分镜草稿、动作迁移、视频换人、视频编辑、续拍、配音、结构控制。
- **图片**：出图、改图、局部重绘。
- **导演台**：AI 把故事（或者一张分镜草稿）拆成镜头，逐镜渲染挑最好的一条，一键合成成片。
- **资料库**：演员 / 场景 / 道具所有短片共用，可以导出成 .zip，在别的工作台导入。
- 界面有中文 / English / Español，浅色 / 深色主题。

## 能做什么

| 文生视频 | 首尾帧 |
|---|---|
| ![文生视频](docs/img/case-t2v.webp) | ![首尾帧](docs/img/case-fl2v.webp) |
| **[全能参考](docs/reference.md)**：同一个人物，放进任何场景 | **[动作迁移](docs/motion-swap-edit.md)**：让你的角色跳别人的舞 |
| ![全能参考](docs/img/case-ref.webp) | ![动作迁移](docs/img/case-motion.webp) |

**[分镜草稿](docs/storyboard.md)**：画几格火柴人，拍成多个镜头。

![分镜草稿](docs/img/case-board-anime.webp)

## 使用指南

每篇都有步骤；讲视频用法的几篇还有案例，多数附上了用到的提示词，可以照着做。案例视频都是标准画质（1024×576），用内置 8 步加速的 H3 合并模型渲染；换别的模型，结果会有差别。动图没有声音，实际视频是带声音的。

| 想做的事 | 看这篇 |
|---|---|
| 一句话、一张图、首尾两张图变成视频 | [文生视频、图生视频、首尾帧](docs/text-image-to-video.md) |
| 让同一个人物出现在不同镜头里 | [全能参考](docs/reference.md) |
| 画草稿控制构图和镜头；视频页和导演台怎么选 | [分镜草稿](docs/storyboard.md) |
| 换人、换衣服、换画风，保留原来的动作 | [动作迁移、换人、编辑、结构控制](docs/motion-swap-edit.md) |
| 超过 15 秒的视频；给视频换声音 | [续拍和配音](docs/extend-dub.md) |
| 从故事做成一部短片 | [导演台](docs/director.md) |
| 出图改图、画质放大、高级设置、用中文改提示词 | [图片页、画质和提示词](docs/images.md) |
| 下载哪些模型，和 ComfyUI 共用模型 | [模型](docs/models.md) |
| 引擎、加速、文件夹、更新、命令行 | [设置和命令行](docs/settings.md) |

**视频能有多长**：单条最长 15 秒（跟着原视频走的玩法最长 22 秒），不会自动分段。要更长，用「续拍」接着拍，或者用导演台拆成多个镜头再合成。

## 界面

| 导演台 | 图片页 |
|---|---|
| ![导演台](docs/img/ui-director.webp) | ![图片页](docs/img/ui-image.webp) |
| **编辑一个镜头** | **浅色主题** |
| ![编辑一个镜头](docs/img/ui-shot.webp) | ![浅色主题](docs/img/ui-light.webp) |

## 安装

**配置要求**：NVIDIA 显卡和驱动，8 GB 显存就能跑（显存越大越从容）；内存 16 GB 可以用，一次视频别太长，要跑模型放大最好 32 GB。

### 用 AI agent 安装（推荐）

把下面这段话发给能在你电脑上执行命令的编程 agent（Claude Code、Codex、Cursor 等）：

```
请按照 https://github.com/moyuwangzi/tela-workbench 仓库里 guide.md 的步骤，
在这台电脑上部署 Tela 片场（tela + 网页工作台）。
安装位置、模型目录、下载哪些模型，先问我再动手；
下载了哪些模型就测试哪些功能，测完告诉我结果和访问地址。
```

agent 会照 [guide.md](guide.md) 先问清楚该你决定的事，再安装 tela、工作台和你选的模型，测试后给你一份报告。密钥（`HF_TOKEN`、LLM 的 key）由你自己填，agent 不经手。

### 下载发布包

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

### 从源码编译

需要 [Go](https://go.dev/dl/) 1.26+ 和 [Node.js](https://nodejs.org/) 22。

```bash
git clone https://github.com/moyuwangzi/tela-workbench.git && cd tela-workbench
make frontend && make build      # 得到 bin/workbench（网页已打包在里面）
bin/workbench                    # 启动并打开浏览器；数据放在源码目录下（var/、outputs/、local.env）
```

## 第一次打开

缺了什么，工作台会先打开**体检**页（以后在「设置」里也能打开），逐项检查显卡、tela、ffmpeg、模型、渲染引擎设置、写提示词的 AI、磁盘和内存，能一键做的直接点：下载 ffmpeg、按组下载官方模型、用已有的模型填好引擎设置。右上角「下载诊断包」可以发给别人帮忙看问题，里面不含密钥和提示词。

「设置 › 写提示词的 AI」填一个能看图的模型（本地 llama-server / Ollama，或任意 OpenAI 兼容接口）。不填也能用，提示词自己写。

模型可以只下一部分，缺什么就少什么功能；已经装过 ComfyUI 的话可以直接共用。清单见[模型](docs/models.md)。

## 许可

本项目以 [MIT 许可证](LICENSE) 发布。tela 和模型各有各的许可（Ideogram 4.6 dev 是非商用许可）。发布包里的 `THIRD_PARTY_LICENSES.txt` 列出了程序用到的库的许可证；体检页下载的 ffmpeg 是 GPL 构建。
