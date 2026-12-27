<script setup lang="ts">
import { ref } from 'vue';
import { ChevronDown, ChevronUp, RadioTower } from '@lucide/vue';
import { NButton, NIcon } from 'naive-ui';

defineProps<{ published: string; size: string; seeders?: number }>();
const expanded = ref(false);
</script>

<template>
  <div class="media-metrics">
    <span>{{ published }}</span>
    <span>{{ size }}</span>
    <span title="做种人数"><NIcon :component="RadioTower" /> 做种 {{ seeders ?? '-' }}</span>
    <NButton quaternary size="tiny" :aria-expanded="expanded" @click="expanded = !expanded">
      {{ expanded ? '收起' : '详情' }}
      <NIcon :component="expanded ? ChevronUp : ChevronDown" />
    </NButton>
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
</style>
