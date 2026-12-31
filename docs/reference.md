# 全能参考：让同一个人物出现在任何镜头里

[← 返回 README](../README.md)

放上角色、场景、道具的参考图，模型照着它们拍新画面。和图生视频的区别：参考图**不是第一帧**，人物可以换角度、换动作、换地方。

| 小满（图1） | 雨夜老街（图2） | 成片（5 秒） |
|---|---|---|
| ![小满](img/ref-xiaoman.webp) | ![老街](img/ref-street.webp) | ![成片](img/case-ref.webp) |

## 步骤

1. 「视频」页选「全能参考」。
2. 放 1 到 4 张参考图，一张图一样东西。还可以放最多 2 段参考声音，指定人物的音色或者音乐风格。
3. 写想法，用「图1」「图2」指代：`图1的小满走在图2的老街上，停在路灯下，抬头伸手接雨，说：雨好像小一点了`
4. 「AI 写提示词」→「生成」。

<details><summary>用到的提示词</summary>

```text
subject_definitions:
<Subject 1> is the young woman shown in <Picture 1>; short black bob hair with straight bangs, dark eyes, mustard-yellow hooded raincoat with patch pockets, dark navy trousers, white sneakers.
<Subject 2> is the rainy old street at night shown in <Picture 2>; brick and plaster shopfronts with wooden shutters, one tall black streetlamp with warm yellow light, wet pavement with puddles, dark teal sky.

summary: [reference generation] A 2D anime clip in which <Subject 1> walks along the street of <Subject 2> in the rain, stops under the streetlamp, looks up and smiles.

retention_analysis: <Subject 1> is fully preserved: face, hair, raincoat, trousers and shoes stay the same throughout. <Subject 2> is used as the environment, with its buildings, lamp, puddles and rain.

detailed_description: [Shot 1] 2D anime, clean linework and flat cel shading, a medium-wide shot at eye level. <Subject 1> walks from the left toward the streetlamp of <Subject 2>, hood down, hands in her pockets, her sneakers splashing in a puddle. She stops in the circle of warm light, tilts her face up to the falling rain, holds out her right palm to catch the drops and smiles. She (S1), a young woman with a soft clear voice, says: <d>[Chinese] 雨好像小一点了。</d> The camera tracks alongside her, then slowly pushes in to a medium shot of her face and hand.

overall_soundscape: Steady light rain on pavement, wet footsteps, one splash, drops ticking on the raincoat.

non_diegetic_music: A quiet lo-fi piano loop with soft vinyl crackle.
```

</details>

## 参考图怎么准备

- **人物**：全身、正面、纯色背景的设定图最准。背景杂乱的话，背景也可能被带进视频。
- **场景**：选没有人的空景。
- 没有现成的图，在「图片」页的「出图」里生成。这里的两张图就是这样来的。
- 同一个人物要反复用，就在「演员」页建成卡片，见[导演台](director.md)。

## 台词

想法里直接写「她说：……」。台词保持原文，提示词里会变成 `<d>[Chinese] …</d>`。给了参考声音，就写明「用声音1的音色」。

## 想控制构图

全能参考只管「长什么样」，不管人站在画面哪里。要控制机位和站位，用[分镜草稿](storyboard.md)。
