<script lang="ts">
import type { Ref } from "vue";
export interface ConfirmLine { text: string; cls?: string; check?: Ref<boolean> }
export interface ConfirmAction { label: string; cls?: string; disabled?: boolean; run: () => Promise<unknown> }
</script>

<script setup lang="ts">
// A question with a few lines of explanation and one or more buttons; a button's work runs while the
// dialog stays open (a failure keeps it open with a red toast), then it closes.
import { ref } from "vue";
import AppDialog from "../components/AppDialog.vue";
import { errText } from "../lib/api";
import { toast } from "../lib/toast";

defineProps<{ title: string; lines: ConfirmLine[]; actions: ConfirmAction[]; maxWidth?: string }>();
const emit = defineEmits<{ done: [ok?: boolean] }>();
const running = ref(false);
async function go(a: ConfirmAction) {
  running.value = true;
  try { await a.run(); emit("done", true); }
  catch (e) { toast(errText(e), true); }
  finally { running.value = false; }
}
</script>

<template>
  <AppDialog :title="title" :max-width="maxWidth" @close="emit('done')">
    <div class="confirm-all">
      <template v-for="(l, i) in lines" :key="i">
        <label v-if="l.check" class="check"><input type="checkbox" :checked="l.check.value" @change="(e) => (l.check!.value = (e.target as HTMLInputElement).checked)" />{{ l.text }}</label>
        <p v-else :class="l.cls">{{ l.text }}</p>
      </template>
      <div class="btn-row end">
        <button v-for="a in actions" :key="a.label" :class="['btn', a.cls]" type="button" :disabled="a.disabled || running" @click="go(a)">{{ a.label }}</button>
      </div>
    </div>
  </AppDialog>
</template>
