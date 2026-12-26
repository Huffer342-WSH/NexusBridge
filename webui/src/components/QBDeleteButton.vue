<!-- 多文件任务在播放器中优先删除当前文件，整任务删除另行确认。 -->
<script setup lang="ts">
import { ChevronDown, Trash2 } from '@lucide/vue';
import { NAlert, NButton, NButtonGroup, NDropdown, NIcon } from 'naive-ui';
const props = defineProps<{
  loading: boolean;
  error?: string;
  fileCount?: number;
  currentFile?: boolean;
  compact?: boolean;
}>();
const emit = defineEmits<{ confirm: [deleteFiles: boolean]; removeFile: [] }>();
function removeTask(files: boolean) {
  if (props.loading) return;
  if (files && props.fileCount !== 1 && !window.confirm('确认删除整个 qB 任务及其全部下载文件？此操作无法撤销。'))
    return;
  emit('confirm', files);
}
</script>
<template>
  <div @click.stop @dblclick.stop>
    <NButtonGroup>
      <NButton
        v-if="!compact"
        type="error"
        secondary
        :loading="loading"
        :disabled="loading"
        :title="currentFile ? '只删除当前文件并取消其下载' : '删除整个 qB 任务及其全部下载文件，无法撤销'"
        @click="currentFile ? emit('removeFile') : removeTask(true)"
      >
        <template #icon><NIcon :component="Trash2" /></template>
        {{ currentFile ? '删除当前文件' : '删除任务和文件' }}
      </NButton>
      <NDropdown
        trigger="click"
        :disabled="loading"
        :options="[
          { label: '删除整个任务和全部文件', key: 'all' },
          { label: '仅删除任务，保留文件', key: 'keep' },
        ]"
        @select="(key) => removeTask(key === 'all')"
      >
        <NButton type="error" secondary :disabled="loading" aria-label="选择删除方式"
          ><template #icon><NIcon :component="ChevronDown" /></template>
          <template v-if="compact">删除选项</template>
        </NButton>
      </NDropdown>
    </NButtonGroup>
    <NAlert v-if="error" type="error" :bordered="false">{{ error }}</NAlert>
  </div>
</template>
