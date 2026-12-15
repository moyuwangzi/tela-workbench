<script setup lang="ts">
// an explanation one click away instead of filling the page
defineProps<{ summary: string }>();
</script>

<template>
  <details class="more"><summary>{{ summary }}</summary><p class="hint" style="margin: 0"><slot /></p></details>
</template>
