<script setup lang="ts">
// Renders the one open pop-up menu (lib/popmenu). Inside a modal dialog it must live in the dialog too:
// a modal sits above everything else.
import { computed, nextTick, onBeforeUnmount, ref, watch } from "vue";
import { closeMenu, menu } from "../lib/popmenu";

const el = ref<HTMLElement>();
const pos = ref({ left: "0px", top: "0px" });
const target = computed(() => (menu.value?.anchor.closest("dialog[open]") as HTMLElement | null) || "body");

function place() {
  const m = menu.value;
  if (!m || !el.value) return;
  const r = m.anchor.getBoundingClientRect();
  const w = el.value.offsetWidth, h = el.value.offsetHeight;
  if (m.beside && innerWidth > 760) { // beside the rail, not over it
    pos.value = { left: `${r.right + 8}px`, top: `${Math.max(8, r.bottom - h)}px` };
  } else {
    pos.value = { left: `${Math.max(8, Math.min(r.left, innerWidth - w - 8))}px`,
      top: `${r.bottom + h + 4 > innerHeight ? r.top - h - 4 : r.bottom + 4}px` };
  }
  el.value.querySelector("button")?.focus();
}

function outside(e: PointerEvent) {
  const m = menu.value;
  if (!m || el.value?.contains(e.target as Node) || m.anchor.contains(e.target as Node)) return;
  closeMenu();
}
watch(menu, async (m) => {
  document.removeEventListener("pointerdown", outside, true);
  if (!m) return;
  await nextTick();
  place();
  document.addEventListener("pointerdown", outside, true);
});
onBeforeUnmount(() => document.removeEventListener("pointerdown", outside, true));

function keys(e: KeyboardEvent) {
  const btns = [...(el.value?.querySelectorAll("button") || [])];
  const i = btns.indexOf(document.activeElement as HTMLButtonElement);
  if (e.key === "Escape") { e.preventDefault(); closeMenu(true); }
  else if (e.key === "ArrowDown") { e.preventDefault(); btns[(i + 1) % btns.length].focus(); }
  else if (e.key === "ArrowUp") { e.preventDefault(); btns[(i - 1 + btns.length) % btns.length].focus(); }
  else if (e.key === "Tab") closeMenu();
}
function pick(run: () => void) {
  closeMenu();
  run();
}
</script>

<template>
  <Teleport v-if="menu" :to="target">
    <div ref="el" :class="['popmenu', menu.cls]" role="menu" :style="pos" @keydown="keys">
      <button v-for="(it, i) in menu.items" :key="i" type="button" role="menuitem" :tabindex="i ? -1 : 0"
        :class="{ on: it.on }" :aria-current="it.on ? 'true' : undefined" :lang="it.lang" @click="pick(it.run)">{{ it.label }}</button>
    </div>
  </Teleport>
</template>
