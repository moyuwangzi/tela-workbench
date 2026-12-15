<script setup lang="ts">
// "1920×1080" under a picture or clip, read from the file itself when the record has no size.
import { ref, watchEffect } from "vue";
const props = defineProps<{ w?: number; h?: number; src?: string; kind?: string }>();
const natural = ref<[number, number] | null>(null);
watchEffect((onCleanup) => {
  natural.value = null;
  if ((props.w && props.h) || !props.src) return;
  if (props.kind === "image") {
    const img = new Image();
    img.onload = () => { natural.value = [img.naturalWidth, img.naturalHeight]; };
    img.src = props.src;
    onCleanup(() => { img.onload = null; });
  } else if (props.kind === "video") {
    const v = document.createElement("video");
    v.preload = "metadata";
    v.onloadedmetadata = () => { natural.value = [v.videoWidth, v.videoHeight]; };
    v.src = props.src;
    onCleanup(() => { v.onloadedmetadata = null; v.removeAttribute("src"); v.load(); });
  }
});
</script>

<template>
  <span class="dims"><template v-if="w && h">{{ w }}×{{ h }}</template><template v-else-if="natural">{{ natural[0] }}×{{ natural[1] }}</template></span>
</template>
