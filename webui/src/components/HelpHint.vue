<!-- 点击查看说明，选中文字时保持气泡打开。 -->
<script setup lang="ts">
import { CircleHelp } from '@lucide/vue';
import { ref, watch } from 'vue';
import { NButton, NIcon, NPopover } from 'naive-ui';
withDefaults(defineProps<{ label?: string }>(), { label: '查看说明' });
const show = ref(false);

watch(show, (open, _, onCleanup) => {
  if (!open) return;
  function closeOnEscape(event: KeyboardEvent) {
    if (event.key !== 'Escape') return;
    event.stopPropagation();
    show.value = false;
  }
  window.addEventListener('keydown', closeOnEscape, true);
  onCleanup(() => window.removeEventListener('keydown', closeOnEscape, true));
});
</script>
<template>
  <NPopover
    v-model:show="show"
    trigger="click"
    to="body"
    scrollable
    placement="top"
    :style="{ maxWidth: 'min(360px, calc(100vw - 32px))', maxHeight: '50vh' }"
  >
    <template #trigger>
      <NButton quaternary circle size="small" :aria-label="label" :aria-expanded="show">
        <template #icon><NIcon :component="CircleHelp" /></template>
      </NButton>
    </template>
    <div style="overflow-wrap: anywhere; line-height: 1.6"><slot /></div>
  </NPopover>
</template>
