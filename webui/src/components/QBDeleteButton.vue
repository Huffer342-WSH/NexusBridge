<!-- 多文件任务在播放器中优先删除当前文件，整任务删除另行确认。 -->
<script setup lang="ts">
import { ChevronDown, Trash2 } from '@lucide/vue';
import { computed, ref, watch } from 'vue';
import { NAlert, NButton, NButtonGroup, NDropdown, NIcon, NModal } from 'naive-ui';
const props = defineProps<{
  loading: boolean;
  error?: string;
  fileCount?: number;
  targetHash?: string;
  currentFile?: boolean;
  compact?: boolean;
}>();
const emit = defineEmits<{ confirm: [deleteFiles: boolean, targetHash?: string]; removeFile: [] }>();
const confirming = ref(false);
let confirmationHash: string | undefined;
watch([() => props.targetHash, () => props.loading], () => {
  confirming.value = false;
});
const options = computed(() => {
  const keep = { label: '仅删除任务，保留文件', key: 'keep' };
  if (!props.compact && !props.currentFile) return [keep];
  return [{ label: props.compact ? '删除任务和文件' : '删除整个任务和全部文件', key: 'all' }, keep];
});

function removeTask(files: boolean) {
  if (props.loading) return;
  // 仅已知的单文件任务允许一键删盘，文件数未知时也需要确认。
  if (files && props.fileCount !== 1) {
    confirmationHash = props.targetHash;
    confirming.value = true;
    return;
  }
  emit('confirm', files, props.targetHash);
}

function confirmDeletion() {
  if (!confirming.value || props.loading || confirmationHash !== props.targetHash) return;
  confirming.value = false;
  emit('confirm', true, confirmationHash);
}
</script>
<template>
  <div class="qb-delete" @click.stop @dblclick.stop>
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
      <NDropdown trigger="click" :disabled="loading" :options="options" @select="(key) => removeTask(key === 'all')">
        <NButton type="error" secondary :disabled="loading" aria-label="选择删除方式"
          ><template #icon><NIcon :component="ChevronDown" /></template>
          <template v-if="compact">删除选项</template>
        </NButton>
      </NDropdown>
    </NButtonGroup>
    <NAlert v-if="error" :key="error" class="qb-delete-error" type="error" closable :bordered="false">{{
      error
    }}</NAlert>
    <NModal
      v-model:show="confirming"
      preset="dialog"
      type="error"
      title="删除整个 qB 任务和文件？"
      content="将永久删除整个 qB 任务及其全部下载文件，无法撤销。"
      negative-text="取消"
      positive-text="永久删除"
      :positive-button-props="{ type: 'error', disabled: loading }"
      :style="{ width: 'min(440px, calc(100vw - 28px))' }"
      @positive-click="confirmDeletion"
    />
  </div>
</template>

<style scoped>
.qb-delete {
  min-width: 0;
  max-width: 100%;
}

.qb-delete-error {
  margin-top: 8px;
  overflow-wrap: anywhere;
}
</style>
