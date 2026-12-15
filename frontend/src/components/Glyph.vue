<script setup lang="ts">
import { GLYPHS } from "../lib/glyphs";
defineProps<{ name: string }>();
</script>

<template>
  <span :class="['glyph', `glyph-${name}`]" aria-hidden="true" v-html="GLYPHS[name]"></span>
</template>
