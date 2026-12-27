<!-- 独立浏览所有已下载视频，不改变媒体库的层级或目录配置。 -->
<script setup lang="ts">
import { Files, Play, RefreshCw, Search } from '@lucide/vue';
import { computed, onBeforeUnmount, ref, watch } from 'vue';
import { NAlert, NButton, NCard, NEmpty, NIcon, NInput, NPagination, NSelect, NSpin, NTag } from 'naive-ui';
import { useRoute, useRouter } from 'vue-router';
import { api } from '../api';
import type { Site, VideoItem, VideoPage, VideoPageQuery, VideoSource } from '../types';
import { resolveSiteName } from '../utils/labels';
import { formatByteSize } from '../utils/format';
import MediaCover from '../components/MediaCover.vue';
import QBFileManager from '../components/QBFileManager.vue';

const props = defineProps<{ revision: number; sites: Site[] }>();
const route = useRoute();
const router = useRouter();
const pageSizes = [24, 48, 96];
const pageSizeOptions = pageSizes.map((value) => ({ label: `${value} 条/页`, value }));
const narrowScreen = window.matchMedia('(max-width: 720px)');
const mobile = ref(narrowScreen.matches);
function updateScreen() {
  mobile.value = narrowScreen.matches;
}
narrowScreen.addEventListener('change', updateScreen);
const sourceOptions = [
  { label: '全部来源', value: 'all' },
  { label: '有 qB 任务（全部）', value: 'qb' },
  { label: '已关联站点', value: 'site' },
  { label: '仅 qB 任务', value: 'qb_only' },
  { label: '无 qB 任务', value: 'local' },
] as const;
const sortOptions = [
  { label: '修改时间 · 最新优先', value: 'time-desc' },
  { label: '修改时间 · 最早优先', value: 'time-asc' },
  { label: '名称 · 升序', value: 'name-asc' },
  { label: '名称 · 降序', value: 'name-desc' },
  { label: '大小 · 从大到小', value: 'size-desc' },
  { label: '大小 · 从小到大', value: 'size-asc' },
] as const;
const labels: Record<VideoSource, string> = {
  site: '已关联站点',
  qb_only: '仅 qB 任务',
  local: '无 qB 任务',
  unknown: '归属待核实',
};
const sourceTypes = { site: 'info', qb_only: 'success', local: 'default', unknown: 'warning' } as const;
const result = ref<VideoPage>();
const error = ref('');
const loading = ref(false);
const managerHash = ref('');
const coverRevision = ref(0);
const search = ref('');
const query = computed<VideoPageQuery>(() => {
  const size = Number(route.query.page_size);
  const limit = pageSizes.includes(size) ? size : pageSizes[0];
  const p = Number(route.query.page);
  return {
    q: typeof route.query.q === 'string' ? route.query.q : '',
    source: sourceOptions.find((v) => v.value === route.query.source)?.value ?? 'all',
    sort: sortOptions.find((v) => v.value === route.query.sort)?.value ?? 'time-desc',
    limit,
    offset: p > 0 && Number.isSafeInteger(p) && Number.isSafeInteger(p * limit) ? (p - 1) * limit : 0,
  };
});
const page = computed(() => query.value.offset / query.value.limit + 1);
const dates = new Intl.DateTimeFormat('zh-CN', { year: 'numeric', month: '2-digit', day: '2-digit' });
let controller: AbortController | undefined;
let timer: ReturnType<typeof setTimeout> | undefined;
let pending = false;

function change(patch: Partial<VideoPageQuery>, nextPage = 1) {
  clearTimeout(timer);
  const item = { ...query.value, q: search.value.trim(), ...patch };
  void router.replace({
    name: 'videos',
    query: {
      source: item.source !== 'all' ? item.source : undefined,
      q: item.q || undefined,
      sort: item.sort !== 'time-desc' ? item.sort : undefined,
      page: nextPage > 1 ? String(nextPage) : undefined,
      page_size: item.limit !== pageSizes[0] ? String(item.limit) : undefined,
    },
  });
}

function changeSearch(value: string) {
  search.value = value;
  clearTimeout(timer);
  timer = setTimeout(() => change({ q: value.trim() }), 300);
}

async function load(refresh = false, background = false) {
  if (route.name !== 'videos') return;
  if (background && controller) {
    pending = true;
    return;
  }
  controller?.abort();
  const current = new AbortController();
  controller = current;
  loading.value = !background || !result.value;
  error.value = '';
  try {
    const data = await api.videos(query.value, refresh, current.signal);
    if (current.signal.aborted) return;
    if (query.value.offset && query.value.offset >= data.total) {
      change({}, Math.max(1, Math.ceil(data.total / query.value.limit)));
      return;
    }
    result.value = data;
    if (refresh) coverRevision.value++;
  } catch (reason) {
    if (!current.signal.aborted) error.value = reason instanceof Error ? reason.message : '读取视频列表失败';
  } finally {
    if (current === controller) {
      loading.value = false;
      controller = undefined;
      if (pending) {
        pending = false;
        void load(false, true);
      }
    }
  }
}

function playbackURL(video: VideoItem) {
  const from = 'videos';
  if (video.library_kind === 'series' && video.library_id) {
    return router.resolve({
      name: 'playback-series',
      params: { series_id: video.library_id },
      query: { from, path: video.path },
    }).href;
  }
  if (video.qb_hash) {
    return router.resolve({
      name: 'playback-qb',
      params: { hash: video.qb_hash },
      query: { from, file: video.qb_file },
    }).href;
  }
  return router.resolve({ name: 'playback-file', query: { from, path: video.path } }).href;
}

watch(
  () => route.fullPath,
  () => {
    clearTimeout(timer);
    search.value = query.value.q;
    void load();
  },
  { immediate: true },
);
watch(
  () => props.revision,
  () => void load(false, true),
);
onBeforeUnmount(() => {
  narrowScreen.removeEventListener('change', updateScreen);
  clearTimeout(timer);
  pending = false;
  controller?.abort();
});
</script>

<template>
  <section class="view-stack video-catalog">
    <NCard :bordered="false">
      <header class="video-toolbar">
        <div class="video-filters">
          <NInput
            :value="search"
            clearable
            placeholder="搜索视频、种子或路径"
            aria-label="搜索全部视频"
            @update:value="changeSearch"
          >
            <template #prefix><NIcon :component="Search" /></template>
          </NInput>
          <NSelect
            :value="query.source"
            :options="[...sourceOptions]"
            aria-label="视频来源"
            @update:value="(source) => change({ source })"
          />
          <NSelect
            :value="query.sort"
            :options="[...sortOptions]"
            aria-label="视频排序"
            @update:value="(sort) => change({ sort })"
          />
          <NButton :loading="loading" secondary @click="load(true)" title="重新读取 qB 清单与媒体库缓存">
            <template #icon><NIcon :component="RefreshCw" /></template>刷新
          </NButton>
        </div>
        <span v-if="result" class="muted video-count">{{ result.total }} 个视频</span>
      </header>
    </NCard>
    <NAlert v-if="error" type="error" :bordered="false">{{ error }}</NAlert>
    <NAlert v-if="result?.warning" type="warning" :bordered="false">{{ result.warning }}</NAlert>
    <NSpin :show="loading">
      <div v-if="result?.items.length" class="video-grid">
        <article v-for="video in result.items" :key="video.path" class="video-card">
          <a
            class="video-open"
            :href="playbackURL(video)"
            :aria-label="'播放 ' + video.name"
            target="_blank"
            rel="noopener noreferrer"
          >
            <div class="media-poster">
              <MediaCover
                :key="'cover:' + video.cover_url + coverRevision"
                :src="video.cover_url"
                :alt="video.name"
                label="暂无封面"
              />
              <MediaCover
                v-if="video.thumbnail_url"
                :key="'frame:' + video.thumbnail_url + coverRevision"
                :src="video.thumbnail_url"
                :alt="video.name + ' 截图'"
                label="暂无截图"
              />
              <NIcon class="video-play" :component="Play" size="18" />
            </div>
            <div class="video-copy">
              <strong :title="video.path">{{ video.name }}</strong>
              <p class="muted" :title="video.torrent_title || video.qb_name || video.path">
                {{ video.torrent_title || video.qb_name || video.library_name || video.path }}
              </p>
            </div>
          </a>
          <div class="video-info">
            <NTag size="small" :bordered="false" :type="sourceTypes[video.source]">
              {{
                video.source === 'site'
                  ? resolveSiteName(video.site_id, props.sites) || labels.site
                  : labels[video.source]
              }}
            </NTag>
            <span>{{ formatByteSize(video.size) }}</span>
            <time :datetime="video.modified_at">{{ dates.format(new Date(video.modified_at)) }}</time>
            <NButton
              v-if="video.qb_hash"
              size="small"
              quaternary
              :aria-label="'管理文件 ' + video.name"
              title="管理 qB 文件"
              @click="managerHash = video.qb_hash"
            >
              <template #icon><NIcon :component="Files" /></template>
            </NButton>
          </div>
        </article>
      </div>
      <NCard v-else-if="!error" :bordered="false" class="video-empty">
        <NEmpty
          :description="
            loading
              ? '正在核对本地文件和 qB 清单…'
              : query.q || query.source !== 'all'
                ? '没有符合条件的视频'
                : '暂无视频。可在媒体库添加目录，或连接 qB 读取已下载的视频。'
          "
        >
          <template v-if="!loading" #extra>
            <div class="video-empty-actions">
              <NButton secondary size="small" @click="router.push({ name: 'libraries' })">媒体库</NButton>
              <NButton secondary size="small" @click="router.push({ name: 'settings-qbittorrent' })"
                >qBittorrent 设置</NButton
              >
            </div>
          </template>
        </NEmpty>
      </NCard>
    </NSpin>
    <NCard v-if="result && result.total > pageSizes[0]" :bordered="false">
      <div class="media-pagination">
        <NPagination
          :page="page"
          :page-size="query.limit"
          :item-count="result.total"
          :page-sizes="pageSizeOptions"
          :simple="mobile"
          :page-slot="5"
          :show-size-picker="!mobile"
          @update:page="(value) => change({}, value)"
          @update:page-size="(limit) => change({ limit })"
        />
        <NSelect
          v-if="mobile"
          :value="query.limit"
          :options="pageSizeOptions"
          aria-label="每页条数"
          @update:value="(limit) => change({ limit })"
        />
      </div>
    </NCard>
    <QBFileManager
      v-if="managerHash"
      :key="managerHash"
      :hash="managerHash"
      @close="managerHash = ''"
      @changed="load(false, true)"
    />
  </section>
</template>

<style scoped>
.video-toolbar,
.video-empty-actions,
.video-info {
  display: flex;
  align-items: center;
  flex-wrap: wrap;
  gap: 12px;
}
.video-toolbar {
  justify-content: space-between;
}
.video-count {
  font-size: 13px;
}
.video-filters {
  flex: 1 1 640px;
  max-width: 810px;
  display: grid;
  grid-template-columns: minmax(170px, 1fr) 174px 200px auto;
  gap: 10px;
}
.video-grid {
  display: grid;
  grid-template-columns: repeat(auto-fill, minmax(min(265px, 100%), 1fr));
  gap: 16px;
}
.video-card {
  display: flex;
  flex-direction: column;
  overflow: hidden;
  min-width: 0;
  background: #fff;
  border-radius: 8px;
  border: 1px solid #e0e6ef;
}
.video-open {
  display: block;
  color: inherit;
  text-decoration: none;
  flex: 1;
}
.video-open:hover strong,
.video-open:focus-visible strong {
  color: #1d4ed8;
}
.video-open:focus-visible {
  outline: 2px solid #2563eb;
  outline-offset: -2px;
}
.media-poster {
  grid-template-columns: minmax(0, 1fr);
  grid-template-rows: minmax(0, 1fr);
  aspect-ratio: 16/9;
  border: none;
  border-radius: 0;
}
.media-poster:has(> img:not(.cover-loading) + img:not(.cover-loading)) {
  grid-template-columns: minmax(0, 35fr) minmax(0, 65fr);
}
@media (hover: hover) and (pointer: fine) {
  .media-poster {
    transition: grid-template-columns 0.2s ease;
  }
  .video-open:hover .media-poster:has(> img:not(.cover-loading) + img:not(.cover-loading)) {
    grid-template-columns: minmax(0, 0fr) minmax(0, 100fr);
  }
}
/* 任一图片失败时让可用图片占满，两张都失败时只保留一个占位。 */
.media-poster:has(> img) > :deep(.media-poster-placeholder),
.media-poster > :deep(.media-poster-placeholder + .media-poster-placeholder) {
  display: none;
}
.video-play {
  position: absolute;
  right: 12px;
  bottom: 12px;
  padding: 8px;
  color: white;
  background: #2563eb;
  border-radius: 50%;
  box-sizing: content-box;
}
.video-copy {
  padding: 12px 14px 8px;
}
.video-copy strong {
  color: #101828;
  font-size: 15px;
  line-height: 1.45;
  display: -webkit-box;
  -webkit-line-clamp: 2;
  -webkit-box-orient: vertical;
  overflow: hidden;
  overflow-wrap: anywhere;
}
.video-copy p {
  font-size: 13px;
  margin: 5px 0 0;
  white-space: nowrap;
  overflow: hidden;
  text-overflow: ellipsis;
}
.video-info {
  padding: 0 14px 12px;
  gap: 8px;
  color: #667085;
  font-size: 12px;
  min-height: 28px;
}
.video-info .n-button {
  margin-left: auto;
}
.video-info .n-tag {
  max-width: 45%;
  overflow: hidden;
}
.video-info :deep(.n-tag__content) {
  overflow: hidden;
  text-overflow: ellipsis;
}
.video-empty-actions {
  justify-content: center;
}
.video-empty {
  padding: 24px 0;
}
@media (max-width: 960px) {
  .video-filters {
    grid-template-columns: minmax(0, 1fr) minmax(0, 1.2fr) auto;
  }
  .video-filters > .n-input {
    grid-column: 1/-1;
  }
}
@media (max-width: 560px) {
  .video-filters {
    grid-template-columns: minmax(0, 1fr) auto;
  }
  .video-filters > .n-select {
    grid-column: 1/-1;
  }
  .video-filters > .n-input {
    grid-column: 1;
  }
  .video-filters > .n-button {
    grid-column: 2;
    grid-row: 1;
  }
  .video-catalog :deep(.n-pagination) {
    flex-wrap: wrap;
    row-gap: 8px;
  }
}
</style>
