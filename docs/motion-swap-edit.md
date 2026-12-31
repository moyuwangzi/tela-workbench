# 动作迁移、视频换人、视频编辑、结构控制

[← 返回 README](../README.md)

这四种玩法都从**一段现有的视频**出发，区别在于保留什么、换掉什么：

| 玩法 | 从原视频里保留 | 换成新的 | 需要的模型 |
|---|---|---|---|
| **动作迁移** | 动作和节奏 | 人物、场景、画风 | Ref2VA |
| **视频换人** | 动作、表情、镜头、背景、原声 | 人物 | Viggle Remake swap |
| **视频编辑** | 除了改动以外的一切 | 衣服、天气、背景等一样东西 | Viggle Remake edit |
| **结构控制** | 轮廓、构图、运动 | 人物、场景、画风 | Fun ControlNet |

时长跟着原视频走，一次最长 22 秒。原视频更长时，在「高级设置」里调起点，分几段做。模型怎么下载见[模型](models.md)。

下面前三个案例用同一段原视频（用文生视频生成的），比较起来更清楚：

![原视频](img/case-dance.webp)

## 动作迁移

「角色」放小满，「场景」放雨夜老街，「动作视频」放上面那段。人物、场景、画风全换，动作照旧。

![动作迁移](img/case-motion.webp)

<details><summary>用到的提示词</summary>

```text
subject_definitions:
<Subject 1> is the young woman shown in <Picture 1>; short black bob hair with straight bangs, dark eyes, mustard-yellow hooded raincoat with patch pockets, dark navy trousers, white sneakers.
<Subject 2> is the rainy old street at night shown in <Picture 2>; brick and plaster shopfronts with wooden shutters, one tall black streetlamp with warm yellow light, wet pavement with puddles, dark teal sky.
<Subject 3> is the dance choreography of the performer in <Video 1>, abstracted as a move sequence, excluding the reference performer's identity, face, clothing and background.

summary: [reference generation] A 2D anime clip in which <Subject 1> performs the dance of <Subject 3> under the streetlamp of <Subject 2>.

retention_analysis: <Subject 1> is fully preserved: face, hair, raincoat, trousers and shoes. <Subject 2> is used as the environment. Only the timing and body movement of <Subject 3> are followed; the man, his clothes and the studio never appear.

detailed_description: [Shot 1] 2D anime, clean linework and flat cel shading, a full-body wide shot at eye level with a locked-off camera. <Subject 1> performs <Subject 3> in <Subject 2>, following every step, arm swing, clap and turn at the same time as in <Video 1>. She smiles with her mouth closed; the hem of her raincoat swings with each turn and small splashes jump from the wet pavement under her sneakers.

overall_soundscape: Light rain, sneakers on wet pavement, one hand clap.

non_diegetic_music: The music of <Video 1>.
```

</details>

- 动作视频最好是一个连续镜头、机位固定、全身入画。中间有剪辑切换，动作会乱。
- 提示词里要写明「只取动作，不要参考原来那个人的脸和衣服」，不然会串脸。「AI 写提示词」会自动写上。
- 声音选「保留原视频声音」，就和原视频逐帧对齐，适合卡点舞蹈。

## 视频换人

只换人，背景、灯光、镜头和原声都不变。「新角色」放小满。

![视频换人](img/case-swap.webp)

<details><summary>用到的提示词</summary>

```text
subject_definitions:
<Subject 1>: The woman from <Picture 1>, keeping her exact face, hair, build and outfit (short black bob hair with straight bangs, mustard-yellow hooded raincoat, dark navy trousers, white sneakers).

summary:
[video editing + reference generation + audio reuse] Replace the performer in <Video 1> with <Subject 1>, preserving the exact body choreography, facial timing, camera trajectory, environment and lighting from <Video 1> while keeping the original soundtrack from <Audio 1>.

retention_analysis:
<Subject 1> (throughout [Shot 1]): face, identity, hair and clothing fully_preserved from <Picture 1>.
<Video 1> (throughout [Shot 1]): scene layout, lighting, camera movement and every gesture attribute_transfer from <Video 1>.

detailed_description:
[Shot 1] Full-body wide shot matching the framing and the locked-off camera of <Video 1>. <Subject 1> performs the exact movements of the performer in <Video 1> in the same bright dance studio: side steps with arm swings, a clap overhead, a full turn and a final point toward the camera. Hair and raincoat react naturally.

overall_soundscape: Matches <Audio 1> verbatim.

non_diegetic_music: N/A
```

</details>

- 角色图用纯色背景，不然背景也可能被带进去。
- 「定稿首帧」可选：先把第一帧改成满意的样子，再让整段照着它走，最稳。

## 视频编辑

把白 T 恤换成红色连帽卫衣，其他不变。先要一张改好的第一帧：放上原视频后点「AI 改首帧」（要接写提示词的 AI），或者导出首帧，在「图片」页用「改图」改。这里用的是改图。

| 改好的首帧 | 成片 |
|---|---|
| ![改好的首帧](img/case-vedit-first.webp) | ![视频编辑](img/case-vedit.webp) |

<details><summary>用到的提示词</summary>

```text
Live-action full-body wide shot matching <Video 1>. The man now wears a bright red hooded sweatshirt with a front pocket and two white drawstrings. Everything else, his movements, his grey trousers, the dance studio, the lighting and the locked-off camera, stays exactly as in <Video 1>.
```

</details>

- 只描述改完的样子，不要提去掉的东西。
- 改好的首帧决定最终效果，先把它改满意再生成。
- 改动越局部越稳。整个人要换，用「视频换人」。

## 结构控制

照着原视频的构图和运动，拍一条完全不同的。这里用[文生视频](text-image-to-video.md)的柴犬当结构，换成剪纸动画里的狐狸：

| 结构视频 | 成片 |
|---|---|
| ![结构视频](img/case-t2v.webp) | ![结构控制](img/case-control.webp) |

<details><summary>用到的提示词</summary>

```text
integrated_multimodal_description: [Shot 1] A handmade cut-paper stop-motion animation: everything is made of flat pieces of coloured card with crisp scissor-cut edges, layered with small real shadows. A low-angle shot along a beach of layered beige card; the sea on the right is made of strips of blue and white paper, and a flat yellow paper sun hangs low behind. An orange paper fox with a white muzzle, black legs and a curled tail trots from the distance straight toward the camera along the waterline, stops, lowers its head to sniff the white paper foam at its feet, then lifts its head and walks on past the camera on the left. The paper waves slide in and out around its paws. The camera stays low and follows the fox.

overall_soundscape: Paper rustling, soft taps, a gentle wash of waves.

non_diegetic_music: A playful pizzicato string tune with a small glockenspiel.
```

</details>

- 「结构怎么取」默认从视频里自动描出轮廓线。视频本身就是深度图、骨架图或线稿时，选另一项，原样交给模型。
- 「跟随程度」有松、中、紧三档，先用「中」，这里就是。「松」只借大概的构图，同一段柴犬视频用「松」试过一次，狐狸的朝向和走位都没跟上。
- 提示词里把动作按原视频写一遍（从远处走来、停下、低头闻），比只写画风跟得准。
