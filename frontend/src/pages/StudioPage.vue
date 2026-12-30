<script setup lang="ts">
// 导演台: a storyboard of shots. Actors, scenes and props come from the shared library (their own pages);
// each shot ticks who / what appears and, per entry, which of its files to send. The left column keeps the
// film's own material (配乐、画风参考、音效). Each shot renders as its own clip (several takes if you like),
// "接上一镜" continues from the previous shot's last frame, and 合成成片 joins the chosen takes.
import { computed, onBeforeUnmount, ref } from "vue";
import CastTree from "../components/studio/CastTree.vue";
import FilmsBlock from "../components/studio/FilmsBlock.vue";
import Inspector from "../components/studio/Inspector.vue";
import ShotStrip from "../components/studio/ShotStrip.vue";
import StoryBlock from "../components/studio/StoryBlock.vue";
import StudioHead from "../components/studio/StudioHead.vue";
import { createStudio, provideStudio, type Studio } from "../composables/studio";
import { errText } from "../lib/api";
import { t } from "../lib/i18n";
import { useJobs } from "../stores/jobs";

const props = defineProps<{ pid: string }>();
const error = ref("");
let studio: Studio | null = null;
try { studio = await createStudio(props.pid); } catch (e) { error.value = errText(e); }
if (studio) {
  provideStudio(studio);
  onBeforeUnmount(studio.dispose);
  useJobs().refresh();
}
const castOpen = computed(() => studio?.castOpen.value ?? true);
const drawer = computed(() => studio?.drawer.value ?? false);
</script>

<template>
  <div v-if="error" class="page"><p class="error">{{ error }}</p><a class="btn" href="#/director">{{ t("回到短片列表") }}</a></div>
  <div v-else :class="['studio', { 'cast-closed': !castOpen }]">
    <StudioHead />
    <CastTree />
    <div class="stage">
      <!-- the shot drawer covers the storyboard; while it is open the board takes no focus -->
      <section class="board" :inert="drawer || undefined">
        <StoryBlock />
        <ShotStrip />
        <FilmsBlock />
      </section>
      <Inspector />
    </div>
  </div>
</template>
