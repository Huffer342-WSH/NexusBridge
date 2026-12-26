<!-- 悬停只预览信息，点击或键盘展开后才显示任务操作。 -->
<script setup lang="ts">
import { ref } from 'vue';
import { ChevronDown, ChevronUp, RadioTower } from '@lucide/vue';
import { NButton, NIcon, NPopover } from 'naive-ui';

defineProps<{ published: string; size: string; seeders?: number }>();
const expanded = ref(false);
const preview = ref(false);

function toggleDetails() {
  preview.value = false;
  expanded.value = !expanded.value;
}
</script>

<template>
  <div class="media-metrics">
    <span>{{ published }}</span>
    <span>{{ size }}</span>
    <span title="做种人数"><NIcon :component="RadioTower" /> 做种 {{ seeders ?? '-' }}</span>
    <NPopover
      v-model:show="preview"
      :animated="false"
      trigger="hover"
      :delay="250"
      :disabled="expanded"
      placement="top-end"
    >
      <template #trigger>
        <NButton quaternary size="tiny" :aria-expanded="expanded" @click="toggleDetails">
          {{ expanded ? '收起' : '详情' }}
          <NIcon :component="expanded ? ChevronUp : ChevronDown" />
        </NButton>
      </template>
      <div class="details preview"><slot /></div>
    </NPopover>
  </div>
  <slot name="summary" />
  <div v-if="expanded" class="details">
    <slot />
    <slot name="actions" />
  </div>
</template>

<style scoped>
.media-metrics {
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  gap: 4px 12px;
  color: #667085;
  font-size: 12px;
}
.media-metrics span {
  display: inline-flex;
  align-items: center;
  gap: 4px;
}
.media-metrics .n-button {
  margin-left: auto;
}
.details {
  display: grid;
  grid-template-columns: minmax(0, 1fr);
  gap: 8px;
  color: #475467;
  font-size: 13px;
  overflow-wrap: anywhere;
}
.preview {
  max-width: min(320px, 75vw);
}
</style>
