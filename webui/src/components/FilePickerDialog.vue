<!-- 文件选择浏览器复用文件管理 API，并在浏览器本地记住上次使用的目录。 -->
<script setup lang="ts">
import { ChevronUp, File, Folder, RefreshCw, Search } from '@lucide/vue';
import { computed, ref, watch } from 'vue';
import { NAlert, NButton, NEmpty, NIcon, NInput, NSpin } from 'naive-ui';
import { api } from '../api';
import type { FileBrowseResult, FileEntry, FileFavorite } from '../types';
import FileFavoritesBar from '../views/files/FileFavoritesBar.vue';
import ResizableModal from './ResizableModal.vue';
import MediaThumbnail from './MediaThumbnail.vue';

type FilePickerMode = 'directory' | 'file';

const props = withDefaults(
  defineProps<{
    show: boolean;
    mode?: FilePickerMode;
    initialPath?: string;
    title?: string;
    selectable?: boolean;
  }>(),
  {
    mode: 'file',
    initialPath: '',
    title: '',
    selectable: true,
  },
);

const emit = defineEmits<{
  'update:show': [value: boolean];
  select: [path: string];
}>();

const lastPathStorageKey = 'nexusbridge:file-picker:last-path';
const browser = ref<FileBrowseResult>({
  path: '',
  is_root: true,
  qb_connected: false,
  entries: [],
});
const favorites = ref<FileFavorite[]>([]);
let browseSeq = 0;
let openSeq = 0;
const pathDraft = ref('');
const filter = ref('');
const entries = computed(() => {
  const keyword = filter.value.trim().toLowerCase();
  return keyword
    ? browser.value.entries.filter((entry) => entry.name.toLowerCase().includes(keyword))
    : browser.value.entries;
});
const selectedPath = ref('');
const browsing = ref(false);
const error = ref('');

const dialogTitle = computed(() => props.title || (props.mode === 'directory' ? '选择本机目录' : '选择本机文件'));
const selectedEntry = computed(() => entries.value.find((entry) => entry.path === selectedPath.value) ?? null);
const selectedValue = computed(() => {
  if (!props.selectable) return '';
  if (props.mode === 'directory') {
    return selectedEntry.value?.is_dir ? selectedEntry.value.path : browser.value.path;
  }
  return selectedEntry.value && !selectedEntry.value.is_dir ? selectedEntry.value.path : '';
});

function loadLastPath() {
  try {
    return localStorage.getItem(lastPathStorageKey)?.trim() ?? '';
  } catch {
    return '';
  }
}

function saveLastPath(path: string) {
  if (!path) return;
  try {
    localStorage.setItem(lastPathStorageKey, path);
  } catch {
    // 浏览器禁用存储时仍允许本次选择，不把界面偏好升级为功能错误。
  }
}

async function browse(path: string) {
  const seq = ++browseSeq;
  browsing.value = true;
  error.value = '';
  try {
    const result = await api.browseFiles(path.trim(), { include_qb: false });
    if (seq !== browseSeq) return;
    if (result.path !== browser.value.path) filter.value = '';
    browser.value = result;
    pathDraft.value = result.path;
    selectedPath.value = '';
    saveLastPath(result.path);
    return true;
  } catch (reason) {
    if (seq !== browseSeq) return;
    error.value = reason instanceof Error ? reason.message : '无法读取目录';
    return false;
  } finally {
    if (seq === browseSeq) browsing.value = false;
  }
}

async function loadFavorites(seq: number) {
  try {
    const result = await api.getFileFavorites();
    if (seq === openSeq) favorites.value = result.items;
  } catch {
    // 收藏不可用时仍可按路径选择。
  }
}

async function initialize() {
  filter.value = '';
  favorites.value = [];
  void loadFavorites(openSeq);
  browser.value = {
    path: '',
    is_root: true,
    qb_connected: false,
    entries: [],
  };
  selectedPath.value = '';
  error.value = '';
  const explicitPath = props.initialPath.trim();
  const startPath = explicitPath || loadLastPath();
  pathDraft.value = startPath;
  if (!startPath) {
    await browse('');
    return;
  }
  if ((await browse(startPath)) !== false) return;
  if (!explicitPath) {
    const rememberedError = error.value;
    if (await browse('')) {
      error.value = `上次使用的目录已无法读取：${rememberedError}`;
    }
  }
}

function selectEntry(entry: FileEntry, event: MouseEvent) {
  if (browsing.value || event.detail > 1) return;
  if (entry.is_dir && (props.mode === 'file' || !props.selectable)) {
    void browse(entry.path);
  } else if (props.selectable) {
    selectedPath.value = entry.is_dir && selectedPath.value === entry.path ? '' : entry.path;
  }
}

function activateEntry(entry: FileEntry) {
  if (browsing.value || !props.selectable) return;
  if (entry.is_dir && props.mode === 'directory') {
    void browse(entry.path);
  } else if (!entry.is_dir && props.mode === 'file') {
    selectedPath.value = entry.path;
    confirmSelection();
  }
}

function confirmSelection() {
  const path = selectedValue.value;
  if (!path) return;
  saveLastPath(browser.value.path || path);
  emit('select', path);
  emit('update:show', false);
}

function formatBytes(value = 0) {
  if (!value) return '0 B';
  const units = ['B', 'KB', 'MB', 'GB', 'TB'];
  let size = value;
  let unit = 0;
  while (size >= 1024 && unit < units.length - 1) {
    size /= 1024;
    unit++;
  }
  return `${size.toFixed(unit === 0 ? 0 : 1)} ${units[unit]}`;
}

watch(
  () => props.show,
  (show) => {
    openSeq++;
    browseSeq++;
    if (show) void initialize();
  },
  { immediate: true },
);
</script>

<template>
  <ResizableModal
    :show="show"
    :title="dialogTitle"
    storage-key="nexusbridge:dialog-width:file-picker"
    :default-width="720"
    :min-width="560"
    :fixed-height="660"
    @update:show="emit('update:show', $event)"
  >
    <div class="file-picker-dialog-body">
      <div class="file-picker-toolbar">
        <NButton aria-label="上一级" title="上一级" :disabled="!browser.path" @click="browse(browser.parent || '')">
          <template #icon><NIcon :component="ChevronUp" /></template>
        </NButton>
        <NInput
          v-model:value="pathDraft"
          placeholder="输入本机目录路径"
          aria-label="本机目录路径"
          @keyup.enter="browse(pathDraft)"
        />
        <NButton :loading="browsing" @click="browse(pathDraft)">打开</NButton>
        <NButton aria-label="刷新" title="刷新" :disabled="browsing" @click="browse(browser.path)">
          <template #icon><NIcon :component="RefreshCw" /></template>
        </NButton>
      </div>

      <FileFavoritesBar :items="favorites" :path="browser.path" @navigate="browse" />
      <NAlert v-if="error" type="error" :bordered="false">{{ error }}</NAlert>
      <NInput v-model:value="filter" clearable placeholder="筛选当前目录" aria-label="筛选当前目录">
        <template #prefix><NIcon :component="Search" /></template>
      </NInput>

      <div :key="browser.path" class="file-picker-list">
        <NSpin :show="browsing">
          <NEmpty
            v-if="!browsing && !entries.length"
            :description="filter.trim() ? '没有匹配的条目' : '此位置没有可显示的条目'"
          />
          <div
            v-for="entry in entries"
            :key="entry.path"
            class="file-picker-row"
            :class="{ selected: selectable && selectedPath === entry.path }"
          >
            <button
              type="button"
              class="file-picker-entry"
              :title="entry.path"
              :disabled="browsing || (!entry.is_dir && (!selectable || mode === 'directory'))"
              :aria-pressed="
                selectable && entry.is_dir === (mode === 'directory') ? selectedPath === entry.path : undefined
              "
              @click="selectEntry(entry, $event)"
              @dblclick="activateEntry(entry)"
            >
              <MediaThumbnail
                v-if="entry.media_type === 'video' || entry.media_type === 'image'"
                :src="entry.thumbnail_url"
                :alt="`${entry.name} 缩略图`"
                :media-type="entry.media_type"
                size="compact"
              />
              <NIcon
                v-else
                :component="entry.is_dir ? Folder : File"
                size="32"
                :class="entry.is_dir ? 'folder-icon' : 'file-icon'"
              />
              <strong>{{ entry.name }}</strong>
              <small v-if="!entry.is_dir">{{ formatBytes(entry.size) }}</small>
              <small v-else-if="mode === 'file' || !selectable">目录</small>
            </button>
            <NButton
              v-if="entry.is_dir && mode === 'directory' && selectable"
              size="small"
              secondary
              :disabled="browsing"
              :aria-label="'进入 ' + entry.name"
              @click="browse(entry.path)"
              >进入</NButton
            >
          </div>
        </NSpin>
      </div>
    </div>

    <template #footer>
      <div class="file-picker-footer">
        <span :title="selectable ? selectedValue : browser.path">
          {{
            selectable
              ? selectedValue || (mode === 'directory' ? '尚未选择目录' : '尚未选择文件')
              : browser.path || '文件系统根目录'
          }}
        </span>
        <div>
          <NButton @click="emit('update:show', false)">{{ selectable ? '取消' : '关闭' }}</NButton>
          <NButton v-if="selectable" type="primary" :disabled="browsing || !selectedValue" @click="confirmSelection">
            {{ mode === 'file' ? '选择文件' : selectedEntry || !browser.path ? '选择目录' : '使用当前目录' }}
          </NButton>
        </div>
      </div>
    </template>
  </ResizableModal>
</template>

<style scoped>
.file-picker-dialog-body {
  display: flex;
  min-height: 0;
  flex: 1;
  flex-direction: column;
  gap: 8px;
}

.file-picker-toolbar {
  flex: none;
  display: grid;
  grid-template-columns: auto minmax(0, 1fr) auto auto;
  gap: 8px;
}

.file-picker-list {
  min-height: 0;
  flex: 1;
  overflow-y: auto;
  border: 1px solid #e4e7ec;
  border-radius: 8px;
}

.file-picker-row {
  display: flex;
  align-items: center;
  padding-right: 8px;
  border-bottom: 1px solid #eef2f6;
  background: #fff;
}

.file-picker-row:last-child {
  border-bottom: 0;
}

.file-picker-row:not(.selected):has(.file-picker-entry:enabled):hover {
  background: #f8fafc;
}

.file-picker-row.selected {
  background: #eff6ff;
  box-shadow: inset 3px 0 #2563eb;
}

.file-picker-entry {
  display: grid;
  min-width: 0;
  flex: 1;
  grid-template-columns: 56px minmax(0, 1fr) auto;
  align-items: center;
  gap: 8px;
  border: 0;
  min-height: 52px;
  padding: 6px 8px;
  color: #344054;
  background: transparent;
  text-align: left;
}

.file-picker-entry:enabled {
  cursor: pointer;
}

.file-picker-entry:focus-visible {
  outline: 2px solid #2563eb;
  outline-offset: -2px;
}

.file-picker-entry > :deep(.n-icon) {
  justify-self: center;
}

.file-picker-entry strong,
.file-picker-entry small,
.file-picker-footer > span {
  overflow-wrap: anywhere;
}

.file-picker-entry small,
.file-picker-footer > span {
  color: #667085;
  font-size: 12px;
}

.folder-icon {
  color: #f59e0b;
}

.file-icon {
  color: #64748b;
}

.file-picker-footer {
  display: flex;
  min-width: 0;
  align-items: center;
  justify-content: space-between;
  gap: 12px;
}

.file-picker-footer > span {
  min-width: 0;
  flex: 1;
}

.file-picker-footer > div {
  display: flex;
  flex: none;
  gap: 8px;
}

@media (max-width: 640px) {
  .file-picker-toolbar {
    grid-template-columns: 1fr auto auto;
    justify-items: start;
  }

  .file-picker-toolbar > :nth-child(2) {
    grid-column: 1 / -1;
    grid-row: 1;
  }

  .file-picker-footer {
    align-items: stretch;
    flex-direction: column;
  }

  .file-picker-footer > span {
    max-height: 3em;
    overflow-y: auto;
  }

  .file-picker-footer > div {
    justify-content: flex-end;
  }
}
</style>
