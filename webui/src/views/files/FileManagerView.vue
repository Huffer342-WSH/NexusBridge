<!-- 文件页负责目录导航、索引状态与各任务弹窗的衔接。 -->
<script setup lang="ts">
import { ArrowLeft, ArrowRight, ChevronUp, File, Folder, MoreHorizontal, Play, RefreshCw, Search } from '@lucide/vue';
import { computed, onBeforeUnmount, onMounted, ref, useTemplateRef, watch } from 'vue';
import { NAlert, NButton, NCard, NDropdown, NEmpty, NIcon, NInput, NSpace, NSpin, NTag } from 'naive-ui';
import { useRoute, useRouter } from 'vue-router';
import { api } from '../../api';
import type { FileBrowseResult, FileEntry, RecoveryPreview, Site, TorrentSizeIndexStatus } from '../../types';
import HelpHint from '../../components/HelpHint.vue';
import MediaThumbnail from '../../components/MediaThumbnail.vue';
import FileTaskDialog from './FileTaskDialog.vue';
import RecoveryDialog from './RecoveryDialog.vue';
import RecoveryScanDialog from './RecoveryScanDialog.vue';

defineProps<{ sites: Site[] }>();
const emit = defineEmits<{ message: [value: string] }>();
const taskDialog = useTemplateRef('taskDialog');
const recoveryDialog = useTemplateRef('recoveryDialog');
const scanDialog = useTemplateRef('scanDialog');

function openRecovery(path: string, preview?: RecoveryPreview) {
  void recoveryDialog.value?.open(path, preview);
}

const route = useRoute();
const router = useRouter();
const browser = ref<FileBrowseResult>({ path: '', is_root: true, qb_connected: false, entries: [] });
const pathDraft = ref('');
const browsing = ref(false);
const browseError = ref('');
const menuVisible = ref(false);
const menuX = ref(0);
const menuY = ref(0);
const contextEntry = ref<FileEntry | null>(null);
const backHistory = ref<string[]>([]);
const forwardHistory = ref<string[]>([]);
const consumedNavigationButtons = new Set<number>();
let pendingRoutePath: string | undefined;
let routePathInitialized = false;
const sizeIndex = ref<TorrentSizeIndexStatus | null>(null);
const sizeIndexLoading = ref(false);
const sizeIndexError = ref('');
const canGoBack = computed(() => backHistory.value.length > 0 && !browsing.value);
const canGoForward = computed(() => forwardHistory.value.length > 0 && !browsing.value);
const sizeIndexReady = computed(() => !!sizeIndex.value && sizeIndex.value.pending === 0);

function formatBytes(value = 0) {
  if (!value) return '—';
  const units = ['B', 'KB', 'MB', 'GB', 'TB'];
  let size = value;
  let unit = 0;
  while (size >= 1024 && unit < units.length - 1) {
    size /= 1024;
    unit++;
  }
  return `${size.toFixed(unit === 0 ? 0 : 1)} ${units[unit]}`;
}

function formatDate(value?: string) {
  return value ? new Date(value).toLocaleString() : '—';
}

function routePath() {
  const value = route.query.path;
  return String(Array.isArray(value) ? (value[0] ?? '') : (value ?? '')).trim();
}

function replacePathURL(currentPath: string) {
  if (route.name !== 'files') return;
  const query = currentPath ? { path: currentPath } : {};
  const target = { name: 'files', query };
  if (router.resolve(target).fullPath !== route.fullPath) {
    void router.replace(target);
  }
}

async function browse(path: string, recordHistory = true) {
  if (browsing.value) return false;
  browsing.value = true;
  browseError.value = '';
  try {
    const previousPath = browser.value.path;
    const result = await api.browseFiles(path.trim());
    browser.value = result;
    pathDraft.value = result.path;
    if (pendingRoutePath === undefined) replacePathURL(result.path);
    if (pendingRoutePath === undefined && recordHistory && previousPath && previousPath !== result.path) {
      backHistory.value.push(previousPath);
      forwardHistory.value = [];
    }
    return true;
  } catch (error) {
    browseError.value = error instanceof Error ? error.message : '无法读取目录';
    return false;
  } finally {
    browsing.value = false;
    if (pendingRoutePath !== undefined) {
      const target = pendingRoutePath;
      pendingRoutePath = undefined;
      if (target !== browser.value.path) void browse(target, false);
    }
  }
}

watch(
  () => route.query.path,
  () => {
    if (route.name !== 'files') return;
    const target = routePath();
    if (!routePathInitialized) {
      routePathInitialized = true;
      void browse(target, false);
      return;
    }
    if (target === browser.value.path) return;
    if (browsing.value) {
      pendingRoutePath = target;
      return;
    }
    void browse(target, false);
  },
  { immediate: true },
);

async function goBack() {
  const target = backHistory.value.at(-1);
  if (!target || browsing.value) return;
  const current = browser.value.path;
  if (await browse(target, false)) {
    backHistory.value.pop();
    if (current && current !== target) forwardHistory.value.push(current);
  }
}

async function goForward() {
  const target = forwardHistory.value.at(-1);
  if (!target || browsing.value) return;
  const current = browser.value.path;
  if (await browse(target, false)) {
    forwardHistory.value.pop();
    if (current && current !== target) backHistory.value.push(current);
  }
}

function handleNavigationMouseButton(event: MouseEvent) {
  if (event.button !== 3 && event.button !== 4) return;
  if (event.type === 'mousedown') {
    consumedNavigationButtons.delete(event.button);
    const hasInternalTarget = event.button === 3 ? backHistory.value.length > 0 : forwardHistory.value.length > 0;
    if (!hasInternalTarget) return;
    consumedNavigationButtons.add(event.button);
  }
  if (!consumedNavigationButtons.has(event.button)) return;
  event.preventDefault();
  event.stopPropagation();
  if (event.type !== 'mousedown') return;
  if (event.button === 3) void goBack();
  else void goForward();
}

function activateEntry(entry: FileEntry) {
  if (entry.is_dir) void browse(entry.path);
  else if (entry.media_type) openPlayback(entry);
}

function playbackHref(entry: FileEntry) {
  return router.resolve({ name: 'playback-file', query: { path: entry.path } }).href;
}

function openPlayback(entry: FileEntry) {
  if (entry.is_dir || !entry.media_type) return;
  const link = document.createElement('a');
  link.href = playbackHref(entry);
  link.target = '_blank';
  link.rel = 'noopener noreferrer';
  link.click();
}

function showContextMenu(event: MouseEvent, entry: FileEntry) {
  event.preventDefault();
  contextEntry.value = entry;
  menuX.value = event.clientX;
  menuY.value = event.clientY;
  menuVisible.value = false;
  requestAnimationFrame(() => (menuVisible.value = true));
}

function handleContextAction(key: string) {
  menuVisible.value = false;
  const entry = contextEntry.value;
  if (!entry) return;
  if (key === 'open' && entry.is_dir) {
    void browse(entry.path);
  } else if (key === 'play') {
    openPlayback(entry);
  } else if (key === 'manage') {
    taskDialog.value?.open(entry);
  } else if (key === 'recover') {
    openRecovery(entry.path);
  }
}

async function loadSizeIndex() {
  sizeIndexError.value = '';
  try {
    sizeIndex.value = await api.getTorrentSizeIndexStatus();
  } catch (error) {
    sizeIndexError.value = error instanceof Error ? error.message : '无法读取 torrent 大小索引状态';
  }
}

async function rebuildSizeIndex() {
  if (sizeIndexLoading.value) return;
  sizeIndexLoading.value = true;
  sizeIndexError.value = '';
  try {
    sizeIndex.value = await api.rebuildTorrentSizeIndex();
    emit('message', `大小索引重建完成：${sizeIndex.value.indexed}/${sizeIndex.value.total}`);
  } catch (error) {
    sizeIndexError.value = error instanceof Error ? error.message : '重建 torrent 大小索引失败';
  } finally {
    sizeIndexLoading.value = false;
  }
}

onMounted(() => {
  window.addEventListener('mousedown', handleNavigationMouseButton, true);
  window.addEventListener('mouseup', handleNavigationMouseButton, true);
  window.addEventListener('auxclick', handleNavigationMouseButton, true);
  void loadSizeIndex();
});

onBeforeUnmount(() => {
  window.removeEventListener('mousedown', handleNavigationMouseButton, true);
  window.removeEventListener('mouseup', handleNavigationMouseButton, true);
  window.removeEventListener('auxclick', handleNavigationMouseButton, true);
});
</script>

<template>
  <section class="file-manager-page">
    <div class="file-toolbar">
      <NButton
        class="file-back-button"
        aria-label="返回"
        title="返回（鼠标后退侧键）"
        :disabled="!canGoBack"
        data-testid="file-back"
        @click="goBack"
      >
        <template #icon><NIcon :component="ArrowLeft" /></template>
      </NButton>
      <NButton
        class="file-forward-button"
        aria-label="前进"
        title="前进（鼠标前进侧键）"
        :disabled="!canGoForward"
        data-testid="file-forward"
        @click="goForward"
      >
        <template #icon><NIcon :component="ArrowRight" /></template>
      </NButton>
      <NButton class="file-up-button" :disabled="!browser.parent || browsing" @click="browse(browser.parent || '')">
        <template #icon><NIcon :component="ChevronUp" /></template>
        上一级
      </NButton>
      <NInput
        v-model:value="pathDraft"
        class="file-path-input"
        placeholder="输入本机完整目录路径"
        @keyup.enter="browse(pathDraft)"
      />
      <NButton class="file-open-button" type="primary" :loading="browsing" @click="browse(pathDraft)">打开</NButton>
      <NButton class="file-refresh-button" :loading="browsing" aria-label="刷新" @click="browse(browser.path, false)">
        <template #icon><NIcon :component="RefreshCw" /></template>
      </NButton>
      <NButton class="file-scan-button" :disabled="!browser.path" @click="scanDialog?.open()">
        <template #icon><NIcon :component="Search" /></template>
        扫描丢失任务
      </NButton>
    </div>

    <NAlert v-if="sizeIndexError" type="error" :bordered="false">
      {{ sizeIndexError }}
    </NAlert>
    <NAlert
      v-else-if="sizeIndex"
      :type="sizeIndexReady && !sizeIndex.failed ? 'success' : 'warning'"
      :bordered="false"
      class="size-index-alert"
    >
      <NSpace align="center" justify="space-between">
        <span>
          Torrent 大小索引 {{ sizeIndex.indexed }}/{{ sizeIndex.total }}
          <span v-if="sizeIndex.pending">，还有 {{ sizeIndex.pending }} 个待处理</span>
          <span v-if="sizeIndex.failed">，其中 {{ sizeIndex.failed }} 个解析失败</span>。
          <HelpHint label="Torrent 大小索引说明"
            >旧数据只需手动重建一次，之后保存和删除 torrent 时会自动维护。</HelpHint
          >
        </span>
        <NButton size="small" :loading="sizeIndexLoading" @click="rebuildSizeIndex">手动重建</NButton>
      </NSpace>
    </NAlert>

    <NAlert v-if="browseError" type="error" :bordered="false">{{ browseError }}</NAlert>
    <NAlert v-else-if="browser.qb_error" type="warning" :bordered="false">
      文件仍可浏览，但暂时无法标记 qB 任务：{{ browser.qb_error }}
    </NAlert>

    <NCard :bordered="false" class="file-card">
      <div class="file-header file-row">
        <span>名称</span><span>大小</span><span>修改时间</span><span>qB 归属</span><span></span>
      </div>
      <NSpin :show="browsing">
        <NEmpty v-if="!browser.entries.length" description="此位置没有可显示的条目" />
        <div
          v-for="entry in browser.entries"
          :key="entry.path"
          class="file-row file-entry"
          :data-testid="`file-entry-${entry.name}`"
          @dblclick="activateEntry(entry)"
          @contextmenu="showContextMenu($event, entry)"
        >
          <div class="file-name">
            <MediaThumbnail
              v-if="entry.media_type === 'video' || entry.media_type === 'image'"
              :src="entry.thumbnail_url"
              :alt="`${entry.name} 缩略图`"
              :media-type="entry.media_type"
            />
            <NIcon
              v-else
              :component="entry.is_dir ? Folder : File"
              :class="entry.is_dir ? 'folder-icon' : 'file-icon'"
            />
            <span :title="entry.path">{{ entry.name }}</span>
          </div>
          <span>{{ entry.is_dir ? '—' : formatBytes(entry.size) }}</span>
          <span>{{ formatDate(entry.modified_at) }}</span>
          <div class="qb-badges">
            <NTag v-if="!browser.qb_connected" size="small" :bordered="false">关联未知</NTag>
            <NTag v-else-if="!entry.qb_tasks.length" size="small" :bordered="false">未关联</NTag>
            <NTag v-else-if="entry.qb_tasks.length > 1" size="small" type="success">
              {{ entry.is_dir ? '目录包含' : '关联' }} {{ entry.qb_tasks.length }} 个任务
            </NTag>
            <NTag v-else size="small" type="success">
              {{ entry.is_dir ? '目录包含' : '文件匹配' }} · {{ entry.qb_tasks[0].category || '无分类' }} ·
              {{ entry.qb_tasks[0].state }}
            </NTag>
          </div>
          <NSpace class="file-actions" :size="4" :wrap="false">
            <NButton
              v-if="entry.media_type"
              tag="a"
              :href="playbackHref(entry)"
              target="_blank"
              rel="noopener noreferrer"
              quaternary
              circle
              aria-label="播放"
              @click.stop
            >
              <template #icon><NIcon :component="Play" /></template>
            </NButton>
            <NButton quaternary circle aria-label="更多操作" @click="showContextMenu($event, entry)">
              <template #icon><NIcon :component="MoreHorizontal" /></template>
            </NButton>
          </NSpace>
        </div>
      </NSpin>
    </NCard>

    <FileTaskDialog ref="taskDialog" :refresh="() => browse(browser.path, false)" @message="emit('message', $event)" />
    <NDropdown
      trigger="manual"
      :show="menuVisible"
      :x="menuX"
      :y="menuY"
      :options="[
        { label: '打开目录', key: 'open', disabled: !contextEntry?.is_dir },
        { label: '播放', key: 'play', disabled: !contextEntry?.media_type },
        { label: '管理 qB 任务', key: 'manage', disabled: !contextEntry?.qb_tasks.length },
        { label: '尝试恢复 qB 任务', key: 'recover', disabled: !!contextEntry?.qb_tasks.length },
      ]"
      @clickoutside="menuVisible = false"
      @select="handleContextAction"
    />
    <RecoveryDialog
      ref="recoveryDialog"
      :sites="sites"
      :size-index-ready="sizeIndexReady"
      :refresh="() => browse(browser.path)"
      @message="emit('message', $event)"
    />
    <RecoveryScanDialog
      ref="scanDialog"
      :path="browser.path"
      :size-index-ready="sizeIndexReady"
      :refresh="() => browse(browser.path, false)"
      @message="emit('message', $event)"
      @recover="openRecovery"
    />
  </section>
</template>

<style scoped>
.file-manager-page {
  display: grid;
  gap: 14px;
}
.file-toolbar {
  display: grid;
  grid-template-areas: 'back forward up path open refresh scan';
  grid-template-columns: auto auto auto minmax(220px, 1fr) auto auto auto;
  gap: 8px;
  align-items: center;
}
.file-back-button {
  grid-area: back;
}
.file-forward-button {
  grid-area: forward;
}
.file-up-button {
  grid-area: up;
}
.file-path-input {
  grid-area: path;
}
.file-open-button {
  grid-area: open;
}
.file-refresh-button {
  grid-area: refresh;
}
.file-scan-button {
  grid-area: scan;
}
.file-card {
  overflow: hidden;
}
.file-row {
  --file-row-height: 58px;
  --file-action-size: calc(var(--file-row-height) - 16px);

  display: grid;
  grid-template-columns: minmax(260px, 2fr) 110px 180px minmax(200px, 1fr) 96px;
  gap: 12px;
  align-items: center;
  min-height: var(--file-row-height);
  padding: 0 12px;
}
.file-header {
  color: #64748b;
  font-size: 12px;
  font-weight: 700;
  border-bottom: 1px solid #e2e8f0;
}
.file-entry {
  border-bottom: 1px solid #eef2f7;
  cursor: default;
  transition: background 0.15s ease;
}
.file-entry:hover {
  background: #f8fafc;
}
.file-name {
  display: grid;
  grid-template-columns: 72px minmax(0, 1fr);
  min-width: 0;
  align-items: center;
  gap: 10px;
  font-weight: 600;
}
.file-name > :deep(.n-icon) {
  width: calc(var(--file-row-height) - 18px);
  height: calc(var(--file-row-height) - 18px);
  flex: none;
  font-size: calc(var(--file-row-height) - 18px);
  justify-self: center;
}
.file-name > :deep(.media-thumbnail) {
  margin-block: 5px;
}
.file-name > span:last-child {
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}
.folder-icon {
  color: #f59e0b;
}
.file-icon {
  color: #64748b;
}
.qb-badges {
  display: flex;
  flex-wrap: wrap;
  gap: 6px;
}
.file-actions {
  justify-self: end;
}
.file-actions :deep(.n-button) {
  width: var(--file-action-size);
  height: var(--file-action-size);
  font-size: 20px;
}
.size-index-alert :deep(.n-alert-body__content) {
  width: 100%;
}
@media (max-width: 900px) {
  .file-toolbar {
    grid-template-areas: 'back forward up refresh refresh' 'path path path path open' 'scan scan scan scan scan';
    grid-template-columns: auto auto auto minmax(0, 1fr) auto;
  }
  .file-header {
    display: none;
  }
  .file-row {
    grid-template-columns: minmax(0, 1fr) auto;
    gap: 4px 10px;
    padding: 10px;
  }
  .file-row > :nth-child(2),
  .file-row > :nth-child(3) {
    display: none;
  }
  .qb-badges {
    grid-column: 1;
  }
}
</style>
