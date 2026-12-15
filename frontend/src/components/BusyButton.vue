<script setup lang="ts">
// A button that runs async work: disabled with a spinner and a label while it runs. `run` gets a function
// to change that label (upload progress, "AI 正在写… 12 秒"). A thrown error becomes a red toast.
import { ref } from "vue";
import { errText } from "../lib/api";
import { toast } from "../lib/toast";

const props = defineProps<{ busyLabel: string; run: (label: (text: string) => void) => unknown; disabled?: boolean; type?: "button" | "submit" }>();
const label = ref<string | null>(null);

async function click() {
  if (label.value !== null) return;
  label.value = props.busyLabel;
  try { await props.run((text) => { label.value = text; }); }
  catch (e) { toast(errText(e), true); }
  finally { label.value = null; }
}
defineExpose({ click });
</script>

<template>
  <button :type="type || 'button'" :disabled="disabled || label !== null" @click="type === 'submit' ? undefined : click()">
    <template v-if="label !== null"><i class="spin"></i>{{ label }}</template>
    <slot v-else />
  </button>
</template>
