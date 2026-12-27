<!-- 文件页负责目录导航、索引状态与各任务弹窗的衔接。 -->
<script setup lang="ts">
import { ArrowDown, ArrowLeft, ArrowRight, ArrowUp, File, Folder, MoreHorizontal, Play, Search } from '@lucide/vue';
import { computed, onBeforeUnmount, onMounted, ref, shallowRef, useTemplateRef, watch } from 'vue';
import {
  NAlert,
  NButton,
  NButtonGroup,
  NCard,
  NDropdown,
  NEmpty,
  NIcon,
  NInput,
  NRadioGroup,
  NRadioButton,
  NSpace,
  NTag,
  NTooltip,
} from 'naive-ui';
import { useRoute, useRouter } from 'vue-router';
import { api } from '../../api';
import { formatQBStateLabel } from '../../utils/labels';
import type {
  FileBrowseResult,
  FileEntry,
  FileFavorite,
  RecoveryPreview,
  RecoveryResult,
  Site,
  TorrentSizeIndexStatus,
} from '../../types';
import FileAddressBar from './FileAddressBar.vue';
import FileFavoritesBar from './FileFavoritesBar.vue';
import FileFavoritesDialog from './FileFavoritesDialog.vue';
import { sameDirectory } from './filePaths';
import MediaThumbnail from '../../components/MediaThumbnail.vue';
import FileTaskDialog from './FileTaskDialog.vue';
import RecoveryDialog from './RecoveryDialog.vue';
import RecoveryScanDialog from './RecoveryScanDialog.vue';

defineProps<{ sites: Site[] }>();
const emit = defineEmits<{ message: [value: string] }>();
const taskDialog = useTemplateRef('taskDialog');
const recoveryDialog = useTemplateRef('recoveryDialog');
const scanDialog = useTemplateRef('scanDialog');

function openRecovery(path: string, preview?: RecoveryPreview, result?: RecoveryResult) {
  void recoveryDialog.value?.open(path, preview, result);
}

const route = useRoute();
const router = useRouter();
const browser = shallowRef<FileBrowseResult>({ path: '', is_root: true, qb_connected: false, entries: [] });
const browsing = ref(false);
const refreshing = ref(false);
const syncing = ref(false);
const ownershipReady = computed(
  () => browser.value.qb_connected && !browsing.value && !syncing.value && !browser.value.qb_syncing,
);
const browseError = ref('');
let browseSeq = 0;
const menuVisible = ref(false);
watch(menuVisible, (visible, _, onCleanup) => {
  if (!visible) return;
  function closeOnEscape(event: KeyboardEvent) {
    if (event.key === 'Escape') menuVisible.value = false;
  }
  window.addEventListener('keydown', closeOnEscape, true);
  onCleanup(() => window.removeEventListener('keydown', closeOnEscape, true));
});
const menuX = ref(0);
const menuY = ref(0);
const contextPath = ref('');
const contextEntry = computed(() => browser.value.entries.find((entry) => entry.path === contextPath.value));
const backHistory = ref<string[]>([]);
const forwardHistory = ref<string[]>([]);
const consumedNavigationButtons = new Set<number>();
const sizeIndex = ref<TorrentSizeIndexStatus | null>(null);
const sizeIndexLoading = ref(false);
const sizeIndexError = ref('');
const sizeIndexReady = computed(() => !!sizeIndex.value && sizeIndex.value.pending === 0 && !sizeIndexError.value);
const scanDisabledReason = computed(() => {
  if (!browser.value.path) return '请先进入具体目录';
  if (browsing.value || syncing.value || browser.value.qb_syncing) return '请等待目录和 qB 任务同步完成';
  if (!browser.value.qb_connected) return '连接 qB 后可扫描丢失任务';
  if (!sizeIndex.value && !sizeIndexError.value) return '正在读取 Torrent 大小索引';
  return '';
});

const favoritesDialog = useTemplateRef('favoritesDialog');
const favorites = ref<FileFavorite[]>([]);
const favoritesReady = ref(false);
const saving = ref(false);
const canFavorite = computed(() => favoritesReady.value && !saving.value);
const tools = computed(() => [
  { label: '管理收藏目录', key: 'favorites', disabled: !canFavorite.value },
  {
    label: '重建 Torrent 大小索引' + (sizeIndex.value ? `（${sizeIndex.value.indexed}/${sizeIndex.value.total}）` : ''),
    key: 'rebuild',
    disabled: sizeIndexLoading.value,
  },
]);

function isFavorite(path: string) {
  return favorites.value.some((item) => sameDirectory(item.path, path));
}

async function loadFavorites() {
  try {
    favorites.value = (await api.getFileFavorites()).items;
    favoritesReady.value = true;
  } catch (error) {
    emit('message', error instanceof Error ? error.message : '无法读取收藏目录');
  }
}

async function saveFavorites(items: FileFavorite[], message = '收藏目录已保存') {
  if (!canFavorite.value) return false;
  saving.value = true;
  try {
    favorites.value = (await api.saveFileFavorites({ items })).items;
    emit('message', message);
    return true;
  } catch (error) {
    emit('message', error instanceof Error ? error.message : '保存收藏目录失败');
    return false;
  } finally {
    saving.value = false;
  }
}

function toggleFavorite(path: string) {
  if (!path || !canFavorite.value) return;
  if (isFavorite(path)) {
    void saveFavorites(
      favorites.value.filter((item) => !sameDirectory(item.path, path)),
      '已取消收藏',
    );
  } else {
    void saveFavorites([...favorites.value, { path }], '已收藏目录');
  }
}

function handleTool(key: string) {
  if (key === 'favorites' && canFavorite.value) favoritesDialog.value?.open(favorites.value);
  if (key === 'rebuild') void rebuildSizeIndex();
}

const query = ref('');
const ownership = ref<'all' | 'linked' | 'unlinked'>('all');
const sortColumns = [
  { key: 'name', label: '名称' },
  { key: 'size', label: '大小' },
  { key: 'modified_at', label: '修改时间' },
] as const;
type SortKey = (typeof sortColumns)[number]['key'];
const sortKey = ref<SortKey>('name');
const descending = ref(false);
const collator = new Intl.Collator('zh-CN', { numeric: true, sensitivity: 'base' });

function sortBy(key: SortKey) {
  descending.value = key === sortKey.value && !descending.value;
  sortKey.value = key;
}

const visibleEntries = computed(() => {
  const search = query.value.trim().toLowerCase();
  return browser.value.entries
    .filter((entry) => {
      if (search && !entry.name.toLowerCase().includes(search)) return false;
      if (ownership.value === 'all') return true;
      if (ownership.value === 'linked') return entry.qb_tasks.length > 0;
      return ownershipReady.value && !entry.qb_tasks.length;
    })
    .sort((a, b) => {
      if (a.is_dir !== b.is_dir) return a.is_dir ? -1 : 1;
      let diff = 0;
      if (sortKey.value === 'size' && !a.is_dir) diff = (a.size ?? 0) - (b.size ?? 0);
      if (sortKey.value === 'modified_at')
        diff = (Date.parse(a.modified_at ?? '') || 0) - (Date.parse(b.modified_at ?? '') || 0);
      return (diff || collator.compare(a.name, b.name)) * (descending.value ? -1 : 1);
    });
});

const contextOptions = computed(() => {
  const entry = contextEntry.value;
  if (!entry) return [];
  const options = [];
  if (entry.is_dir) {
    options.push({ label: '打开目录', key: 'open' });
    if (canFavorite.value) options.push({ label: isFavorite(entry.path) ? '取消收藏' : '收藏此目录', key: 'favorite' });
  }
  if (entry.media_type) options.push({ label: '播放', key: 'play' });
  if (!ownershipReady.value) return options;
  if (entry.qb_tasks.length) options.push({ label: '管理 qB 任务', key: 'manage' });
  else options.push({ label: '尝试恢复 qB 任务', key: 'recover' });
  return options;
});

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
  if (!value) return '—';
  const date = new Date(value);
  return date.getUTCFullYear() > 1970 ? date.toLocaleString() : '—';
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

async function fillOwnership(path: string, seq: number) {
  syncing.value = true;
  try {
    const result = await api.browseFiles(path, { qb_mode: 'sync' });
    if (seq === browseSeq) browser.value = result;
  } catch (error) {
    if (seq === browseSeq) {
      browser.value = {
        ...browser.value,
        qb_connected: false,
        qb_syncing: false,
        qb_error: error instanceof Error ? error.message : 'qB 同步失败',
      };
    }
  } finally {
    if (seq === browseSeq) syncing.value = false;
  }
}

async function browse(path: string, action: 'navigate' | 'route' | 'back' | 'forward' | 'refresh' = 'navigate') {
  const seq = ++browseSeq;
  browsing.value = true;
  refreshing.value = action === 'refresh';
  syncing.value = false;
  browseError.value = '';
  menuVisible.value = false;
  try {
    const result = await api.browseFiles(path.trim(), { qb_mode: 'cached', refresh_qb: refreshing.value || undefined });
    if (seq !== browseSeq) return false;
    const previous = browser.value.path;
    if (previous !== result.path) {
      query.value = '';
      ownership.value = 'all';
      if (action === 'back') {
        backHistory.value.pop();
        forwardHistory.value.push(previous);
      } else if (action === 'forward') {
        forwardHistory.value.pop();
        backHistory.value.push(previous);
      } else if (action === 'navigate') {
        backHistory.value.push(previous);
        forwardHistory.value = [];
      }
    }
    browser.value = result;
    replacePathURL(result.path);
    if (result.qb_syncing) void fillOwnership(result.path, seq);
    return true;
  } catch (error) {
    if (seq === browseSeq) {
      browseError.value = error instanceof Error ? error.message : '无法读取目录';
      if (browser.value.qb_syncing) void fillOwnership(browser.value.path, seq);
    }
    return false;
  } finally {
    if (seq === browseSeq) {
      browsing.value = false;
      refreshing.value = false;
    }
  }
}

function refresh() {
  return browse(browser.value.path);
}

watch(
  () => browser.value.qb_connected,
  (connected) => {
    if (!connected && ownership.value === 'unlinked') ownership.value = 'all';
  },
);

function openTaskManager(entry: FileEntry) {
  if (ownershipReady.value && entry.qb_tasks.length) taskDialog.value?.open(entry);
}

watch(
  routePath,
  (target, previous) => {
    if (route.name === 'files' && (previous === undefined || target !== browser.value.path))
      void browse(target, 'route');
  },
  { immediate: true },
);

function goBack() {
  const target = backHistory.value.at(-1);
  if (target !== undefined) void browse(target, 'back');
}

function goForward() {
  const target = forwardHistory.value.at(-1);
  if (target !== undefined) void browse(target, 'forward');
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
  return router.resolve({ name: 'playback-file', query: { path: entry.path, from: 'files', dir: browser.value.path } })
    .href;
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
  contextPath.value = entry.path;
  if (event.clientX === 0 && event.clientY === 0 && event.currentTarget instanceof Element) {
    const rect = event.currentTarget.getBoundingClientRect();
    menuX.value = rect.left;
    menuY.value = rect.bottom;
  } else {
    menuX.value = event.clientX;
    menuY.value = event.clientY;
  }
  menuVisible.value = false;
  requestAnimationFrame(() => (menuVisible.value = true));
}

function handleContextAction(key: string) {
  menuVisible.value = false;
  const entry = contextEntry.value;
  if (!entry) return;
  if (key === 'open' && entry.is_dir) {
    void browse(entry.path);
  } else if (key === 'favorite') {
    toggleFavorite(entry.path);
  } else if (key === 'play') {
    openPlayback(entry);
  } else if (key === 'manage') {
    openTaskManager(entry);
  } else if (key === 'recover' && ownershipReady.value && !entry.qb_tasks.length) {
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
  void loadFavorites();
});

onBeforeUnmount(() => {
  browseSeq++;
  window.removeEventListener('mousedown', handleNavigationMouseButton, true);
  window.removeEventListener('mouseup', handleNavigationMouseButton, true);
  window.removeEventListener('auxclick', handleNavigationMouseButton, true);
});
</script>

<template>
  <section class="file-manager-page">
    <div class="file-toolbar">
      <NButtonGroup>
        <NButton
          aria-label="返回"
          title="返回（鼠标后退侧键）"
          :disabled="!backHistory.length"
          data-testid="file-back"
          @click="goBack"
        >
          <template #icon><NIcon :component="ArrowLeft" /></template>
        </NButton>
        <NButton
          aria-label="前进"
          title="前进（鼠标前进侧键）"
          :disabled="!forwardHistory.length"
          data-testid="file-forward"
          @click="goForward"
        >
          <template #icon><NIcon :component="ArrowRight" /></template>
        </NButton>
        <NButton aria-label="上一级" title="上一级" :disabled="!browser.path" @click="browse(browser.parent || '')">
          <template #icon><NIcon :component="ArrowUp" /></template>
        </NButton>
      </NButtonGroup>
      <FileAddressBar
        :path="browser.path"
        :favorite="isFavorite(browser.path)"
        :can-favorite="canFavorite"
        :refreshing="refreshing || syncing"
        @navigate="browse"
        @toggle="toggleFavorite(browser.path)"
        @refresh="browse(browser.path, 'refresh')"
      />
      <NTooltip :disabled="!scanDisabledReason">
        <template #trigger>
          <span class="file-scan-button">
            <NButton
              :disabled="!!scanDisabledReason"
              :aria-description="scanDisabledReason || undefined"
              @click="scanDialog?.open()"
            >
              <template #icon><NIcon :component="Search" /></template>
              扫描丢失任务
            </NButton>
          </span>
        </template>
        {{ scanDisabledReason }}
      </NTooltip>
      <NDropdown trigger="click" placement="bottom-end" :options="tools" @select="handleTool">
        <NButton class="file-tools" aria-label="文件工具" title="文件工具">
          <template #icon><NIcon :component="MoreHorizontal" /></template>
        </NButton>
      </NDropdown>
    </div>
    <FileFavoritesBar
      :items="favorites"
      :path="browser.path"
      manageable
      @navigate="browse"
      @manage="handleTool('favorites')"
    />
    <FileFavoritesDialog ref="favoritesDialog" :saving="saving" :save="saveFavorites" />

    <NAlert
      v-if="sizeIndexError || sizeIndex?.pending || sizeIndex?.failed"
      :type="sizeIndexError ? 'error' : 'warning'"
      :bordered="false"
      class="size-index-alert"
    >
      <NSpace align="center" justify="space-between">
        <span v-if="sizeIndexError">{{ sizeIndexError }}</span>
        <span v-else-if="sizeIndex">
          Torrent 大小索引 {{ sizeIndex.indexed }}/{{ sizeIndex.total }}
          <span v-if="sizeIndex.pending">，待处理 {{ sizeIndex.pending }} 项</span>
          <span v-if="sizeIndex.failed">，解析失败 {{ sizeIndex.failed }} 项</span>
        </span>
        <NButton size="small" :loading="sizeIndexLoading" @click="rebuildSizeIndex">手动重建</NButton>
      </NSpace>
    </NAlert>

    <NAlert v-if="browseError" type="error" :bordered="false">{{ browseError }}</NAlert>
    <NAlert v-else-if="browser.qb_error && !syncing" type="warning" :bordered="false">
      文件仍可浏览，但暂时无法更新 qB 归属：{{ browser.qb_error }}
    </NAlert>

    <NCard :bordered="false" class="file-card" size="small">
      <div class="file-filters">
        <span role="status" class="entry-count">
          <template v-if="query.trim() || ownership !== 'all'"
            >显示 {{ visibleEntries.length }} / {{ browser.entries.length }} 项</template
          >
          <template v-else>共 {{ browser.entries.length }} 项</template>
          <span v-if="browsing"> · 读取中</span>
          <span v-else-if="syncing"> · qB 同步中</span>
        </span>
        <NRadioGroup v-model:value="ownership" size="small" aria-label="归属筛选">
          <NRadioButton value="all">全部</NRadioButton>
          <NRadioButton value="linked">已关联</NRadioButton>
          <NRadioButton value="unlinked" :disabled="!ownershipReady">未关联</NRadioButton>
        </NRadioGroup>
        <NInput v-model:value="query" class="file-search" size="small" clearable placeholder="筛选当前目录...">
          <template #prefix><NIcon :component="Search" /></template>
        </NInput>
      </div>
      <div class="file-header file-row">
        <NButton
          v-for="column in sortColumns"
          :key="column.key"
          text
          :type="sortKey === column.key ? 'primary' : 'default'"
          :aria-label="column.label + (sortKey === column.key ? (descending ? '，降序' : '，升序') : '')"
          @click="sortBy(column.key)"
        >
          {{ column.label }}
          <NIcon v-if="sortKey === column.key" :component="descending ? ArrowDown : ArrowUp" />
        </NButton>
        <span>qB 归属</span>
      </div>
      <NEmpty
        v-if="!visibleEntries.length"
        :description="
          browsing ? '正在读取目录' : browser.entries.length ? '没有符合条件的条目' : '此位置没有可显示的条目'
        "
      />
      <div
        v-for="entry in visibleEntries"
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
          <NIcon v-else :component="entry.is_dir ? Folder : File" :class="entry.is_dir ? 'folder-icon' : 'file-icon'" />
          <button
            v-if="entry.is_dir"
            type="button"
            class="directory-name"
            :title="entry.path"
            @click="$event.detail < 2 && browse(entry.path)"
            @dblclick.stop
          >
            {{ entry.name }}
          </button>
          <span v-else :title="entry.path">{{ entry.name }}</span>
        </div>
        <div class="file-metadata">
          <span class="file-size">{{ entry.is_dir ? '—' : formatBytes(entry.size) }}</span>
          <span class="file-date">{{ formatDate(entry.modified_at) }}</span>
        </div>
        <div class="qb-badges" @dblclick.stop>
          <NTag
            v-if="entry.qb_tasks.length"
            size="small"
            type="success"
            :tabindex="ownershipReady ? 0 : -1"
            role="button"
            :aria-disabled="!ownershipReady"
            :title="ownershipReady ? '管理 qB 任务' : '等待确认 qB 归属'"
            @click="openTaskManager(entry)"
            @keydown.enter.prevent="openTaskManager(entry)"
            @keydown.space.prevent="openTaskManager(entry)"
          >
            <template v-if="entry.qb_tasks.length > 1">
              {{ entry.is_dir ? '目录包含' : '关联' }} {{ entry.qb_tasks.length }} 个任务
            </template>
            <template v-else>
              {{ entry.is_dir ? '目录包含' : '文件匹配' }} · {{ entry.qb_tasks[0].category || '无分类' }} ·
              {{ formatQBStateLabel(entry.qb_tasks[0].state) }}
            </template>
          </NTag>
          <span v-else>{{ syncing ? '同步中' : browser.qb_connected ? '未关联' : '关联未知' }}</span>
        </div>
        <div class="file-actions" @dblclick.stop>
          <NButton
            v-if="entry.media_type"
            tag="a"
            quaternary
            circle
            size="small"
            title="播放"
            :href="playbackHref(entry)"
            target="_blank"
            rel="noopener noreferrer"
            aria-label="播放"
          >
            <template #icon><NIcon :component="Play" /></template>
          </NButton>
          <NButton
            v-if="entry.is_dir || entry.media_type || ownershipReady"
            quaternary
            circle
            size="small"
            aria-label="更多操作"
            @click="showContextMenu($event, entry)"
          >
            <template #icon><NIcon :component="MoreHorizontal" /></template>
          </NButton>
        </div>
      </div>
    </NCard>

    <FileTaskDialog
      ref="taskDialog"
      :entries="browser.entries"
      :ready="ownershipReady"
      :refresh="refresh"
      @message="emit('message', $event)"
    />
    <NDropdown
      trigger="manual"
      :show="menuVisible && !!contextOptions.length"
      :x="menuX"
      :y="menuY"
      :options="contextOptions"
      @update:show="menuVisible = $event"
      @clickoutside="menuVisible = false"
      @select="handleContextAction"
    />
    <RecoveryDialog
      ref="recoveryDialog"
      :sites="sites"
      :size-index-ready="sizeIndexReady"
      :refresh="refresh"
      @processed="(path, result) => scanDialog?.recordRecovery(path, result)"
      @message="emit('message', $event)"
    />
    <RecoveryScanDialog
      ref="scanDialog"
      :sites="sites"
      :path="browser.path"
      :size-index="sizeIndex"
      :size-index-ready="sizeIndexReady"
      :size-index-loading="sizeIndexLoading"
      :size-index-error="sizeIndexError"
      :refresh="refresh"
      @rebuild="rebuildSizeIndex"
      @message="emit('message', $event)"
      @recover="openRecovery"
    />
  </section>
</template>

<style scoped>
:global(.app-shell .n-layout:has(.file-manager-page)) {
  background-color: #f4f6fb;
}
.file-manager-page {
  display: grid;
  grid-template-columns: minmax(0, 1fr);
  gap: 12px;
  container-type: inline-size;
}
.file-toolbar {
  display: grid;
  grid-template-columns: auto minmax(0, 1fr) auto auto;
  gap: 8px;
  align-items: center;
}
.file-toolbar :deep(.n-button-group .n-button),
.file-toolbar .file-tools {
  padding-inline: 8px;
}
.file-card {
  overflow: hidden;
}
.file-filters {
  display: flex;
  flex-wrap: wrap;
  gap: 8px 12px;
  align-items: center;
  padding-bottom: 12px;
  border-bottom: 1px solid #eef2f7;
}
.entry-count {
  margin-right: auto;
  color: #667085;
  font-size: 13px;
}
.file-search {
  width: min(230px, 100%);
}
.file-card :deep(.n-empty) {
  padding-block: 32px;
}
.file-row {
  --file-row-height: 58px;
  --file-action-size: calc(var(--file-row-height) - 16px);
  display: grid;
  grid-template-columns: minmax(0, 2fr) 88px 166px minmax(150px, 1fr) 88px;
  gap: 12px;
  align-items: center;
  min-height: var(--file-row-height);
  padding: 0 8px;
}
.file-header {
  min-height: 40px;
  color: #667085;
  font-size: 13px;
  border-bottom: 1px solid #e4e7ec;
}
.file-header :deep(.n-button) {
  justify-self: start;
  min-height: 32px;
  font-size: inherit;
}
.file-header :deep(.n-icon) {
  margin-left: 4px;
}
.file-metadata {
  display: contents;
}
.file-size,
.file-date,
.qb-badges {
  font-size: 13px;
  color: #667085;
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
.file-name > :last-child {
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}
.directory-name {
  justify-self: start;
  max-width: 100%;
  padding: 6px 0;
  border: 0;
  background: transparent;
  color: inherit;
  font: inherit;
  text-align: left;
  cursor: pointer;
}
.directory-name:hover,
.directory-name:focus-visible {
  color: #1d4ed8;
  text-decoration: underline;
}
.folder-icon {
  color: #f59e0b;
}
.file-icon {
  color: #64748b;
}

.qb-badges {
  min-width: 0;
}
.qb-badges :deep(.n-tag) {
  max-width: 100%;
}
.qb-badges :deep(.n-tag[aria-disabled='false']) {
  cursor: pointer;
}
.qb-badges :deep(.n-tag[aria-disabled='false']:hover) {
  text-decoration: underline;
}
.qb-badges :deep(.n-tag__content) {
  overflow: hidden;
  white-space: nowrap;
  text-overflow: ellipsis;
}
.file-actions {
  display: flex;
  justify-self: end;
  align-items: center;
  gap: 4px;
}
.file-actions :deep(.n-button) {
  width: var(--file-action-size);
  height: var(--file-action-size);
  font-size: 20px;
}
.size-index-alert :deep(.n-alert-body__content) {
  width: 100%;
  overflow-wrap: anywhere;
}

@container (max-width: 720px) {
  .file-header {
    display: flex;
    gap: 16px;
  }
  .file-header > span {
    display: none;
  }
  .file-entry {
    grid-template-columns: minmax(0, 1fr) auto;
    gap: 4px 8px;
    padding: 8px 0;
  }
  .file-actions {
    grid-area: 1 / 2 / 4 / 3;
  }
  .file-metadata {
    display: flex;
    flex-wrap: wrap;
    gap: 0 8px;
  }
  .file-metadata,
  .qb-badges {
    grid-column: 1;
    padding-left: 82px;
  }
}
@media (max-width: 720px) {
  .file-toolbar {
    grid-template-columns: auto 1fr auto;
  }
  .file-toolbar :deep(.file-address) {
    grid-row: 2;
    grid-column: 1 / -1;
  }
  .file-scan-button {
    justify-self: end;
  }
  .file-scan-button :deep(.n-button) {
    padding-inline: 8px;
  }
  .file-search {
    width: 100%;
  }
}
@container (max-width: 480px) {
  .file-entry {
    --file-action-size: 36px;
  }
  .file-actions {
    gap: 0;
  }
  .file-metadata,
  .qb-badges {
    padding-left: 0;
  }
  .file-name > :last-child {
    white-space: normal;
    overflow-wrap: anywhere;
  }
}
</style>
