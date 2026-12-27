<script lang="ts">
let queue = Promise.resolve();
</script>
<script setup lang="ts">
import { ref, watch, onMounted, onBeforeUnmount } from 'vue';
import { NButton } from 'naive-ui';
import { api } from '../api';

const props = defineProps<{ hash: string; complete: boolean }>();
const emit = defineEmits<{ open: []; summary: [hash: string, summary: { count: number; playable: boolean }] }>();
const host = ref<HTMLElement>();
const label = ref('');
let visible = false;
let queued = false;
let lastRead = 0;
let observer: IntersectionObserver;

function schedule() {
  if (!visible || queued || document.hidden || Date.now() - lastRead < 30000) return;
  queued = true;
  queue = queue.then(async () => {
    try {
      if (!visible || document.hidden) return;
      const list = await api.getQBFiles(props.hash);
      const videos = list.files.filter((f) => f.video);
      const ready = videos.filter((f) => f.progress >= 1 && f.available).length;
      const skipped = videos.filter((f) => !f.priority).length;
      label.value = videos.length
        ? '视频 ' + ready + ' / ' + videos.length + ' 已完成' + (skipped ? ' · ' + skipped + ' 未选择' : '')
        : list.files.length + ' 个文件';
      emit('summary', props.hash, { count: list.files.length, playable: list.files.some((f) => f.available) });
      lastRead = Date.now();
    } catch {
      label.value = '清单暂不可用';
    } finally {
      queued = false;
    }
  });
}
function invalidate() {
  lastRead = 0;
  schedule();
}
watch(() => props.complete, invalidate);
onMounted(() => {
  observer = new IntersectionObserver((entries) => {
    visible = entries[0].isIntersecting;
    schedule();
  });
  if (host.value) observer.observe(host.value);
  window.addEventListener('nexusbridge:qb-changed', invalidate);
  document.addEventListener('visibilitychange', schedule);
});
onBeforeUnmount(() => {
  visible = false;
  observer.disconnect();
  window.removeEventListener('nexusbridge:qb-changed', invalidate);
  document.removeEventListener('visibilitychange', schedule);
});
</script>
<template>
  <div ref="host" class="file-summary">
    <small :title="label">{{ label }}</small>
    <NButton quaternary size="small" @click.stop="emit('open')">管理文件</NButton>
  </div>
</template>
<style scoped>
.file-summary {
  display: flex;
  gap: 8px;
  align-items: center;
  justify-content: space-between;
  color: #667085;
  min-height: 32px;
  flex-wrap: wrap;
  container-type: inline-size;
}
.file-summary small {
  flex: 1 1 0;
  min-width: 0;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}
.file-summary .n-button {
  flex: none;
}
@container (max-width: 220px) {
  .file-summary small {
    height: 18px;
    line-height: 18px;
    flex-basis: 100%;
  }
  .file-summary .n-button {
    margin-left: auto;
  }
}
</style>
