<script setup lang="ts">
import { computed, ref, onMounted, onBeforeUnmount } from 'vue';
import { NAlert, NButton, NModal, NSpace, NRadioGroup, NRadioButton, NSpin } from 'naive-ui';
import { api } from '../api';
import type { QBFileList } from '../types';
import { formatQBStateLabel } from '../utils/labels';
import QBFilePicker from './QBFilePicker.vue';

const props = defineProps<{ hash: string; beforeRemove?: (ids: number[]) => Promise<void> }>();
const emit = defineEmits<{ close: []; changed: [] }>();
const data = ref<QBFileList>();
const priorities = ref<Record<number, number>>({});
const marked = ref<Record<number, number>>({});
const removing = ref(false);
const busy = ref(false);
const confirming = ref(false);
const error = ref('');
const notice = ref('');
let timer: number | undefined;
let version = 0;
const locked = computed(() => /^(checking|moving)/i.test(data.value?.state ?? ''));
const blocked = computed(() => busy.value || locked.value);
const changes = computed(
  () =>
    data.value?.files.filter((f) =>
      removing.value ? marked.value[f.index] : priorities.value[f.index] !== f.priority,
    ) ?? [],
);
const empty = computed(() => !data.value?.files.some((f) => priorities.value[f.index]));
const deletingLastVideo = computed(
  () =>
    changes.value.some((f) => f.video) &&
    !data.value?.files.some((f) => f.video && f.available && !marked.value[f.index]),
);
function reset(list: QBFileList) {
  data.value = list;
  priorities.value = Object.fromEntries(list.files.map((f) => [f.index, f.priority]));
  marked.value = {};
}
async function load() {
  if (busy.value || confirming.value || document.hidden) return;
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
    if (token === version) error.value = e instanceof Error ? e.message : '读取 qB 文件清单失败';
  }
}
function submit() {
  if (blocked.value || !changes.value.length) return;
  if (removing.value) {
    // 确认期间暂停清单刷新，避免待删除的文件发生变化。
    version++;
    confirming.value = true;
  } else if (!empty.value) {
    void apply();
  }
}
async function apply() {
  if (!data.value || blocked.value || !changes.value.length) return;
  const deleting = removing.value;
  if (deleting && !confirming.value) return;
  confirming.value = false;
  const files = changes.value.map(({ index, name, size }) => ({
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
    error.value = e instanceof Error ? e.message : deleting ? '删除本地文件失败' : '保存下载选择失败';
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
    :closable="!busy && !confirming"
    :mask-closable="!busy && !confirming"
    :close-on-esc="!busy && !confirming"
    @update:show="(v) => !v && !busy && !confirming && emit('close')"
  >
    <NSpace vertical :size="12">
      <NAlert v-if="error" type="error" closable @close="error = ''">{{ error }}</NAlert>
      <NAlert v-if="notice" type="info" closable @close="notice = ''">{{ notice }}</NAlert>
      <template v-if="data">
        <div class="text-break">{{ data.name }} · {{ formatQBStateLabel(data.state) }}</div>
        <NAlert v-if="locked" type="info" :bordered="false">
          任务{{ formatQBStateLabel(data.state) }}，暂时无法修改文件。
        </NAlert>
        <NRadioGroup v-model:value="removing" :disabled="busy" size="small">
          <NRadioButton :value="false">下载选择</NRadioButton>
          <NRadioButton :value="true">删除本地文件</NRadioButton>
        </NRadioGroup>
        <template v-if="removing">
          <NAlert type="warning" :bordered="false">仅可删除已完成的本地文件，删除后将取消其下载并重新校验任务。</NAlert>
          <QBFilePicker v-model="marked" :files="data.files" removing :disabled="blocked" />
        </template>
        <QBFilePicker v-else v-model="priorities" :files="data.files" :disabled="blocked" />
        <small v-if="!removing" class="muted" role="status">{{
          empty ? '请至少保留一个下载项' : '取消下载不会删除本地文件。'
        }}</small>
      </template>
      <NSpace v-else-if="!error" align="center" justify="center"><NSpin size="small" /> 正在读取 qB 文件清单…</NSpace>
    </NSpace>
    <template #footer>
      <NSpace justify="end">
        <NButton :disabled="busy" @click="emit('close')">关闭</NButton>
        <NButton
          :type="removing ? 'error' : 'primary'"
          :disabled="blocked || !changes.length || (!removing && empty)"
          :loading="busy"
          @click="submit"
          >{{ removing ? '删除选中文件' : '应用下载选择' }} ({{ changes.length }})</NButton
        >
      </NSpace>
    </template>
  </NModal>
  <NModal
    v-model:show="confirming"
    preset="dialog"
    type="error"
    :title="`永久删除 ${changes.length} 个本地文件？`"
    negative-text="取消"
    positive-text="永久删除"
    :positive-button-props="{ type: 'error', disabled: blocked || !changes.length }"
    :style="{ width: 'min(480px, calc(100vw - 28px))' }"
    @positive-click="apply"
  >
    <p>将短暂停止任务，取消以下文件的下载并重新校验。删除无法撤销，硬链接可能仍占用空间。</p>
    <ul class="deletion-files text-break">
      <li v-for="file in changes" :key="file.index">{{ file.name }}</li>
    </ul>
    <NAlert v-if="deletingLastVideo" type="warning" :bordered="false">
      删除后将没有可播放的视频。若要一并清理任务，请取消并使用任务删除菜单。
    </NAlert>
  </NModal>
</template>

<style scoped>
.deletion-files {
  max-height: 32vh;
  overflow: auto;
  padding-left: 20px;
}
</style>
