<!-- 媒体库视图管理集合与剧集型节点组成的目录树。 -->
<script setup lang="ts">
import {
  ChevronDown,
  ChevronRight,
  Edit3,
  Film,
  FolderOpen,
  FolderTree,
  Plus,
  RefreshCw,
  Trash2,
  X,
} from '@lucide/vue';
import { computed, onBeforeUnmount, onMounted, ref, watch } from 'vue';
import {
  NAlert,
  NButton,
  NCard,
  NEmpty,
  NForm,
  NFormItem,
  NIcon,
  NInput,
  NPopconfirm,
  NTooltip,
  NSelect,
  NSpace,
  NSpin,
} from 'naive-ui';
import { useRouter } from 'vue-router';
import { api } from '../../api';
import type {
  MediaLibraryDetail,
  MediaLibraryKind,
  MediaLibrarySaveRequest,
  MediaLibrarySettingsOverride,
  MediaLibrarySummary,
} from '../../types';
import FilePickerDialog from '../../components/FilePickerDialog.vue';
import ResizableModal from '../../components/ResizableModal.vue';

type SettingChoice = 'inherit' | 'enabled' | 'disabled';
type LibraryRow = MediaLibrarySummary & { depth: number };

type LibraryDraft = Omit<MediaLibrarySaveRequest, 'parent_id'> & { parent_id: string | null };
const props = defineProps<{
  editor?: { mode: 'edit' | 'child'; item: MediaLibrarySummary; libraries: MediaLibrarySummary[] };
}>();
const emit = defineEmits<{
  message: [text: string, type?: 'success' | 'warning' | 'error'];
  saved: [item: MediaLibraryDetail];
  close: [];
}>();
const router = useRouter();
const items = ref<MediaLibrarySummary[]>([]);
const loading = ref(true);
const error = ref('');
const action = ref('');
const editorOpen = ref(false);
let editorSession = 0;
onBeforeUnmount(() => editorSession++);
const editorLoading = ref(false);
const editorError = ref('');
const editingID = ref('');
const editingKind = ref<MediaLibraryKind>('collection');
const pickerOpen = ref(false);
const pickerIndex = ref(0);
const draft = ref<LibraryDraft>(emptyDraft());
const episodeSetting = ref<SettingChoice>('inherit');
const expansionKey = 'nexusbridge.libraries.expanded';
function readExpanded() {
  try {
    const saved = JSON.parse(sessionStorage.getItem(expansionKey) ?? '[]');
    if (Array.isArray(saved)) return new Set<string>(saved.filter((id) => typeof id === 'string'));
  } catch {
    // 会话存储不可用时，仅在页面内保留展开状态。
  }
  return new Set<string>();
}
const expandedIDs = ref(readExpanded());
watch(expandedIDs, (ids) => {
  try {
    sessionStorage.setItem(expansionKey, JSON.stringify([...ids]));
  } catch {
    // 存储受限不影响操作。
  }
});

const kindOptions = [
  { label: '普通媒体库', value: 'collection' },
  { label: '剧集', value: 'series' },
];
const settingOptions = [
  { label: '继承父媒体库', value: 'inherit' },
  { label: '启用', value: 'enabled' },
  { label: '关闭', value: 'disabled' },
];
const parentOptions = computed(() => {
  const excluded = descendantIDs(editingID.value);
  if (editingID.value) excluded.add(editingID.value);
  return items.value
    .filter((item) => item.kind !== 'series' && !excluded.has(item.id))
    .map((item) => ({ label: item.name, value: item.id }));
});
const rows = computed<LibraryRow[]>(() => {
  const expanded = expandedIDs.value;
  const children = new Map<string, MediaLibrarySummary[]>();
  const known = new Set(items.value.map((item) => item.id));
  for (const item of items.value) {
    const parent = item.parent_id && known.has(item.parent_id) ? item.parent_id : '';
    children.set(parent, [...(children.get(parent) ?? []), item]);
  }
  for (const group of children.values()) {
    group.sort((left, right) => left.name.localeCompare(right.name, undefined, { sensitivity: 'base' }));
  }
  const result: LibraryRow[] = [];
  const append = (parentID: string, depth: number) => {
    for (const item of children.get(parentID) ?? []) {
      result.push({ ...item, depth });
      if (expanded.has(item.id)) append(item.id, depth + 1);
    }
  };
  append('', 0);
  return result;
});

function emptyDraft(): LibraryDraft {
  return { name: '', kind: 'collection', parent_id: null, directories: [''], settings: {} };
}

function descendantIDs(parentID: string) {
  const result = new Set<string>();
  if (!parentID) return result;
  const pending = [parentID];
  while (pending.length) {
    const current = pending.pop();
    for (const item of items.value) {
      if (!current || item.parent_id !== current || result.has(item.id)) continue;
      result.add(item.id);
      pending.push(item.id);
    }
  }
  return result;
}

function settingChoice(value?: boolean): SettingChoice {
  if (value === undefined) return 'inherit';
  return value ? 'enabled' : 'disabled';
}

function settingValue(value: SettingChoice): boolean | undefined {
  if (value === 'inherit') return undefined;
  return value === 'enabled';
}

async function loadLibraries() {
  loading.value = true;
  error.value = '';
  try {
    items.value = await api.getMediaLibraries();
  } catch (reason) {
    error.value = reason instanceof Error ? reason.message : '媒体库加载失败';
  } finally {
    loading.value = false;
  }
}

function replaceSummary(detail: MediaLibraryDetail) {
  const index = items.value.findIndex((item) => item.id === detail.id);
  if (index >= 0) items.value[index] = detail;
  else items.value = [...items.value, detail];
}

function openCreate(kind: MediaLibraryKind = 'collection', parentID = '') {
  if (editorLoading.value) return;
  editorSession++;
  editingID.value = '';
  editingKind.value = kind;
  draft.value = { ...emptyDraft(), kind, parent_id: parentID || null };
  episodeSetting.value = 'inherit';
  editorError.value = '';
  editorOpen.value = true;
}

function openEdit(item: MediaLibrarySummary) {
  if (editorLoading.value) return;
  editorSession++;
  editingID.value = item.id;
  editingKind.value = item.kind;
  draft.value = {
    name: item.name,
    kind: item.kind,
    parent_id: item.parent_id || null,
    directories: item.directories.map((directory) => directory.path),
    settings: { ...item.settings },
  };
  episodeSetting.value = settingChoice(item.settings.episode_number_detection);
  editorError.value = '';
  editorOpen.value = true;
}

function addDirectory() {
  draft.value.directories.push('');
}

function removeDirectory(index: number) {
  if (draft.value.directories.length > 1) draft.value.directories.splice(index, 1);
}

function browseDirectory(index: number) {
  pickerIndex.value = index;
  pickerOpen.value = true;
}

function selectDirectory(path: string) {
  draft.value.directories[pickerIndex.value] = path;
}

async function saveLibrary() {
  if (editorLoading.value) return;
  const session = editorSession;
  editorLoading.value = true;
  editorError.value = '';
  const settings: MediaLibrarySettingsOverride = { ...draft.value.settings };
  const episode = settingValue(episodeSetting.value);
  if (episode === undefined) delete settings.episode_number_detection;
  else settings.episode_number_detection = episode;
  const payload: MediaLibrarySaveRequest = {
    name: draft.value.name.trim(),
    kind: editingID.value ? editingKind.value : draft.value.kind,
    parent_id: draft.value.parent_id ?? '',
    directories: draft.value.directories.map((path) => path.trim()),
    settings,
  };
  try {
    const saved = editingID.value
      ? await api.updateMediaLibrary(editingID.value, payload)
      : await api.createMediaLibrary(payload);
    if (session !== editorSession) return;
    replaceSummary(saved);
    const expanded = new Set(expandedIDs.value);
    const parents = new Map(items.value.map((item) => [item.id, item.parent_id]));
    let parent = saved.parent_id;
    while (parent && parents.has(parent)) {
      expanded.add(parent);
      const next = parents.get(parent);
      parents.delete(parent);
      parent = next;
    }
    expandedIDs.value = expanded;
    emit('saved', saved);
    editorOpen.value = false;
    pickerOpen.value = false;
  } catch (reason) {
    if (session !== editorSession) return;
    editorError.value = reason instanceof Error ? reason.message : '媒体库保存失败';
  } finally {
    if (session === editorSession) editorLoading.value = false;
  }
}

async function scanLibrary(item: MediaLibrarySummary) {
  if (action.value) return;
  action.value = `scan:${item.id}`;
  error.value = '';
  try {
    const scanned = await api.scanMediaLibrary(item.id);
    replaceSummary(scanned);
    const partial = scanned.scan_errors.length > 0;
    emit(
      'message',
      `${scanned.name} 扫描完成，${scanned.available_video_count} / ${scanned.video_count} 个媒体可用${partial ? '，部分目录无法读取' : ''}`,
      partial ? 'warning' : 'success',
    );
  } catch (reason) {
    emit('message', reason instanceof Error ? reason.message : '媒体库扫描失败', 'error');
  } finally {
    action.value = '';
  }
}

async function deleteLibrary(item: MediaLibrarySummary) {
  if (action.value || childCount(item)) return;
  action.value = `delete:${item.id}`;
  error.value = '';
  try {
    await api.deleteMediaLibrary(item.id);
    items.value = items.value.filter((candidate) => candidate.id !== item.id);
    const next = new Set(expandedIDs.value);
    next.delete(item.id);
    expandedIDs.value = next;
  } catch (reason) {
    error.value = reason instanceof Error ? reason.message : '媒体库删除失败';
  } finally {
    action.value = '';
  }
}

async function openLibrary(item: MediaLibrarySummary) {
  if (item.kind === 'series') {
    await router.push({ name: 'playback-series', params: { series_id: item.id } });
    return;
  }
  await router.push({ name: 'library-detail', params: { library_id: item.id } });
}

function parentName(item: MediaLibrarySummary) {
  return items.value.find((candidate) => candidate.id === item.parent_id)?.name ?? '';
}

function childCount(item: MediaLibrarySummary) {
  return items.value.filter((candidate) => candidate.parent_id === item.id).length;
}

function isExpanded(item: MediaLibrarySummary) {
  return expandedIDs.value.has(item.id);
}

function toggleExpanded(item: MediaLibrarySummary) {
  const next = new Set(expandedIDs.value);
  if (next.has(item.id)) next.delete(item.id);
  else next.add(item.id);
  expandedIDs.value = next;
}

onMounted(() => {
  if (!props.editor) return loadLibraries();
  items.value = [...props.editor.libraries];
  if (props.editor.mode === 'edit') openEdit(props.editor.item);
  else openCreate('collection', props.editor.item.id);
});
</script>

<template>
  <section v-if="!editor" class="library-view">
    <div class="library-heading">
      <NSpace>
        <NButton secondary :loading="loading" @click="loadLibraries">
          <template #icon><NIcon :component="RefreshCw" /></template>
          刷新
        </NButton>
        <NButton type="primary" @click="openCreate()">
          <template #icon><NIcon :component="Plus" /></template>
          新增媒体库
        </NButton>
      </NSpace>
    </div>

    <NAlert v-if="error" type="error" :bordered="false">{{ error }}</NAlert>

    <NSpin :show="loading">
      <NEmpty v-if="!loading && !items.length" description="还没有媒体库，请先添加一个目录集合或剧集" />
      <NCard v-else class="library-tree" :bordered="false">
        <div v-for="item in rows" :key="item.id" class="library-row" :style="{ '--library-depth': item.depth }">
          <div class="library-row-main">
            <div class="library-identity">
              <button
                v-if="childCount(item)"
                class="library-expander"
                type="button"
                :aria-label="isExpanded(item) ? `收起 ${item.name}` : `展开 ${item.name}`"
                :aria-expanded="isExpanded(item)"
                @click="toggleExpanded(item)"
              >
                <NIcon :component="isExpanded(item) ? ChevronDown : ChevronRight" size="18" />
              </button>
              <span v-else class="library-expander-spacer" />
              <button class="library-title" type="button" @click="openLibrary(item)">
                <NIcon :component="item.kind === 'series' ? Film : FolderTree" size="22" />
                <strong>{{ item.name }}</strong>
                <small>
                  {{ item.available_video_count }} / {{ item.video_count }} 个媒体可用 · {{ childCount(item) }} 个下级
                  <template v-if="parentName(item)"> · 属于 {{ parentName(item) }}</template>
                </small>
              </button>
            </div>
            <div class="library-row-actions">
              <NButton v-if="item.kind !== 'series'" size="small" secondary @click="openCreate('collection', item.id)">
                新增下级
              </NButton>
              <NButton size="small" secondary @click="openEdit(item)">
                <template #icon><NIcon :component="Edit3" /></template>
                编辑
              </NButton>
              <NButton
                size="small"
                secondary
                :loading="action === `scan:${item.id}`"
                :disabled="Boolean(action)"
                @click="scanLibrary(item)"
              >
                <template #icon><NIcon :component="RefreshCw" /></template>
                重新扫描
              </NButton>
              <NTooltip v-if="childCount(item)">
                <template #trigger>
                  <span tabindex="0" aria-label="请先删除下级媒体库">
                    <NButton size="small" type="error" secondary disabled style="pointer-events: none">
                      <template #icon><NIcon :component="Trash2" /></template>删除
                    </NButton>
                  </span>
                </template>
                请先删除下级媒体库
              </NTooltip>
              <NPopconfirm v-else positive-text="仅删除配置" negative-text="取消" @positive-click="deleteLibrary(item)">
                <template #trigger>
                  <NButton size="small" type="error" secondary :disabled="Boolean(action)">
                    <template #icon><NIcon :component="Trash2" /></template>
                    删除
                  </NButton>
                </template>
                仅删除该媒体库配置，不会删除本地目录和媒体文件。
              </NPopconfirm>
            </div>
          </div>
          <div class="library-row-details">
            <span v-for="directory in item.directories" :key="directory.path" :title="directory.path">
              <NIcon :component="FolderOpen" size="15" /><span>{{ directory.path }}</span>
            </span>
          </div>
        </div>
      </NCard>
    </NSpin>
  </section>

  <ResizableModal
    v-model:show="editorOpen"
    :mask-closable="!editorLoading"
    :close-on-esc="!editorLoading"
    :closable="!editorLoading"
    @after-leave="emit('close')"
    :title="editingID ? '编辑媒体库' : '新增媒体库'"
    storage-key="nexusbridge:dialog-width:media-library-editor"
    :default-width="620"
    :min-width="500"
    :max-width="920"
  >
    <NAlert v-if="editorError" type="error" :bordered="false" class="library-editor-error">
      {{ editorError }}
    </NAlert>
    <NForm :disabled="editorLoading" @submit.prevent="saveLibrary">
      <NFormItem label="名称">
        <NInput v-model:value="draft.name" placeholder="例如：视频 / 彻夜之歌 第二季" />
      </NFormItem>
      <NFormItem label="用途">
        <NSelect v-model:value="draft.kind" :options="kindOptions" :disabled="editorLoading || Boolean(editingID)" />
      </NFormItem>
      <NFormItem label="父媒体库" feedback="剧集不能作为父媒体库。">
        <NSelect v-model:value="draft.parent_id" :options="parentOptions" clearable placeholder="不选择表示根媒体库" />
      </NFormItem>
      <NFormItem label="目录" :feedback="draft.parent_id ? '子目录必须位于父媒体库的目录内。' : undefined">
        <div class="library-directory-editor">
          <div v-for="(_, index) in draft.directories" :key="index" class="library-directory-field">
            <NInput v-model:value="draft.directories[index]" placeholder="本机绝对目录路径" />
            <div class="library-directory-actions">
              <NButton secondary @click="browseDirectory(index)">
                <template #icon><NIcon :component="FolderOpen" /></template>
                选择
              </NButton>
              <NButton
                v-if="draft.directories.length > 1"
                quaternary
                :aria-label="`删除第 ${index + 1} 个目录`"
                @click="removeDirectory(index)"
              >
                <template #icon><NIcon :component="X" /></template>
              </NButton>
            </div>
          </div>
          <NButton block secondary @click="addDirectory">
            <template #icon><NIcon :component="Plus" /></template>
            添加目录
          </NButton>
        </div>
      </NFormItem>
      <NFormItem label="集数识别">
        <NSelect v-model:value="episodeSetting" :options="settingOptions" />
      </NFormItem>
      <div class="library-editor-actions">
        <NButton :disabled="editorLoading" @click="editorOpen = false">取消</NButton>
        <NButton type="primary" attr-type="submit" :loading="editorLoading">保存</NButton>
      </div>
    </NForm>
  </ResizableModal>

  <FilePickerDialog
    v-model:show="pickerOpen"
    mode="directory"
    title="选择媒体库目录"
    :initial-path="draft.directories[pickerIndex] ?? ''"
    selectable
    @select="selectDirectory"
  />
</template>

<style scoped>
.library-view,
.library-directory-editor {
  display: grid;
  grid-template-columns: minmax(0, 1fr);
  gap: 14px;
}

.library-directory-editor {
  width: 100%;
}

.library-tree :deep(.n-card__content) {
  padding: 0 16px;
}
.library-heading,
.library-editor-actions,
.library-row-main,
.library-identity,
.library-row-actions {
  display: flex;
  align-items: center;
  gap: 8px;
}
.library-heading,
.library-editor-actions,
.library-row-actions {
  justify-content: flex-end;
  flex-wrap: wrap;
}
.library-row {
  --indent: calc(min(var(--library-depth), 8) * 28px);
  padding: 14px 0;
}
.library-row-main {
  flex-wrap: wrap;
  padding-left: var(--indent);
}
.library-identity {
  flex: 1 1 280px;
  min-width: 0;
}
.library-row-actions {
  margin-left: auto;
  max-width: 100%;
}
.library-row + .library-row {
  border-top: 1px solid #edf0f4;
}

.library-expander,
.library-expander-spacer {
  display: grid;
  width: 28px;
  height: 28px;
  flex: none;
  place-items: center;
}

.library-expander {
  border: 0;
  border-radius: 4px;
  padding: 0;
  color: #667085;
  background: transparent;
  cursor: pointer;
}

.library-expander:hover {
  background: #f2f4f7;
}

.library-title:hover,
.library-expander:hover {
  color: #1d4ed8;
}
.library-title:focus-visible,
.library-expander:focus-visible {
  outline: 2px solid #2563eb;
  outline-offset: 2px;
}
.library-title {
  display: grid;
  grid-template-columns: 22px minmax(0, 1fr);
  align-items: center;
  column-gap: 8px;
  overflow-wrap: anywhere;
  min-width: 0;
  flex: 1;
  border: 0;
  padding: 0;
  color: inherit;
  background: transparent;
  text-align: left;
  cursor: pointer;
}

.library-title > .n-icon {
  grid-row: span 2;
}
.library-title small,
.library-row-details {
  color: #667085;
}

.library-row-details {
  display: grid;
  gap: 5px;
  margin-top: 8px;
  padding-left: calc(var(--indent) + 66px);
  grid-template-columns: minmax(0, 1fr);
  font-size: 12px;
}

.library-row-details > span {
  display: flex;
  min-width: 0;
  align-items: center;
  gap: 6px;
}
.library-row-details span span {
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.library-directory-field {
  display: grid;
  grid-template-columns: minmax(0, 1fr) auto;
  gap: 8px;
}

.library-directory-field .n-input {
  min-width: 0;
  width: 100%;
}

.library-directory-actions {
  display: flex;
  justify-content: flex-end;
  gap: 8px;
}

.library-editor-error {
  margin-bottom: 12px;
}

@media (max-width: 720px) {
  .library-row {
    --indent: calc(min(var(--library-depth), 4) * 14px);
  }
  .library-row-main {
    padding-left: 0;
  }
  .library-identity {
    flex-basis: 100%;
    padding-left: var(--indent);
  }
  .library-row-details {
    padding-left: var(--indent);
  }
  .library-row-actions {
    margin-left: var(--indent);
    justify-content: flex-start;
  }
}
</style>
