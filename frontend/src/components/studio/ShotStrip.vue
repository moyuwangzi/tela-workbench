<script setup lang="ts">
// 分镜: the shots in order, joined by 切 / 接 / 续; click one to edit it, drag to reorder, tick several for
// 批量二采 / 放大.
import { ask } from "../../dialogs/confirm";
import { watch } from "vue";
import RemoveButton from "../RemoveButton.vue";
import { LINK_NAME, useStudio } from "../../composables/studio";
import { vSortable } from "../../directives/sortable";
import { framesFor, moveItem, timecode, two, uid } from "../../lib/format";
import { t } from "../../lib/i18n";
import type { Shot } from "../../lib/types";
import BatchBar from "./BatchBar.vue";

const s = useStudio();
const { doc, picked } = s;
const JOIN: Record<string, string> = { cut: t("切"), chain: t("接"), extend: t("续") };
// forget ticks of shots deleted meanwhile
watch(() => doc.shots.map((x) => x.id).join(), () => { for (const id of [...picked]) if (s.shotIndex(id) < 0) picked.delete(id); });

function toggle(id: string) { if (picked.has(id)) picked.delete(id); else picked.add(id); }
function click(x: Shot, e: MouseEvent) {
  if ((e.target as HTMLElement).closest(".remove, .pick")) return;
  if (picked.size) { toggle(x.id); return; }
  s.sel.value = x.id;
}
const active = (x: Shot) => s.shotJobs(x.id).find((j) => j.status === "running" || j.status === "queued");
function move(from: number, to: number) {
  if (!moveItem(doc.shots, from, to)) return;
  doc.shots[0].link = "cut";
}
async function remove(id: string) {
  let i = s.shotIndex(id);
  if (i < 0) return;
  const x = doc.shots[i];
  const n = s.shotJobs(id).length;
  if (!(await ask(t("删除第 {n} 镜「{v}」？", { n: i + 1, v: x.title || x.text || t("未命名") }) + (n ? t("\n已渲染的 {n} 条结果还会留在「作品」里。", { n }) : ""), t("删除")))) return;
  i = s.shotIndex(id); // the strip may have changed while the question was open
  if (i < 0) return;
  doc.shots.splice(i, 1);
  picked.delete(id);
  if (doc.shots[0]) doc.shots[0].link = "cut";
  if (s.sel.value === id) s.sel.value = (doc.shots[i] || doc.shots[i - 1] || { id: null }).id;
}
function add() {
  const x: Shot = { id: uid(), title: "", seconds: 4, text: "", dialogue: "", cards: [], refs: [], link: doc.shots.length ? "chain" : "cut", prompt: "", chosen: null };
  const prev = doc.shots[doc.shots.length - 1];
  if (prev) { x.cards = [...prev.cards]; x.refs = (prev.refs || []).map((r) => ({ id: r.id, items: [...r.items] })); }
  doc.shots.push(x);
  s.sel.value = x.id;
}
</script>

<template>
  <div class="block">
    <div class="block-head"><h2>{{ t("分镜") }}</h2><span class="hint">{{ t("点镜头编辑，拖动调整顺序；黄色「接」表示从上一镜最后一帧续拍") }}</span></div>
    <div :class="['strip', { selecting: picked.size > 0 }]" :style="{ '--ar': doc.aspect.replace(':', '/') }">
      <template v-for="(x, i) in doc.shots" :key="x.id">
        <div v-if="i > 0" :class="['join', { chain: x.link !== 'cut' }]" :title="LINK_NAME[x.link]">{{ JOIN[x.link] || t("切") }}</div>
        <div v-sortable="{ group: 'shots', index: i, count: doc.shots.length, onMove: move }"
          :class="['shot', { on: x.id === s.sel.value, picked: picked.has(x.id) }]" tabindex="0" role="button"
          :aria-label="t('第 {n} 镜：{name}', { n: i + 1, name: x.title || x.text || t('第 {n} 镜', { n: i + 1 }) })"
          @click="(e) => click(x, e)" @keydown.self.enter.space.prevent="s.sel.value = x.id">
          <div :class="['frame', { empty: !s.currentTake(x) }]">
            <!-- .attr: a missing poster leaves no src (as a DOM prop, null would load the page itself and show a broken image) -->
            <img v-if="s.currentTake(x)" :src.attr="s.currentTake(x)!.poster_url" alt="" />
            <button class="pick" type="button" role="checkbox" :aria-checked="picked.has(x.id) ? 'true' : 'false'"
              :title="picked.has(x.id) ? t('取消勾选') : t('勾选，用来批量二采或放大')" :aria-label="t('勾选第 {n} 镜', { n: i + 1 })"
              @click.stop="toggle(x.id)"></button>
          </div>
          <span class="num">{{ two(i + 1) }}</span>
          <span v-if="active(x)" class="state"><i :class="['status-dot', active(x)!.status]" :title="active(x)!.stage"></i></span>
          <div class="cap"><span class="tc">{{ timecode(framesFor(x.seconds) / 24) }}</span><span class="t">{{ x.title || x.text || t("（还没写内容）") }}</span></div>
          <RemoveButton :label="t('第 {n} 镜', { n: i + 1 })" @remove="remove(x.id)" />
        </div>
      </template>
      <button class="add-shot" @click="add">{{ t("+ 加一个镜头") }}</button>
    </div>
    <BatchBar />
  </div>
</template>
