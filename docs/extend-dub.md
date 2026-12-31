# 续拍和配音：突破 15 秒，换掉声音

[← 返回 README](../README.md)

## 怎样做出超过 15 秒的视频

「视频」页一次最长 15 秒，**不会自动切成几段**。要更长，有两条路：

| | 续拍 | 导演台 |
|---|---|---|
| 做法 | 从一条视频的结尾接着拍，一次最多加 20 秒，可以反复续 | 拆成多个镜头，各自渲染，再合成 |
| 看起来 | 一个不间断的长镜头 | 有剪辑、有机位变化的短片 |
| 适合 | 动作连贯的一场戏 | 有情节、换场景的故事 |

两种可以一起用：导演台里的「无缝续拍」就是续拍，合成后像一个长镜头。见[导演台](director.md)。

## 续拍

1. 视频卡片的「更多 › 续拍：接着往下拍」，或者在「视频」页选「续拍」，放上原视频（至少 2 秒）。
2. 写接下来发生什么，选往后接多长。
3. 生成。成片 = 原视频 + 新拍的部分。

模型锁住原视频最后 1.6 秒的画面和声音往下拍，所以动作、镜头和声音都连着。

[文生视频](text-image-to-video.md)的柴犬原来是 5 秒，往后续 4 秒：

![续拍](img/case-extend.webp)

想法：`它慢下来，甩掉身上的水，面朝大海坐下，镜头停在它的背影和朝阳上`

<details><summary>用到的提示词</summary>

```text
integrated_multimodal_description: [Shot 1] Live-action, cinematic, the same low-angle tracking shot on the beach at sunrise continues without a cut. The Shiba Inu slows to a trot, shakes its whole body and throws a ring of bright water drops around it, then sits down on the wet sand facing the sea, tongue out, chest rising and falling, while a thin sheet of foam slides around its paws. The camera slows down with the dog, circles gently behind it and settles on its back and the rising sun over the water.

overall_soundscape: Small waves on sand, the flapping of wet fur, panting, distant seagulls.

non_diegetic_music: The same light acoustic guitar, slowing to a last soft chord.
```

</details>

- 顺着原视频结尾的动作写。结尾正在跑，就先写「慢下来」，别直接写「它在睡觉」。
- 续的次数越多，人物和颜色越可能慢慢走样。两三次以后，建议换个镜头。

## 配音

画面一帧不改，重新生成声音：环境声、动作声、台词、配乐都会对着画面来。一次最长 22 秒。

1. 在「视频」页选「配音」，放上视频。
2. 写想要的声音，例如：`浪声，爪子踩水的声音，它叫了一声，最后进来一段吉他`。有台词就写原话：`她轻声说：雨好像小一点了`。
3. 生成，听过再决定用不用。

导演台里每条候选视频的「更多 › 重新配音」是同一个功能。
