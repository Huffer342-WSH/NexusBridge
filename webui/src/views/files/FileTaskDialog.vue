<script setup lang="ts">
import { FolderOpen } from '@lucide/vue';
import { computed, h, ref, watch } from 'vue';
import {
  NAlert,
  NButton,
  NCard,
  NIcon,
  NInput,
  NModal,
  NRadioButton,
  NRadioGroup,
  NSelect,
  NSpace,
  NSwitch,
} from 'naive-ui';
import { api } from '../../api';
import type { FileEntry, FileQBTask, QBCategory } from '../../types';
import FilePickerDialog from '../../components/FilePickerDialog.vue';
import { formatQBStateLabel } from '../../utils/labels';
import HelpHint from '../../components/HelpHint.vue';
import QBDeleteButton from '../../components/QBDeleteButton.vue';

const props = defineProps<{ ready: boolean; entries: FileEntry[]; refresh: () => Promise<boolean> }>();
const emit = defineEmits<{ message: [value: string] }>();

const managedEntry = ref<FileEntry | null>(null);
const taskDialogOpen = ref(false);
const manageTarget = ref<FileQBTask | null>(null);
const manageMode = ref<'category' | 'location'>('category');
const manageValue = ref('');
const manageBusy = ref(false);
const manageError = ref('');
const createdCategory = ref('');
const manageCategories = ref<QBCategory[]>([]);
const manageLoading = ref(false);
const manageReady = ref(false);
const defaultQBPath = ref('');
const newCategory = ref(false);
const newCategoryName = ref('');
const newCategoryPath = ref('');
const inheritCategoryPath = ref(true);
const directoryPickerOpen = ref(false);
const directoryPickerTarget = ref<'location' | 'category'>('location');
const directoryPickerStart = ref('');

function browseTaskDirectory(target: 'location' | 'category') {
  directoryPickerTarget.value = target;
  directoryPickerStart.value = target === 'location' ? manageValue.value : newCategoryPath.value;
  if (!directoryPickerStart.value) directoryPickerStart.value = manageTarget.value?.save_path || '';
  directoryPickerOpen.value = true;
}

function selectTaskDirectory(path: string) {
  if (directoryPickerTarget.value === 'location') manageValue.value = path;
  else {
    newCategoryPath.value = path;
    inheritCategoryPath.value = false;
  }
  directoryPickerOpen.value = false;
}
function resolvedCategoryPath(name: string, explicit?: string): string {
  const base = defaultQBPath.value;
  const join = (root: string, part: string) => {
    if (!root) return '';
    const windows = root.includes('\\') || /^[A-Za-z]:/.test(root);
    return root.replace(/[\\/]+$/, '') + (windows ? '\\' : '/') + part.replace(/[\\/]/g, windows ? '\\' : '/');
  };
  if (!name) return base;
  const configured = explicit ?? manageCategories.value.find((c) => c.name === name)?.save_path ?? '';
  if (configured) return /^(?:[A-Za-z]:[\\/]|[\\/])/.test(configured) ? configured : join(base, configured);
  const split = name.lastIndexOf('/');
  const parent = split < 0 ? '' : name.slice(0, split);
  return join(resolvedCategoryPath(parent), name.slice(split + 1));
}
const categoryChoices = computed(() => [
  { label: '无分类', value: '', inherited: true, path: defaultQBPath.value },
  ...manageCategories.value.map((c) => ({
    label: c.name,
    value: c.name,
    inherited: !c.save_path,
    path: resolvedCategoryPath(c.name),
  })),
]);
function renderCategoryLabel(option: { label?: string | number; path?: string; inherited?: boolean }) {
  return h('div', [
    h('div', String(option.label ?? '')),
    h(
      'div',
      { style: { fontSize: '12px', color: option.inherited ? '#9ca3af' : '#667085', overflowWrap: 'anywhere' } },
      `${option.path || '路径暂不可用'}${option.inherited ? '（默认 / 继承）' : ''}`,
    ),
  ]);
}
const categoryPreview = computed(() =>
  newCategory.value
    ? resolvedCategoryPath(newCategoryName.value.trim(), inheritCategoryPath.value ? '' : newCategoryPath.value.trim())
    : resolvedCategoryPath(manageValue.value),
);
const managementInvalid = computed(() =>
  manageMode.value === 'category'
    ? !manageReady.value ||
      (newCategory.value &&
        (!newCategoryName.value.trim() ||
          manageCategories.value.some((c) => c.name === newCategoryName.value.trim()) ||
          (!inheritCategoryPath.value && !newCategoryPath.value.trim())))
    : !manageValue.value.trim(),
);

async function editTask(task: FileQBTask, mode: 'category' | 'location') {
  if (!props.ready || manageBusy.value) return;
  manageTarget.value = task;
  manageMode.value = mode;
  manageValue.value = mode === 'category' ? task.category || '' : task.save_path || '';
  manageError.value = '';
  createdCategory.value = '';
  manageCategories.value = [];
  manageReady.value = false;
  defaultQBPath.value = '';
  newCategory.value = false;
  newCategoryName.value = '';
  newCategoryPath.value = '';
  inheritCategoryPath.value = true;
  if (mode === 'category') {
    manageLoading.value = true;
    try {
      const result = await api.getQBCategories(true);
      if (result.stale) throw new Error('分类刷新失败，请稍后重试');
      manageCategories.value = result.items;
      defaultQBPath.value = result.default_save_path || '';
      manageReady.value = true;
    } catch (error) {
      manageError.value = error instanceof Error ? error.message : '分类加载失败';
    } finally {
      manageLoading.value = false;
    }
  }
}
async function saveTaskManagement() {
  if (!props.ready || !manageTarget.value || manageBusy.value || manageLoading.value || managementInvalid.value) return;
  manageBusy.value = true;
  manageError.value = '';
  createdCategory.value = '';
  try {
    if (manageMode.value === 'category' && newCategory.value) {
      const name = newCategoryName.value.trim();
      await api.createQBCategory(name, inheritCategoryPath.value ? '' : newCategoryPath.value.trim());
      manageValue.value = name;
      newCategory.value = false;
      manageCategories.value.push({
        name,
        save_path: inheritCategoryPath.value ? '' : newCategoryPath.value.trim(),
        path_segments: name.split('/'),
      });
      createdCategory.value = name;
    }
    if (!props.ready || !manageTarget.value) return;
    await api.manageQBTorrent(manageTarget.value.hash, { [manageMode.value]: manageValue.value });
    manageTarget.value = null;
    taskDialogOpen.value = false;
    emit('message', '已提交给 qB。文件可能仍在移动，请刷新查看实际路径和状态。');
    await props.refresh();
  } catch (error) {
    manageError.value = error instanceof Error ? error.message : '操作失败';
  } finally {
    manageBusy.value = false;
  }
}

const deleteTask = ref<FileQBTask | null>(null);
const deletingTask = ref(false);
const taskBusy = computed(() => deletingTask.value || manageBusy.value);
const deleteTaskError = ref('');

watch(
  () => [props.ready, props.entries] as const,
  ([ready, entries]) => {
    const previous = managedEntry.value;
    if (!taskDialogOpen.value || !previous || !ready) return;
    const current = entries.find((entry) => entry.path === previous.path);
    if (!current || previous.qb_tasks.some((task) => !current.qb_tasks.some((next) => next.hash === task.hash))) {
      directoryPickerOpen.value = false;
      manageTarget.value = null;
      taskDialogOpen.value = false;
      managedEntry.value = null;
      emit('message', '该路径的 qB 任务归属已变化，请重新选择任务。');
      return;
    }
    managedEntry.value = current;
  },
);

function openTaskManager(entry: FileEntry) {
  if (!props.ready) return;
  deleteTask.value = null;
  deleteTaskError.value = '';
  managedEntry.value = entry;
  taskDialogOpen.value = true;
}

async function deleteManagedTask(task: FileQBTask, deleteFiles: boolean) {
  if (!props.ready || deletingTask.value) return;
  deleteTask.value = task;
  deletingTask.value = true;
  deleteTaskError.value = '';
  try {
    await api.deleteQBTorrent(task.hash, deleteFiles);
    // 等待删除期间可能已经重开了任务弹窗。
    if (deleteTask.value) taskDialogOpen.value = false;
    deleteTask.value = null;
    emit('message', deleteFiles ? '已请求 qB 删除整个任务及其下载文件' : '已删除 qB 任务，保留下载文件');
    await props.refresh();
  } catch (error) {
    if (deleteTask.value) deleteTaskError.value = error instanceof Error ? error.message : '删除任务失败';
  } finally {
    deletingTask.value = false;
  }
}

defineExpose({ open: openTaskManager });
</script>

<template>
  <NModal
    v-model:show="taskDialogOpen"
    preset="card"
    title="关联 qB 任务"
    :closable="!taskBusy"
    :mask-closable="!taskBusy"
    :close-on-esc="!taskBusy"
    class="recovery-modal"
    style="width: min(720px, calc(100vw - 32px))"
  >
    <div class="task-info">
      <span
        >当前路径：{{ managedEntry?.path }}
        <HelpHint label="任务关联与操作范围说明"
          >目录会列出其下关联的所有 qB 任务。移动或删除会影响整个任务，请先核对内容路径和 Hash。</HelpHint
        >
      </span>
      <span class="muted">移动或删除会影响整个任务，可能涉及多集视频。</span>
    </div>
    <NAlert v-if="!ready" type="warning">暂时无法确认任务归属，请等待同步完成或关闭后刷新。</NAlert>
    <NSpace v-else vertical class="task-list">
      <NCard v-for="task in managedEntry?.qb_tasks" :key="task.hash" size="small">
        <div class="task-info">
          <strong>{{ task.name }}</strong>
          <span>{{ task.category || '无分类' }} · {{ formatQBStateLabel(task.state) }}</span>
          <span class="muted">内容路径：{{ task.content_path }}</span>
          <span v-if="task.save_path && task.save_path !== task.content_path" class="muted"
            >保存路径：{{ task.save_path }}</span
          >
          <span class="muted">Hash：{{ task.hash }}</span>
        </div>
        <NSpace style="margin-bottom: 12px">
          <NButton :disabled="taskBusy" @click="editTask(task, 'location')">移动任务目录</NButton>
          <NButton :disabled="taskBusy" @click="editTask(task, 'category')">设置分类并移动</NButton>
        </NSpace>
        <QBDeleteButton
          :target-hash="task.hash"
          :loading="deletingTask"
          :error="deleteTask?.hash === task.hash ? deleteTaskError : undefined"
          @confirm="(deleteFiles) => deleteManagedTask(task, deleteFiles)"
        />
      </NCard>
    </NSpace>
  </NModal>

  <NModal
    :show="!!manageTarget"
    preset="card"
    :title="manageMode === 'category' ? '设置分类并移动' : '移动任务目录'"
    class="recovery-modal"
    style="width: min(720px, calc(100vw - 32px))"
    :closable="!manageBusy"
    :mask-closable="!manageBusy"
    :close-on-esc="!manageBusy"
    @update:show="
      (show) => {
        if (!show && !manageBusy) manageTarget = null;
      }
    "
  >
    <div class="task-info">
      <strong>{{ manageTarget?.name }}</strong>
      <span class="muted">当前保存目录：{{ manageTarget?.save_path }}</span>
      <span class="muted">
        {{
          manageMode === 'category'
            ? 'qB 将启用自动管理，按分类路径移动整个任务。'
            : 'qB 将切换为手动管理，移动整个任务到指定目录。'
        }}
      </span>
    </div>
    <NSpace v-if="manageMode === 'category'" vertical>
      <NRadioGroup v-model:value="newCategory" :disabled="manageBusy || manageLoading">
        <NRadioButton :value="false">已有分类</NRadioButton><NRadioButton :value="true">新建分类</NRadioButton>
      </NRadioGroup>
      <NSelect
        v-if="!newCategory"
        v-model:value="manageValue"
        aria-label="已有分类"
        filterable
        :loading="manageLoading"
        :disabled="manageBusy || manageLoading"
        :options="categoryChoices"
        :render-label="renderCategoryLabel"
      />
      <template v-else>
        <NInput v-model:value="newCategoryName" :disabled="manageBusy" placeholder="分类名称，例如 影视/动画" />
        <NSpace align="center"
          ><NSwitch v-model:value="inheritCategoryPath" :disabled="manageBusy" />继承默认保存目录</NSpace
        >
        <div v-if="!inheritCategoryPath" class="path-field">
          <NInput
            v-model:value="newCategoryPath"
            :disabled="manageBusy"
            placeholder="保存目录（绝对路径或相对 qB 默认目录）"
          />
          <NButton :disabled="manageBusy" @click="browseTaskDirectory('category')">
            <template #icon><NIcon :component="FolderOpen" /></template>浏览目录
          </NButton>
        </div>
        <NAlert v-if="manageCategories.some((c) => c.name === newCategoryName.trim())" type="warning"
          >分类已存在，请选择已有分类。</NAlert
        >
      </template>
      <p
        :style="{
          color: (newCategory ? inheritCategoryPath : !manageCategories.find((c) => c.name === manageValue)?.save_path)
            ? '#9ca3af'
            : 'inherit',
          overflowWrap: 'anywhere',
        }"
      >
        保存目录预览：{{ categoryPreview || '暂无法获取默认目录，最终路径由 qB 决定' }}
      </p>
      <span class="muted">继承时在父目录下追加分类名，手填的相对路径以 qB 默认目录为准。</span>
    </NSpace>
    <NSpace v-else vertical>
      <div class="path-field">
        <NInput v-model:value="manageValue" :disabled="manageBusy" placeholder="qB 保存目录的绝对路径" />
        <NButton :disabled="manageBusy" @click="browseTaskDirectory('location')">
          <template #icon><NIcon :component="FolderOpen" /></template>浏览目录
        </NButton>
      </div>
      <span class="muted">只能浏览 NexusBridge 所在机器的目录，远程 qB 请手动填写保存路径。</span>
    </NSpace>
    <NAlert v-if="createdCategory && manageError" type="info" :bordered="false">
      分类已创建（{{ createdCategory }}），可从“已有分类”中选择后重试。
    </NAlert>
    <NAlert v-if="manageError" type="error" :bordered="false">{{ manageError }}</NAlert>
    <template #footer
      ><NSpace justify="end">
        <NButton :disabled="manageBusy" @click="manageTarget = null">取消</NButton>
        <NButton
          type="primary"
          :loading="manageBusy"
          :disabled="!ready || manageBusy || manageLoading || managementInvalid"
          @click="saveTaskManagement"
          >{{ newCategory && manageMode === 'category' ? '创建分类并应用' : '提交移动' }}</NButton
        >
      </NSpace></template
    >
  </NModal>
  <FilePickerDialog
    v-model:show="directoryPickerOpen"
    mode="directory"
    title="选择目标保存目录"
    :initial-path="directoryPickerStart"
    @select="selectTaskDirectory"
  />
</template>

<style scoped>
.task-info,
.path-field {
  display: grid;
  gap: 8px;
}
.task-info {
  margin-bottom: 12px;
  overflow-wrap: anywhere;
}
.task-info strong {
  font-size: 16px;
}
.path-field {
  grid-template-columns: minmax(0, 1fr) auto;
  align-items: center;
}
.task-list {
  max-height: min(62vh, 520px);
  overflow-y: auto;
  overscroll-behavior: contain;
}
</style>
