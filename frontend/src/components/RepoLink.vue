<script setup lang="ts">
// A project's name that links to its GitHub page: pointing at it rolls the name away and GitHub's mark in.
import { GITHUB_MARK } from "../lib/repos";
import { t } from "../lib/i18n";
defineProps<{ name: string; href: string }>();
</script>

<template>
  <a class="repo-link" :href="href" target="_blank" rel="noopener" :title="t('在 GitHub 上打开 {v}', { v: name })"
    ><span class="repo-name">{{ name }}</span><svg viewBox="0 0 24 24" aria-hidden="true"><path :d="GITHUB_MARK" /></svg></a>
</template>
