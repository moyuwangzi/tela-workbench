<script setup lang="ts">
// A picture from the film's cast cards (演员 / 场景 / 道具), for a keyframe: a click picks it; the corner
// button shows it large.
import AppDialog from "../components/AppDialog.vue";
import Glyph from "../components/Glyph.vue";
import { t } from "../lib/i18n";
import { viewGallery } from "./open";

export interface CastGroup { name: string; items: { src: string; url: string; label: string }[] }
const props = defineProps<{ groups: CastGroup[] }>();
const emit = defineEmits<{ done: [it?: { src: string; url: string }] }>();
function zoom(g: CastGroup, i: number) {
  viewGallery(g.items.map((it) => ({ title: `${g.name}${it.label ? " · " + it.label : ""}`, url: it.url, kind: "image" })), i);
}
</script>

<template>
  <AppDialog :title="t('从出场卡片里挑一张')" wide @close="emit('done')">
    <div class="choose-box">
      <p v-if="!props.groups.length" class="empty-note">{{ t("这部短片还没有带图片的演员、场景或道具。先在左边「本片素材」里导入。") }}</p>
      <div v-for="g in props.groups" :key="g.name" class="cast-group">
        <div class="cast-group-head"><b>{{ g.name }}</b></div>
        <div class="choose-grid">
          <div v-for="(it, i) in g.items" :key="it.src + i" class="cell choose" tabindex="0" role="button"
            :aria-label="t('用「{v}」', { v: it.label || g.name })" @click="emit('done', it)" @keydown.self.enter.space.prevent="emit('done', it)">
            <div class="frame"><img :src="it.url" :alt="it.label || g.name" />
              <button class="zoom" type="button" :title="t('放大查看')" :aria-label="t('放大查看')" @click.stop="zoom(g, i)"><Glyph name="expand" /></button></div>
            <div class="cap"><span class="t">{{ it.label || g.name }}</span></div>
          </div>
        </div>
      </div>
    </div>
  </AppDialog>
</template>
