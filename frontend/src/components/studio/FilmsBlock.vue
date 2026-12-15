<script setup lang="ts">
// 成片: background music and its volume, and the assembled films.
import { computed } from "vue";
import TakeList from "../TakeList.vue";
import { useStudio } from "../../composables/studio";
import { t } from "../../lib/i18n";

const s = useStudio();
const { doc } = s;
const musicCards = computed(() => doc.cards.filter((c) => c.role === "music"));
const films = computed(() => s.jobs.value.filter((j) => j.kind === "film"));
</script>

<template>
  <div class="block">
    <div class="block-head"><h2>{{ t("成片") }}</h2></div>
    <div class="films">
      <div class="music-row">
        <span>{{ t("配乐") }}</span>
        <select :value="doc.music.card || ''" @change="(e) => (doc.music.card = (e.target as HTMLSelectElement).value || null)">
          <option value="">{{ t("不加配乐") }}</option>
          <option v-for="c in musicCards" :key="c.id" :value="c.id">{{ c.name }}</option>
        </select>
        <template v-if="musicCards.length">
          <span>{{ t("音量") }}</span>
          <input v-model.number="doc.music.volume" type="range" min="0" max="1" step="0.05" :aria-label="t('配乐音量')" />
          <span class="hint">{{ `${Math.round(doc.music.volume * 100)}%` }}</span>
        </template>
        <span v-else class="hint">{{ t("（在左边「本片素材 › 其他」点 + 加一段音频，用途选「配乐」）") }}</span>
      </div>
      <p class="hint" style="margin: 0">{{ t("合成时按顺序拼接每个镜头选中的那条（没选就用最新的一条），各镜头自己的声音保留，配乐垫在下面。") }}</p>
      <TakeList :jobs="films" grid narrow-empty :empty="t('还没有合成过。所有镜头都有成片后，点右上角「合成成片」。')" />
    </div>
  </div>
</template>
