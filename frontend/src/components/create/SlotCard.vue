<script setup lang="ts">
// A loaded material in a slot: click (or Enter) opens it large; × removes it; pixel size underneath;
// with two or more in a slot, drag (or Alt+←/→) reorders them and the tags renumber.
import Dims from "../Dims.vue";
import Glyph from "../Glyph.vue";
import RemoveButton from "../RemoveButton.vue";
import { vSortable } from "../../directives/sortable";
import { vZoom } from "../../directives/zoom";
import { timecode } from "../../lib/format";
import type { Media, Slot } from "../../lib/types";

defineProps<{ slot: Slot; m: Media; index: number; count: number; tag: string }>();
const emit = defineEmits<{ remove: []; move: [from: number, to: number] }>();
</script>

<template>
  <div v-sortable="{ group: 'slot-' + slot.key, index, count, handle: '.frame', onMove: (a: number, b: number) => emit('move', a, b) }"
    :class="['slot', { wide: m.kind !== 'image' }]">
    <div v-if="m.kind === 'image' || m.kind === 'video'" v-zoom="{ title: `${tag} ${slot.label}`, url: m.url, kind: m.kind, label: slot.label }"
      class="frame filled">
      <img v-if="m.kind === 'image'" :src="m.url" :alt="slot.label" />
      <template v-else>
        <video :src="m.url" muted preload="metadata" playsinline></video>
        <span class="play"><Glyph name="play" /></span>
      </template>
      <span v-if="m.duration" class="dur tc">{{ timecode(m.duration) }}</span>
      <RemoveButton :label="slot.label" @remove="emit('remove')" />
    </div>
    <div v-else class="frame filled">
      <audio :src="m.url" controls preload="metadata"></audio>
      <span v-if="m.duration" class="dur tc">{{ timecode(m.duration) }}</span>
      <RemoveButton :label="slot.label" @remove="emit('remove')" />
    </div>
    <Dims v-if="m.kind === 'image' || m.kind === 'video'" :w="m.width" :h="m.height" :src="m.url" :kind="m.kind" />
    <div class="meta"><span class="tag">{{ tag }}</span><span>{{ slot.label }}</span></div>
  </div>
</template>
