<!-- 媒体库内容页统一展示直接子媒体库与当前节点扫描到的媒体。 -->
<script setup lang="ts">
import { ChevronRight, Edit3, Film, FolderOpen, Play, Plus, RefreshCw, Search } from '@lucide/vue';
import { computed, ref, watch } from 'vue';
import { NAlert, NButton, NCard, NEmpty, NIcon, NInput, NSelect, NSpin, NTag } from 'naive-ui';
import { useRoute, useRouter } from 'vue-router';
import { api } from '../../api';
import type { MediaLibraryDetail, MediaLibrarySummary, SeriesVideo } from '../../types';
import MediaThumbnail from '../../components/MediaThumbnail.vue';

import MediaLibrariesView from './MediaLibrariesView.vue';

const emit = defineEmits<{ message: [text: string, type?: 'success' | 'warning' | 'error'] }>();
const editorMode = ref<'edit' | 'child'>();
const route = useRoute();
const router = useRouter();
const libraries = ref<MediaLibrarySummary[]>([]);
const detail = ref<MediaLibraryDetail | null>(null);
const loading = ref(true);
const scanning = ref(false);
const error = ref('');

const libraryID = computed(() => String(route.params.library_id ?? ''));
const sortOptions = [
  { label: '默认顺序', value: 'default' },
  { label: '修改时间 · 最新优先', value: 'time-desc' },
  { label: '修改时间 · 最早优先', value: 'time-asc' },
  { label: '名称 · 升序', value: 'name-asc' },
  { label: '名称 · 降序', value: 'name-desc' },
  { label: '文件大小 · 从大到小', value: 'size-desc' },
  { label: '文件大小 · 从小到大', value: 'size-asc' },
];
const sortOrder = ref('default');
const sortKey = computed(() => `nexusbridge.library.sort.${libraryID.value}`);
const search = ref('');
const keyword = computed(() => search.value.trim().toLowerCase());
const collator = new Intl.Collator('zh-CN', { numeric: true, sensitivity: 'base' });
const dateFormat = new Intl.DateTimeFormat('zh-CN', {
  year: 'numeric',
  month: '2-digit',
  day: '2-digit',
  hour: '2-digit',
  minute: '2-digit',
  hourCycle: 'h23',
});

function changeSort(value: string) {
  sortOrder.value = value;
  try {
    localStorage.setItem(sortKey.value, value);
  } catch {
    // 浏览器禁用本地存储时仍可在当前页面切换顺序。
  }
}

function timestamp(value: string) {
  return !value || value.startsWith('0001-') ? NaN : Date.parse(value);
}

function displayTime(value: string) {
  const time = timestamp(value);
  return Number.isFinite(time) ? dateFormat.format(time) : '时间未知';
}

/** 保留子库在前的分组，缺失时间的条目始终排在组末。 */
function sortEntries<T extends { name: string }>(items: T[], time: (item: T) => string, size?: (item: T) => number) {
  const [field, order] = sortOrder.value.split('-');
  if (field === 'default' || (field === 'size' && !size)) return items;
  const direction = order === 'desc' ? -1 : 1;
  return items.sort((a, b) => {
    let delta = 0;
    if (field === 'time') {
      const left = timestamp(time(a));
      const right = timestamp(time(b));
      if (Number.isFinite(left) !== Number.isFinite(right)) return Number.isFinite(left) ? -1 : 1;
      delta = left - right;
    } else if (field === 'size' && size) {
      delta = size(a) - size(b);
    } else {
      delta = collator.compare(a.name, b.name);
    }
    return delta * direction || collator.compare(a.name, b.name);
  });
}

const children = computed(() => libraries.value.filter((item) => item.parent_id === libraryID.value));
const visibleChildren = computed(() =>
  sortEntries(
    children.value.filter((item) => item.name.toLowerCase().includes(keyword.value)),
    (item) => item.updated_at,
  ),
);
const visibleVideos = computed(() =>
  sortEntries(
    (detail.value?.videos ?? []).filter((item) =>
      [item.name, item.relative_path, item.episode_label].some((text) => text?.toLowerCase().includes(keyword.value)),
    ),
    (item) => item.modified_at,
    (item) => item.size,
  ),
);
const total = computed(() => children.value.length + (detail.value?.videos.length ?? 0));
const visibleCount = computed(() => visibleChildren.value.length + visibleVideos.value.length);
const breadcrumbs = computed(() => {
  const byID = new Map(libraries.value.map((item) => [item.id, item]));
  const result: MediaLibrarySummary[] = [];
  let current = detail.value ? byID.get(detail.value.id) : undefined;
  const seen = new Set<string>();
  while (current && !seen.has(current.id)) {
    result.unshift(current);
    seen.add(current.id);
    current = current.parent_id ? byID.get(current.parent_id) : undefined;
  }
  return result;
});

async function loadLibrary(scanIfNeeded = true) {
  const id = libraryID.value;
  if (!id) return;
  loading.value = true;
  error.value = '';
  try {
    const [nextLibraries, nextDetail] = await Promise.all([
      api.getMediaLibraries(),
      api.getMediaLibrary(libraryID.value),
    ]);
    if (id !== libraryID.value) return;
    libraries.value = nextLibraries;
    detail.value = nextDetail;
    if (nextDetail.kind === 'series') {
      await router.replace({
        name: 'playback-series',
        params: { series_id: nextDetail.id },
        query: { from: 'library', library_id: nextDetail.parent_id },
      });
      return;
    }
    if (scanIfNeeded && !nextDetail.last_scanned_at) await scanLibrary(false);
  } catch (reason) {
    if (id === libraryID.value) error.value = reason instanceof Error ? reason.message : '媒体库内容加载失败';
  } finally {
    if (id === libraryID.value) loading.value = false;
  }
}

function updateLibrary(saved: MediaLibraryDetail) {
  const index = libraries.value.findIndex((item) => item.id === saved.id);
  if (index >= 0) libraries.value[index] = saved;
  else libraries.value.push(saved);
  if (saved.id === libraryID.value) detail.value = saved;
}

async function onLibrarySaved(saved: MediaLibraryDetail) {
  updateLibrary(saved);
  // 子库接管目录后，重新读取父库缓存和计数，无需扫描磁盘。
  if (editorMode.value === 'child') await loadLibrary(false);
}

async function scanLibrary(manual = true) {
  const id = libraryID.value;
  if (!libraryID.value || scanning.value) return;
  scanning.value = true;
  error.value = '';
  try {
    const scanned = await api.scanMediaLibrary(libraryID.value);
    if (id !== libraryID.value) return;
    updateLibrary(scanned);
    if (manual) {
      const partial = scanned.scan_errors.length > 0;
      emit(
        'message',
        `扫描完成，${scanned.available_video_count} / ${scanned.video_count} 个媒体可用${partial ? '，部分目录无法读取' : ''}`,
        partial ? 'warning' : 'success',
      );
    }
  } catch (reason) {
    if (id !== libraryID.value) return;
    const message = reason instanceof Error ? reason.message : '媒体库扫描失败';
    if (manual) emit('message', message, 'error');
    else error.value = message;
  } finally {
    if (id === libraryID.value) scanning.value = false;
  }
}

async function openLibrary(item: MediaLibrarySummary) {
  if (item.kind === 'series') {
    await router.push({
      name: 'playback-series',
      params: { series_id: item.id },
      query: { from: 'library', library_id: libraryID.value },
    });
    return;
  }
  await router.push({ name: 'library-detail', params: { library_id: item.id } });
}

function formatBytes(value = 0) {
  if (value < 1024) return `${value} B`;
  const units = ['KB', 'MB', 'GB', 'TB'];
  let size = value / 1024;
  let index = 0;
  while (size >= 1024 && index < units.length - 1) {
    size /= 1024;
    index++;
  }
  return `${size >= 10 ? size.toFixed(0) : size.toFixed(1)} ${units[index]}`;
}

function mediaDescription(item: SeriesVideo) {
  const size = formatBytes(item.size);
  if (!item.episode_label && item.relative_path === item.name) return size;
  return `${item.relative_path} · ${size}`;
}

watch(
  libraryID,
  () => {
    editorMode.value = undefined;
    detail.value = null;
    scanning.value = false;
    search.value = '';
    sortOrder.value = 'default';
    try {
      const saved = localStorage.getItem(sortKey.value);
      if (saved && sortOptions.some((option) => option.value === saved)) sortOrder.value = saved;
    } catch {
      // 无法读取偏好时保留默认顺序。
    }
    void loadLibrary();
  },
  { immediate: true },
);
</script>

<template>
  <section class="library-content-view">
    <header class="library-content-heading">
      <div>
        <nav class="library-breadcrumbs" aria-label="媒体库路径">
          <button type="button" @click="router.push({ name: 'libraries' })">媒体库</button>
          <template v-for="item in breadcrumbs" :key="item.id">
            <NIcon :component="ChevronRight" />
            <span v-if="item.id === libraryID" aria-current="page" :title="item.name">{{ item.name }}</span>
            <button v-else type="button" :title="item.name" @click="openLibrary(item)">{{ item.name }}</button>
          </template>
        </nav>
        <h1>{{ detail?.name || '媒体库' }}</h1>
        <p v-if="detail?.directories.length">{{ detail.directories.map((item) => item.path).join(' · ') }}</p>
      </div>
      <div v-if="detail" class="library-management">
        <NButton secondary :disabled="loading || scanning" @click="editorMode = 'edit'">
          <template #icon><NIcon :component="Edit3" /></template>编辑
        </NButton>
        <NButton
          v-if="detail.kind !== 'series'"
          secondary
          :disabled="loading || scanning"
          @click="editorMode = 'child'"
        >
          <template #icon><NIcon :component="Plus" /></template>新增下级
        </NButton>
        <NButton secondary :loading="scanning" :disabled="loading" @click="scanLibrary()">
          <template #icon><NIcon :component="RefreshCw" /></template>
          重新扫描
        </NButton>
      </div>
    </header>
    <MediaLibrariesView
      v-if="detail && editorMode"
      :editor="{ mode: editorMode, item: detail, libraries }"
      @saved="onLibrarySaved"
      @close="editorMode = undefined"
    />

    <NAlert v-if="error" type="error" :bordered="false">{{ error }}</NAlert>
    <NSpin :show="loading || scanning">
      <NCard :bordered="false" class="library-content-panel">
        <template #header>
          <div class="panel-title">
            <span
              >内容 <small>{{ keyword ? `${visibleCount} / ${total}` : total }}</small></span
            >
            <div class="library-tools">
              <NInput v-model:value="search" clearable placeholder="搜索名称或相对路径" aria-label="搜索库内内容">
                <template #prefix><NIcon :component="Search" /></template>
              </NInput>
              <NSelect :value="sortOrder" :options="sortOptions" aria-label="内容排序" @update:value="changeSort" />
            </div>
          </div>
        </template>
        <NEmpty v-if="!visibleCount" :description="keyword ? '没有匹配的内容' : '当前媒体库没有下级或扫描媒体'" />
        <div v-else class="library-entry-list">
          <button
            v-for="item in visibleChildren"
            :key="`library:${item.id}`"
            type="button"
            :title="item.directories.map((directory) => directory.path).join(' · ')"
            @click="openLibrary(item)"
          >
            <span class="library-entry-icon">
              <NIcon :component="item.kind === 'series' ? Film : FolderOpen" size="30" />
            </span>
            <span class="library-entry-copy">
              <strong>{{ item.name }}</strong>
              <small
                >{{ item.available_video_count }} / {{ item.video_count }} 个媒体可用 · 更新于
                {{ displayTime(item.updated_at) }}</small
              >
            </span>
            <NIcon :component="ChevronRight" />
          </button>
          <template v-for="item in visibleVideos" :key="`media:${item.path}`">
            <RouterLink
              v-if="item.available"
              :to="{ name: 'playback-file', query: { path: item.path, from: 'library', library_id: libraryID } }"
            >
              <MediaThumbnail
                :src="item.thumbnail_url"
                :alt="`${item.name} 缩略图`"
                media-type="video"
                size="compact"
              />
              <span class="library-entry-copy">
                <strong>{{ item.episode_label || item.name }}</strong>
                <small :title="mediaDescription(item)"
                  >修改于 {{ displayTime(item.modified_at) }} · {{ mediaDescription(item) }}</small
                >
              </span>
              <NIcon :component="Play" />
            </RouterLink>
            <button v-else type="button" disabled>
              <MediaThumbnail
                :src="item.thumbnail_url"
                :alt="`${item.name} 缩略图`"
                media-type="video"
                size="compact"
              />
              <span class="library-entry-copy">
                <strong>{{ item.episode_label || item.name }}</strong>
                <small :title="mediaDescription(item)"
                  >修改于 {{ displayTime(item.modified_at) }} · {{ mediaDescription(item) }}</small
                >
              </span>
              <NTag size="small" type="warning">文件不可用</NTag>
            </button>
          </template>
        </div>
      </NCard>
    </NSpin>
  </section>
</template>

<style scoped>
.library-content-view {
  display: grid;
  grid-template-columns: minmax(0, 1fr);
  gap: 16px;
  min-width: 0;
}

.library-content-heading,
.panel-title,
.library-entry-list button,
.library-entry-list a {
  display: flex;
  align-items: center;
}

.library-content-heading {
  justify-content: space-between;
  gap: 16px;
  min-width: 0;
}

.library-content-heading > div {
  min-width: 0;
  overflow-wrap: anywhere;
}
.library-management {
  display: flex;
  flex: none;
  flex-wrap: wrap;
  gap: 8px;
}
.library-content-heading h1,
.library-content-heading p {
  margin: 0;
}

.library-content-heading p,
.library-entry-list small,
.panel-title small {
  color: #667085;
}

.library-content-heading p {
  margin-top: 5px;
  font-size: 12px;
}

.library-breadcrumbs {
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  gap: 4px;
  margin-bottom: 8px;
  color: #667085;
}

.library-breadcrumbs :is(button, span) {
  min-width: 0;
  max-width: 100%;
  white-space: nowrap;
  overflow: hidden;
  text-overflow: ellipsis;
}
.library-breadcrumbs button:hover {
  color: #1d4ed8;
}
.library-content-view :is(button, a):focus-visible {
  outline: 2px solid #2563eb;
  outline-offset: 2px;
}
.library-breadcrumbs button {
  border: 0;
  padding: 2px 4px;
  background: transparent;
  color: inherit;
  cursor: pointer;
}

.library-content-panel :deep(.n-card-header) {
  padding-bottom: 10px;
}

.panel-title {
  justify-content: space-between;
  gap: 12px;
  flex-wrap: wrap;
}

.library-tools {
  display: grid;
  grid-template-columns: minmax(0, 1fr) 196px;
  gap: 8px;
  width: min(100%, 460px);
  min-width: 0;
}

.panel-title small {
  font-size: 13px;
  font-weight: 400;
}

.library-entry-list {
  display: grid;
  grid-template-columns: minmax(0, 1fr);
  gap: 8px;
}

.library-entry-list button,
.library-entry-list a {
  box-sizing: border-box;
  width: 100%;
  gap: 10px;
  border: 0;
  border-radius: 8px;
  padding: 10px;
  background: #f8fafc;
  color: inherit;
  text-decoration: none;
  text-align: left;
  cursor: pointer;
}

.library-entry-list button:hover:not(:disabled),
.library-entry-list a:hover {
  background: #eef4ff;
}

.library-entry-copy {
  display: grid;
  min-width: 0;
  flex: 1;
  gap: 2px;
}

.library-entry-icon {
  display: inline-flex;
  width: 56px;
  height: 34px;
  flex: none;
  align-items: center;
  justify-content: center;
  border-radius: 5px;
  background: #e8eef7;
  color: #52677f;
}

.library-entry-list strong,
.library-entry-list small {
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.library-entry-list button:disabled {
  cursor: not-allowed;
  color: #667085;
}

@media (max-width: 720px) {
  .library-tools {
    width: 100%;
    grid-template-columns: minmax(0, 1fr);
  }

  .library-content-heading {
    align-items: stretch;
    flex-direction: column;
  }
}
</style>
