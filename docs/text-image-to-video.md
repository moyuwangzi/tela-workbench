# 文生视频、图生视频、首尾帧

[← 返回 README](../README.md)

最基本的三种玩法，都在「视频」页。步骤一样：选玩法 → 放图（文生视频不用）→ 用中文写想法 → 「AI 写提示词」→ 选画质和时长 → 「生成」。单条最长 15 秒，更长的见[续拍和配音](extend-dub.md)或[导演台](director.md)。

| 玩法 | 要准备 | 什么时候用 |
|---|---|---|
| 文生视频 | 什么都不用 | 先试想法；对人物长相没有要求 |
| 图生视频 | 一张首帧 | 已经有满意的图，让它动起来 |
| 首尾帧 | 首帧和尾帧 | 知道开头和结尾，要中间的变化过程 |

## 文生视频

想法：`清晨的海边，一只柴犬追着浪花跑，镜头低角度跟拍`。5 秒，16:9。

![柴犬追浪花](img/case-t2v.webp)

<details><summary>用到的提示词</summary>

```text
integrated_multimodal_description: [Shot 1] Live-action, cinematic, a low-angle medium-wide tracking shot frames a red-brown Shiba Inu on a wide empty beach at sunrise, the camera only a hand's height above the wet sand. A thin sheet of foam slides up the sand from the right; the dog bounds after it, front paws splashing, ears back and tail curled. The wave draws back, the dog stops, lowers its head to sniff the foam, then a new wave runs in and it leaps sideways and gallops toward the camera, throwing up bright drops of water. Low golden sunlight comes from behind, rim-lighting its fur and the spray. The camera tracks alongside the dog from right to left at a steady speed, keeping it in the centre of the frame.

overall_soundscape: Small waves breaking and fizzing on sand, quick wet paw steps, water splashes, one short happy bark near the end, a few distant seagulls.

non_diegetic_music: A light acoustic guitar figure at a relaxed tempo with soft hand claps.
```

</details>

写想法的要点：

- 写**看得见的动作**，按先后顺序：「浪退了，它停下来闻泡沫，又一道浪来，它跳开跑向镜头」比「它很开心」管用。
- 写一句**镜头**：低角度、跟拍、缓慢推近。想要明显的推近，就写清起止，比如「从全身推到脸部特写」。
- 声音也由模型一起生成。环境声、台词、配乐都可以写；不要配乐就写「没有配乐」。

## 图生视频

首帧就是你给的图，视频从它开始。首帧可以在「图片」页生成，也可以上传。

| 首帧 | 成片（4 秒） |
|---|---|
| ![首帧](img/case-i2v-first.webp) | ![成片](img/case-i2v.webp) |

想法：`雨停了，阳光照进来。她抬头看向窗外，微笑，捧起杯子喝一小口，镜头慢慢推近`

<details><summary>用到的提示词</summary>

```text
For the target video, at 0.00 seconds into the target video, <Picture 1> (from [Shot 1]) is fully referenced.

integrated_multimodal_description: [Shot 1] 2D anime, clean linework and flat cel shading, a medium shot by a cafe window. The young woman in the yellow raincoat keeps both hands around the white cup while steam curls up. She blinks, lifts her head and turns her face toward the window on the left; the raindrops on the glass slow down and a warm band of sunlight slides across the table and her sleeve. Her eyes widen a little, then she smiles with her mouth closed, raises the cup with both hands and takes a small sip. The camera pushes in with small amplitude at slow speed toward her face.

overall_soundscape: Soft rain on glass that thins out and stops, a quiet cafe murmur, the cup touching the table.

non_diegetic_music: A slow solo piano melody with soft, warm chords.
```

</details>

- 图里已经有的东西不用再描述，重点写**接下来发生什么**。
- 画幅跟着首帧走。
- 动作要从图里的姿势出发。图里坐着，就别写「她跑进来」。

## 首尾帧

给开头和结尾两张图，模型补出中间的变化。

| 首帧 | 尾帧 | 成片（5 秒） |
|---|---|---|
| ![首帧](img/case-fl2v-first.webp) | ![尾帧](img/case-fl2v-last.webp) | ![成片](img/case-fl2v.webp) |

想法：`镜头不动，时间快速流逝：云飞快飘过，天色从傍晚变成深夜，面包店的窗户和路灯依次亮起`

<details><summary>用到的提示词</summary>

```text
How the reference pictures align with the target video — Picture 1 (from Shot 1) aligns with the 0.00-second mark of the target video; Picture 2 (from Shot 1) aligns with the 5.17-second mark of the target video.

integrated_multimodal_description: [Shot 1] 2D anime, clean linework and flat cel shading, an eye-level wide shot of a small street corner with a bakery, a bench and a streetlamp. The camera is locked off and never moves. Time passes quickly: clouds race across the blue sky, the long shadows sweep over the pavement from left to right, the sky turns orange, then violet, then deep blue. The bakery windows light up one after another, the streetlamp flickers twice and glows warm yellow, and its light spreads in a circle over the pavement and the bench as the first stars appear.

overall_soundscape: Birds chirping that fade out, a light breeze, the click and faint hum of the streetlamp, crickets at the end.

non_diegetic_music: A gentle music-box melody at a slow tempo.
```

</details>

- 尾帧最好用「图片」页的「改图」从首帧改出来，这样位置对得上。这里就是用改图把白天改成夜晚。
- 两张图构图差很多时，要写清楚镜头或人物怎么过去，否则中间容易突然跳变。

## 不满意时

- **再抽一条**：同样的设置换个种子，差别可能很大。先用「草稿」画质多抽几条，挑好以后「复用参数」，用同一个种子换更高的画质。
- **改提示词**：点「编辑」可以左右对照中文改，见[改提示词](images.md#用自己的语言改提示词)。
- **画面糊**：用「提升画质」，或者直接选更高的画质。
