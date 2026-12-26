<script setup lang="ts">
import { computed, ref, onMounted, onBeforeUnmount } from 'vue';
import { NAlert, NButton, NModal, NSpace, NRadioGroup, NRadioButton } from 'naive-ui';
import { api } from '../api';
import type { QBFileList } from '../types';
import QBFilePicker from './QBFilePicker.vue';

const props = defineProps<{ hash: string; beforeRemove?: (ids: number[]) => Promise<void> }>();
const emit = defineEmits<{ close: []; changed: [] }>();
const data = ref<QBFileList>();
const priorities = ref<Record<number, number>>({});
const marked = ref<Record<number, number>>({});
const removing = ref(false);
const busy = ref(false);
const error = ref('');
const notice = ref('');
let timer: number | undefined;
let version = 0;
const blocked = computed(() => busy.value || /^(checking|moving)/i.test(data.value?.state ?? ''));
const changes = computed(
  () =>
    data.value?.files.filter((f) =>
      removing.value ? marked.value[f.index] : priorities.value[f.index] !== f.priority,
    ) ?? [],
);
const empty = computed(() => !data.value?.files.some((f) => priorities.value[f.index]));
function reset(list: QBFileList) {
  data.value = list;
  priorities.value = Object.fromEntries(list.files.map((f) => [f.index, f.priority]));
  marked.value = {};
}
async function load() {
  if (busy.value || document.hidden) return;
  const token = ++version;
  try {
    const list = await api.getQBFiles(props.hash);
    if (token !== version) return;
    const old = data.value;
    if (!old) reset(list);
    else if (
      list.files.length !== old.files.length ||
      list.files.some(
        (f, i) => f.index !== old.files[i].index || f.size !== old.files[i].size || f.name !== old.files[i].name,
      )
    ) {
      reset(list);
      notice.value = '文件清单发生变化，请重新选择。';
    } else {
      for (const [i, f] of list.files.entries()) {
        if (priorities.value[f.index] === old.files[i].priority) priorities.value[f.index] = f.priority;
        if (!f.available || f.progress < 1) delete marked.value[f.index];
      }
      data.value = list;
    }
  } catch (e) {
    if (token === version) error.value = String(e);
  }
}
async function apply() {
  const list = data.value;
  if (!list || blocked.value || !changes.value.length) return;
  const chosen = changes.value;
  const deleting = removing.value;
  const last =
    deleting &&
    chosen.some((f) => f.video) &&
    !list.files.some((f) => f.video && f.available && !marked.value[f.index]);
  if (
    deleting &&
    !window.confirm(
      '将永久删除以下 ' +
        chosen.length +
        ' 个本地文件，随后校验任务。硬链接可能仍占用空间。\n' +
        chosen
          .slice(0, 6)
          .map((f) => f.name)
          .join('\n') +
        (chosen.length > 6 ? '\n…' : '') +
        (last ? '\n这是最后可播放的视频。若要一并清理任务，请取消并使用任务删除菜单。' : ''),
    )
  )
    return;
  const files = chosen.map(({ index, name, size }) => ({
    index,
    name,
    size,
    priority: deleting ? undefined : priorities.value[index],
  }));
  busy.value = true;
  version++;
  error.value = '';
  notice.value = '';
  try {
    if (deleting) await props.beforeRemove?.(files.map((f) => f.index));
    const result = await api.updateQBFiles(props.hash, deleting ? 'delete' : 'priority', files);
    reset(result);
    notice.value = deleting ? '文件已删除，已提交校验。' : '下载选择已保存。原先暂停的任务仍然暂停。';
  } catch (e) {
    error.value = e instanceof Error ? e.message : String(e);
  } finally {
    busy.value = false;
    emit('changed');
    void load();
  }
}
onMounted(() => {
  void load();
  timer = window.setInterval(load, 5000);
  document.addEventListener('visibilitychange', load);
});
onBeforeUnmount(() => {
  version++;
  window.clearInterval(timer);
  document.removeEventListener('visibilitychange', load);
});
</script>
<template>
  <NModal
    :show="true"
    preset="card"
    title="管理种子文件"
    style="width: min(740px, 94vw)"
    :closable="!busy"
    :mask-closable="!busy"
    :close-on-esc="!busy"
    @update:show="(v) => !v && !busy && emit('close')"
  >
    <NSpace vertical :size="12">
      <NAlert v-if="error" type="error" closable @close="error = ''">{{ error }}</NAlert>
      <NAlert v-if="notice" type="info">{{ notice }}</NAlert>
      <template v-if="data">
        <div class="text-break">{{ data.name }} · {{ data.state }}</div>
        <NRadioGroup v-model:value="removing" :disabled="busy" size="small">
          <NRadioButton :value="false">下载选择</NRadioButton>
          <NRadioButton :value="true">删除本地文件</NRadioButton>
        </NRadioGroup>
        <template v-if="removing">
          <NAlert type="warning"
            >仅可删除已完成的本地文件。操作会短暂停止任务，取消目标文件的下载并重新校验。删除选择与下载勾选相互独立。</NAlert
          >
          <QBFilePicker v-model="marked" :files="data.files" removing :disabled="blocked" />
        </template>
        <QBFilePicker v-else v-model="priorities" :files="data.files" :disabled="blocked" />
        <small v-if="!removing">取消下载不会主动删除本地文件。至少保留一个下载项。</small>
      </template>
      <span v-else-if="!error">正在读取 qB 文件清单…</span>
    </NSpace>
    <template #footer>
      <NSpace justify="end">
        <NButton :disabled="busy" @click="emit('close')">关闭</NButton>
        <NButton
          :type="removing ? 'error' : 'primary'"
          :disabled="blocked || !changes.length || (!removing && empty)"
          :loading="busy"
          @click="apply"
          >{{ removing ? '删除选中文件' : '应用下载选择' }} ({{ changes.length }})</NButton
        >
      </NSpace>
    </template>
  </NModal>
</template>
