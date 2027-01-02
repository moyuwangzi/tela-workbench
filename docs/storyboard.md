# 分镜草稿：画几格简笔画，拍成多个镜头

[← 返回 README](../README.md)

把几格简笔画画在一张图里，火柴人就行。草稿决定机位、站位、动作和镜头顺序；人物长相、场景和画风来自你给的参考图。

![左边是草稿，右边是照着拍出来的视频](img/case-board-anime.webp)

## 视频页还是导演台？

两个地方都能用草稿，做法不一样：

| | 视频页「分镜草稿」 | 导演台「AI 拆分镜」 |
|---|---|---|
| 一次得到 | **一条**视频，镜头在里面自动切换 | **每格一个镜头**，各自渲染，最后合成 |
| 最长 | **15 秒**，不会自动分段 | 每个镜头 2 到 15 秒，总长不受 15 秒限制 |
| 最多几格 | 9 格 | 24 格 |
| AI 读草稿 | 逐格读，写成一份多镜头提示词 | 逐格读，写进每一镜的「画面描述」 |
| 草稿图传给视频模型吗 | 传，当构图参考 | 整片的草稿不传，只写成文字；给某一镜单独放的草稿会传 |
| 某一格不满意 | 整条重新生成 | 只重拍那一镜，还能多抽几条挑 |
| 镜头之间 | 同一次生成，人物、光线、声音连贯 | 可选硬切、接上一镜、无缝续拍 |
| 适合 | 4 到 6 格的短片段，想快点看到效果 | 格子多、时间长、要逐镜打磨的片子 |

**怎么选**：总长不超过 15 秒，先用视频页试一条；要更长，或者想一镜一镜挑，用导演台。

> 视频页为什么不自动分段？模型一次生成一整条，15 秒内人物和声音最稳定。要突破 15 秒，就用导演台拆成多个镜头再合成；或者把视频页的结果点「续拍」接着拍，见[续拍和配音](extend-dub.md)。

## 画草稿

- 一张图里画好所有格子，从左到右、从上到下，格子之间留出边框。
- 画清楚三件事：人在画面的哪里、有多大、朝哪边。脸不用画细。
- 特效用彩色线条：红线、光、雨、风。
- 画幅和成片一致，比如 16:9 的片子，每格也画成 16:9。

下面案例用的草稿，可以直接下载来试：

![四格草稿](img/board-sketch.png)

## 案例一：在视频页拍一条

1. 打开「视频」页，选「分镜草稿」。
2. 「人物 / 场景 / 道具」放参考图，最多 3 张，一张图一样东西。这里放了小满、纸箱里的小猫、雨夜老街。

   | 图1 小满 | 图2 纸箱里的小猫 | 图3 雨夜老街 |
   |---|---|---|
   | ![小满](img/ref-xiaoman.webp) | ![小猫](img/ref-kitten.webp) | ![老街](img/ref-street.webp) |

3. 「分镜草稿」放上面那张四格图。
4. 按格写想法，说清楚火柴人是谁：

   ```
   图1是小满，图2是纸箱里的小猫，图3是雨夜的老街。按分镜草稿的4格来：
   1，全景，左边路灯下的纸箱里坐着小猫，小满撑着红伞从右边慢慢走过来。
   2，从纸箱里往上仰拍，前景是小猫的两只耳朵，小满撑着红伞探头看下来，微笑，轻声说：你也没带伞呀？镜头缓慢推近她的脸。
   3，近景，小满的手从右边伸进来，把撑开的红伞架在纸箱上，小猫抬头看伞。
   4，高处俯拍，红伞在左下角路灯的光圈里，小满朝右上方跑远，一路踩起水花，镜头慢慢升高。
   ```

5. 点「AI 写提示词」。AI 先逐格读草稿，再写成 4 个 `[Shot]`，漏了格子会自动重写一遍。要接一个能看图的模型。
6. 时长选 11 秒，点「生成」。

结果就是本页最上面那条。

<details><summary>用到的提示词</summary>

```text
subject_definitions:
<Subject 1> is Xiaoman in <Picture 1>, a young girl with short black bob hair and straight bangs, large dark eyes, a mustard-yellow hooded coat with patch pockets, dark navy trousers, and white sneakers.
<Subject 2> is the grey tabby kitten in the cardboard box in <Picture 2>, with striped grey fur, big green eyes, a pink nose, white whiskers and front paws resting on the box rim.
<Subject 3> is the rainy night old street in <Picture 3>, with red-brick and plastered shopfronts, shuttered doors and small awnings, a tall black streetlamp glowing warm yellow, wet grey pavement with puddles reflecting the lamp, slanting rain, and a dark teal sky.
<Subject 4> is the open red umbrella specified in the user's notes and outlined in <Picture 4>, a bright-red canopy with visible ribs, a thin red shaft, and a curved handle.
<Picture 4> is a storyboard reference for [Shot 1] to [Shot 4], defining their viewpoint, subject placement, poses and shot order.

summary:
[reference generation] The target video is a 2D anime scene on the rainy night street of <Subject 3>, where <Subject 1> walks in with <Subject 4> toward <Subject 2> sitting in its cardboard box under the streetlamp, leans over the box and speaks softly, props the red umbrella over the box, and then runs away along the wet street as the camera rises. <Picture 4> supplies the four-shot framing, placement and order.

retention_analysis:
<Subject 1> (appears in [Shot 1], [Shot 2], [Shot 3], [Shot 4]): fully_preserved - her short black bob hair, dark eyes, mustard-yellow hooded coat, navy trousers and white sneakers are retained in every shot.
<Subject 2> (appears in [Shot 1], [Shot 2], [Shot 3], [Shot 4]): fully_preserved - the grey tabby kitten's striped fur, green eyes, pink nose and its cardboard box are retained.
<Subject 3> (appears in [Shot 1], [Shot 2], [Shot 3], [Shot 4]): fully_preserved - the brick frontage, shuttered doors and windows, black streetlamp, wet puddle-covered pavement and slanting rain are retained.
<Subject 4> (appears in [Shot 1], [Shot 2], [Shot 3], [Shot 4]): fully_preserved - the red canopy, ribs and shaft keep the same red color and shape throughout.
<Picture 4>: reference - only framing, placement and poses are followed; its pencil lines, white paper, panel borders and stick figures never appear in the video.

detailed_description:
The target video is a 2D anime animation with clean linework and soft cel shading, matching the finished look of <Picture 1>, <Picture 2> and <Picture 3>.
[Shot 1] A wide full shot at eye level in side view, following the first panel of <Picture 4>: a tall black streetlamp stands at the left with its lamp high near the top-left, throwing a narrow yellow-orange cone of light down onto the wet pavement of <Subject 3>. At left-centre, inside that light pool, sits the cardboard box of <Subject 2>, the grey tabby kitten upright with its paws on the rim, facing right. At the right of frame, smaller, <Subject 1> faces left holding <Subject 4> open above her head, and she walks slowly leftward toward the box, rain streaking down past the umbrella. The camera holds a static shot as puddle ripples spread under the lamp and the red canopy advances one small step at a time.
[Shot 2] At 00:03.000, the shot cuts to a low-angle close view looking upward from inside the box: the two ears and top of <Subject 2>'s head fill the bottom centre, cropped by the lower edge, with cardboard flaps framing the lower corners. Centred above, <Subject 1> leans over the box edge against the dark rainy sky, smiling down at the kitten, while the red canopy and ribs of <Subject 4> arc across the top of frame. The camera pushes in with small amplitude at slow speed toward her face as she says softly in a gentle young female voice, <d>[Chinese] 你也没带伞呀？</d> Raindrops drip from the umbrella rim and slide off her yellow hood.
[Shot 3] At 00:06.300, the shot cuts to a close-up from a slightly low angle beside the box. <Subject 2>'s head and ears sit at lower left above the box rim, cropped by the bottom edge, looking upward; the open red canopy of <Subject 4> fills the upper left and top centre with its shaft descending vertically. <Subject 1>'s forearm in her mustard sleeve enters from the right edge, her hand gripping the shaft and lowering it until the umbrella settles propped against the box rim; her fingers release and withdraw off-frame right, tiny droplets scattering from the fabric as the kitten tilts its head up and watches the canopy.
[Shot 4] At 00:08.700, the shot cuts to a high overhead bird's-eye wide shot. At lower left, <Subject 4> is seen from above as a round red canopy with radial ribs, small within the yellow-orange oval light pool around the box. Toward the upper right, <Subject 1> is tiny, running away along the diagonally receding street, kicking up pale splashes with every step, a trail of small splash rings marking her path. The camera rises slowly upward with small amplitude and settles, the rain still falling over the lamplight.

overall_soundscape:
Steady rain patters on pavement, umbrella fabric and cardboard throughout, with soft puddle ripples and a low night-street ambience. Slow wet footsteps approach, a sleeve rustles as the umbrella shaft is set down with a small clack, and rapid splashing footsteps recede into the distance.

non_diegetic_music:
A soft music-box melody at a slow tempo over warm sustained piano chords, joined by a light celesta line that gently thins and fades out at the end.
```

</details>

同一张草稿、同一份想法，把三张参考图换成真人风格：

![同一张草稿的真人版](img/case-board-live.webp)

**时长怎么选**：每格大约要 2 秒。4 格选 8 到 10 秒，有台词的格子多留 1 秒；6 格以上直接选满 15 秒。

## 案例二：在导演台拆成四个镜头

1. 在「演员」「场景」「道具」页建好小满、老街和小猫，新建短片，把它们导入「本片素材」。
2. 写故事，同样按格写：「1，…。2，…」。
3. 点故事下面的「+ 分镜草稿（可选）」，放上草稿。这时「镜头数」由草稿的格数决定，不用填。
4. 「总时长」按每格至少 2 秒来填，点「AI 拆分镜」。
5. 预览里对照一下每个镜头和草稿的格子。镜头数和格数对不上时会有提醒，可以再拆一次。
6. 点「用这套分镜」，逐镜渲染，挑好后「合成成片」。

![导演台里的草稿和拆出来的镜头](img/ui-director-board.webp)

四个镜头分别是 3、4.5、3、4.5 秒，合成后 15 秒。每一镜渲染了 2 条，挑了 1 条：

![导演台的成片](img/case-board-director.webp)

和视频页那条比：导演台每一镜都更从容，第二镜能演完「走近、弯腰、说话」；视频页那条的光线前后更统一，因为四个镜头是一次生成的。

拆好以后，这张草稿不再起作用：想调整构图，就改那一镜的「画面描述」，给那一镜单独放一张草稿（见下面），或者加一张**首帧**，让画面从那张图开始。见[导演台](director.md)。

## 给导演台的某一镜单独放草稿

打开一个镜头，在「出场」那一行的最后点「+ 草稿」。这张草稿只管这一镜，和视频页的用法一样，会当构图参考传给视频模型：

- **画一格**：这一镜就按这个构图、站位和动作来拍，中间不切换。
- **画几格**：在这一镜里依次切换几次，最多 9 格，每格大约要 2 秒。「画面」里按格写：「1，…。2，…」。
- 草稿算一张参考图：和出场的图、中间关键帧加起来最多 4 张。
- 可以和首帧、尾帧、接上一镜、无缝续拍一起用，开头那一刻以首帧或上一镜的结尾为准。
- 每次自动写提示词，AI 要先读一遍草稿，所以会多问一次 AI。

## 常见问题

- **画面里出现铅笔线或白纸**：提示词里要写明草稿的线条、白纸和边框不出现在成片里。「AI 写提示词」会自动加这一句，自己写时别漏。
- **人物认错了**：想法里写清楚「图1是谁」「左边的火柴人是谁」。
- **镜头切得太赶**：格子太多、时间太短。减几格，或者改用导演台。
- **构图没跟上草稿**：再抽一条，或者在想法里把那一格写得更具体，比如「从纸箱里往上仰拍」「人在画面右边三分之一」。
