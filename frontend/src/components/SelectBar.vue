<script setup lang="ts">
// The sticky bar under a grid: 全选 / 反选 / 全不选 and the count on the left, the page's actions right.
import type { Selection } from "../composables/selection";
import { t } from "../lib/i18n";
defineProps<{ sel: Selection; shown: number }>();
</script>

<template>
  <div class="page-foot selbar">
    <div class="sel-ops">
      <button class="btn small ghost" type="button" :disabled="!shown" @click="sel.all()">{{ t("全选") }}</button>
      <button class="btn small ghost" type="button" :disabled="!shown" @click="sel.invert()">{{ t("反选") }}</button>
      <button class="btn small ghost" type="button" :disabled="!sel.size.value" @click="sel.none()">{{ t("全不选") }}</button>
      <span class="sel-count">{{ sel.size.value ? t("已选 {n} 个", { n: sel.size.value }) : "" }}</span>
    </div>
    <span class="spacer"></span>
    <slot name="info" />
    <slot />
  </div>
</template>
