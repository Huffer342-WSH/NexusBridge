<!-- 播放视图负责实时选集、媒体画布、简介和其他可播放种子。 -->
<script setup lang="ts">
import { ExternalLink, File, Film, Folder, Image, Music2, Paperclip, Play, RefreshCw } from '@lucide/vue';
import { computed, nextTick, onMounted, onBeforeUnmount, ref, watch } from 'vue';
import { NAlert, NButton, NCard, NEmpty, NIcon, NResult, NSpace, NSpin, NTabPane, NTabs, NTag } from 'naive-ui';
import { useRoute, useRouter } from 'vue-router';
import { api } from '../api';
import type {
  QBFileAction,
  PlaybackContext,
  PlaybackMedia,
  PlaybackMediaType,
  PlaybackTorrent,
  FileBrowseResult,
  FileEntry,
  SeriesVideo,
} from '../types';
import { siteCoverURL } from '../utils/cover';
import { formatByteSize } from '../utils/format';
import QBDeleteButton from './QBDeleteButton.vue';
import QBFileManager from './QBFileManager.vue';
import MediaThumbnail from './MediaThumbnail.vue';
import MediaCover from './MediaCover.vue';
import MediaCanvas from './player/MediaCanvas.vue';
import FilePickerDialog from './FilePickerDialog.vue';

const route = useRoute();
const router = useRouter();
const loading = ref(true);
const updating = ref(false);
const error = ref('');
const otherError = ref('');
const playback = ref<PlaybackContext | null>(null);
const titleElement = ref<HTMLElement>();
const titleExpanded = ref(false);
const titleClipped = ref(false);

// 实际排版超过两行才显示展开入口，切换播放内容时恢复折叠。
watch(
  [titleElement, () => playback.value?.title],
  ([element], _, onCleanup) => {
    titleExpanded.value = false;
    titleClipped.value = false;
    if (!element) return;
    const observer = new ResizeObserver(() => {
      if (!titleExpanded.value) titleClipped.value = element.scrollHeight > element.clientHeight + 1;
    });
    observer.observe(element);
    onCleanup(() => observer.disconnect());
  },
  { flush: 'post' },
);

const otherTorrents = ref<PlaybackTorrent[]>([]);
const selectedIndex = ref<number | null>(null);
const playerError = ref('');
const autoplayBlocked = ref(false);
const mediaTab = ref('episodes');
const directory = ref<FileBrowseResult | null>(null);
const directoryLoading = ref(false);
const directoryError = ref('');
const deleteLoading = ref(false);
const deleteError = ref('');
const filesOpen = ref(false);
const fileBusy = ref(false);
const releasing = ref(false);
const checking = computed(() => /^(checking|moving)/i.test(playback.value?.qb_status?.state ?? ''));
const deletedQB = ref<{ deleteFiles: boolean } | null>(null);
const subtitlePickerOpen = ref(false);
const subtitleSaving = ref(false);
const subtitleError = ref('');
let generation = 0;
let pollTimer: number | undefined;
let skipNextRouteLoad = false;
let preserveDirectoryOnNextLoad = false;

const siteID = computed(() => routeParam('site_id'));
const torrentID = computed(() => routeParam('torrent_id'));
const qbHash = computed(() => routeParam('hash'));
const seriesID = computed(() => routeParam('series_id'));
const routeFileName = computed(() => routeQuery('file'));
const routeFilePath = computed(() => routeQuery('path'));
const currentFile = computed(() => playback.value?.files.find((item) => item.index === selectedIndex.value) ?? null);
const coverURL = computed(() => {
  const torrent = playback.value?.torrent;
  if (torrent) return siteCoverURL(torrent);
  const hash = playback.value?.qb_hash;
  return hash ? `/api/qb/torrents/${encodeURIComponent(hash)}/cover` : '';
});
const description = computed(() => {
  const torrent = playback.value?.torrent;
  if (!torrent) {
    if (playback.value?.source === 'qb') return '该文件来自 qB 任务，但没有匹配到数据库种子详情。';
    return '该文件没有匹配到 qB 任务或数据库种子，仅提供本机源文件播放。';
  }
  return torrent.detail_description?.trim() || torrent.description?.trim() || torrent.subtitle?.trim() || '暂无简介';
});
const hasActiveDownloads = computed(
  () => playback.value?.files.some((item) => item.selected && item.progress < 1) ?? false,
);
const seriesEpisodeTitles = computed(() => analyzeSeriesEpisodeTitles(playback.value?.series_files ?? []));

function routeParam(name: string) {
  const value = route.params[name];
  return Array.isArray(value) ? (value[0] ?? '') : String(value ?? '');
}

function routeQuery(name: string) {
  const value = route.query[name];
  return Array.isArray(value) ? (value[0] ?? '') : String(value ?? '');
}

function mediaLabel(type: PlaybackMediaType) {
  if (type === 'video') return '视频';
  if (type === 'audio') return '音频';
  return '图片';
}

function mediaIcon(type: PlaybackMediaType) {
  if (type === 'video') return Film;
  if (type === 'audio') return Music2;
  return Image;
}

function baseName(name: string) {
  return name.split(/[\\/]/).pop() || name;
}

function seriesEpisodeTitle(file: SeriesVideo) {
  return seriesEpisodeTitles.value.get(file.path) ?? '';
}

function analyzeSeriesEpisodeTitles(files: SeriesVideo[]) {
  const result = new Map<string, string>();
  const groups = new Map<string, SeriesVideo[]>();
  for (const file of files) {
    if (!file.episode_label || file.episode_number === undefined) continue;
    const normalized = file.relative_path.replaceAll('\\', '/');
    const separator = normalized.lastIndexOf('/');
    const parent = separator >= 0 ? normalized.slice(0, separator).toLowerCase() : '';
    const key = `${file.directory_path.toLowerCase()}\u0000${parent}`;
    groups.set(key, [...(groups.get(key) ?? []), file]);
  }
  for (const group of groups.values()) {
    if (group.length < 2) continue;
    const sources = group.map((file) => episodeTitleSource(file));
    const outsideTokens = sources.map((source) => source.outside.split(/\s+/).filter(Boolean));
    const prefixLength = commonTokenPrefix(outsideTokens);
    const suffixLength = commonTokenSuffix(outsideTokens, prefixLength);
    const repeatedThreshold = Math.ceil(group.length * 0.7);
    const bracketCounts = new Map<string, number>();
    for (const source of sources) {
      for (const bracket of new Set(source.brackets.map(normalizeTitleFragment).filter(Boolean))) {
        bracketCounts.set(bracket, (bracketCounts.get(bracket) ?? 0) + 1);
      }
    }
    for (const [index, source] of sources.entries()) {
      const end = source.outsideTokens.length - suffixLength;
      const outside = cleanTitleFragment(
        source.outsideTokens.slice(prefixLength, Math.max(prefixLength, end)).join(' '),
      );
      const uniqueBrackets = source.brackets.filter((bracket) => {
        const normalized = normalizeTitleFragment(bracket);
        return (
          normalized && (bracketCounts.get(normalized) ?? 0) < repeatedThreshold && meaningfulTitleFragment(bracket)
        );
      });
      const pieces = [outside, ...uniqueBrackets.map(cleanTitleFragment)].filter(
        (piece, pieceIndex, all) => meaningfulTitleFragment(piece) && all.indexOf(piece) === pieceIndex,
      );
      if (pieces.length) result.set(group[index].path, pieces.join(' · '));
    }
  }
  return result;
}

function episodeTitleSource(file: SeriesVideo) {
  const stem = file.name.replace(/\.[^.]+$/, '');
  const brackets = [...stem.matchAll(/\[([^\]]*)\]|【([^】]*)】/g)].map((match) => match[1] || match[2] || '');
  const outside = removeEpisodeMarker(stem.replace(/\[[^\]]*\]|【[^】]*】/g, ' '), file);
  return {
    outside: outside.replace(/\s+/g, ' ').trim(),
    outsideTokens: outside.replace(/\s+/g, ' ').trim().split(/\s+/).filter(Boolean),
    brackets: brackets.map((bracket) => removeEpisodeMarker(bracket, file)).filter(Boolean),
  };
}

function removeEpisodeMarker(value: string, file: SeriesVideo) {
  const number = file.episode_number;
  if (number === undefined) return value;
  return value
    .replace(/\d+/g, (token) => (Number.parseInt(token, 10) === number ? ' ' : token))
    .replace(/\bv\d+\b/gi, ' ');
}

function commonTokenPrefix(values: string[][]) {
  const shortest = Math.min(...values.map((value) => value.length));
  let length = 0;
  while (
    length < shortest &&
    values.every((value) => value[length].localeCompare(values[0][length], undefined, { sensitivity: 'base' }) === 0)
  ) {
    length++;
  }
  return length;
}

function commonTokenSuffix(values: string[][], prefixLength: number) {
  const shortest = Math.min(...values.map((value) => value.length));
  let length = 0;
  while (
    length < shortest - prefixLength &&
    values.every(
      (value) =>
        value[value.length - 1 - length].localeCompare(values[0][values[0].length - 1 - length], undefined, {
          sensitivity: 'base',
        }) === 0,
    )
  ) {
    length++;
  }
  return length;
}

function normalizeTitleFragment(value: string) {
  return cleanTitleFragment(value).toLocaleLowerCase();
}

function cleanTitleFragment(value: string) {
  return value
    .replace(/^[\s\-_.·:：]+|[\s\-_.·:：]+$/g, '')
    .replace(/\s+/g, ' ')
    .trim();
}

function meaningfulTitleFragment(value: string) {
  const cleaned = cleanTitleFragment(value);
  if (cleaned.length < 2 || !/\p{L}/u.test(cleaned)) return false;
  if (/^[a-f\d]{6,}$/i.test(cleaned.replace(/\s+/g, ''))) return false;
  return !/(?:2160|1080|720|480)[pi]?|web[- ]?dl|webrip|bluray|bdrip|hevc|avc|x26[45]|10bit|aac|flac|srt|ass|chs|cht/i.test(
    cleaned,
  );
}

function formatProgress(progress: number) {
  return `${Math.max(0, Math.min(100, progress * 100)).toFixed(progress >= 1 ? 0 : 1)}%`;
}

function formatDate(value?: string) {
  if (!value) return '时间未知';
  const date = new Date(value);
  return Number.isNaN(date.getTime()) ? value : date.toLocaleString();
}

function applyManifest(next: PlaybackContext, keepSelection: boolean) {
  const previous = keepSelection ? selectedIndex.value : null;
  playback.value = next;
  if (!keepSelection && next.series) mediaTab.value = 'series';
  else if (!keepSelection && next.source === 'file') mediaTab.value = 'files';
  const retained = previous == null ? undefined : next.files.find((item) => item.index === previous && item.available);
  selectedIndex.value = retained?.index ?? next.current_file_index ?? next.default_file_index ?? null;
  const file = next.files.find((f) => f.index === selectedIndex.value);
  if (next.qb_hash && file?.available && !next.series) {
    try {
      localStorage.setItem('nexusbridge.last-file.' + next.qb_hash, file.name);
    } catch {
      /* 不影响播放。 */
    }
  }
  if (!keepSelection && next.qb_hash && !file && !next.series) filesOpen.value = true;
  document.title = `${next.title} - NexusBridge`;
}

async function browsePlaybackDirectory(path: string) {
  if (!path || directoryLoading.value) return;
  directoryLoading.value = true;
  directoryError.value = '';
  try {
    directory.value = await api.browseFiles(path);
  } catch (reason) {
    directoryError.value = reason instanceof Error ? reason.message : '目录读取失败';
  } finally {
    directoryLoading.value = false;
  }
}

// 规范化播放地址、切换文件时一起保留返回入口，不把页面来源当作选集变化。
function playbackQuery(selection: Record<string, string> = {}) {
  return route.query.from === 'videos' ? { from: 'videos', ...selection } : selection;
}

function playbackRoute(next: PlaybackContext, retainSeries = true) {
  if (retainSeries && next.series) {
    return {
      name: 'playback-series',
      params: { series_id: next.series.id },
      query: playbackQuery(next.current_path ? { path: next.current_path } : {}),
    };
  }
  const file = next.files.find((item) => item.index === next.current_file_index)?.name;
  if (next.source === 'torrent' && next.torrent) {
    return {
      name: 'playback',
      params: { site_id: next.torrent.site_id, torrent_id: next.torrent.id },
      query: playbackQuery(file ? { file } : {}),
    };
  }
  if (next.source === 'qb' && next.qb_hash) {
    return {
      name: 'playback-qb',
      params: { hash: next.qb_hash },
      query: playbackQuery(file ? { file } : {}),
    };
  }
  return { name: 'playback-file', query: playbackQuery({ path: next.current_path }) };
}

async function normalizePlaybackURL(next: PlaybackContext) {
  const target = playbackRoute(next);
  if (router.resolve(target).fullPath === route.fullPath) return;
  skipNextRouteLoad = true;
  await router.replace(target);
}

async function refreshManifest(token: number, keepSelection: boolean, preserveDirectory = false) {
  let next: PlaybackContext;
  if (route.name === 'playback-series') {
    next = await api.getSeriesPlayback(seriesID.value, routeFilePath.value);
  } else if (route.name === 'playback-file') {
    next = await api.getFilePlayback(routeFilePath.value);
  } else if (route.name === 'playback-qb') {
    next = await api.getQBPlayback(qbHash.value, routeFileName.value);
  } else {
    next = await api.getTorrentPlayback(siteID.value, torrentID.value, routeFileName.value);
  }
  if (token !== generation) return;
  applyManifest(next, keepSelection);
  if (!keepSelection && !preserveDirectory && next.current_directory) {
    await browsePlaybackDirectory(next.current_directory);
  }
  if (!keepSelection) await normalizePlaybackURL(next);
}

function schedulePolling(token: number) {
  if (pollTimer) window.clearTimeout(pollTimer);
  if (
    (!hasActiveDownloads.value && !checking.value) ||
    playback.value?.series ||
    document.hidden ||
    fileBusy.value ||
    releasing.value
  )
    return;
  pollTimer = window.setTimeout(async () => {
    try {
      await refreshManifest(token, true);
    } catch {
      // 页面已有清单可继续使用，轮询失败不覆盖当前播放状态。
    }
    if (token === generation) schedulePolling(token);
  }, 5000);
}

async function loadPlayback() {
  const token = ++generation;
  const hadPlayback = playback.value !== null;
  const preserveDirectory = preserveDirectoryOnNextLoad;
  preserveDirectoryOnNextLoad = false;
  if (pollTimer) window.clearTimeout(pollTimer);
  loading.value = !hadPlayback;
  updating.value = hadPlayback;
  error.value = '';
  otherError.value = '';
  playerError.value = '';
  autoplayBlocked.value = false;

  try {
    await refreshManifest(token, false, preserveDirectory);
    if (token !== generation) return;
    loading.value = false;
    updating.value = false;
    schedulePolling(token);
  } catch (reason) {
    if (token !== generation) return;
    const message = reason instanceof Error ? reason.message : '播放清单加载失败';
    if (hadPlayback) playerError.value = `切换媒体失败：${message}`;
    else error.value = message;
    loading.value = false;
    updating.value = false;
    return;
  }

  if ((playback.value as PlaybackContext | null)?.source === 'file') {
    otherTorrents.value = [];
    return;
  }

  try {
    const currentPlayback = playback.value as PlaybackContext | null;
    const items = await api.getPlaybackTorrents(
      currentPlayback?.torrent?.site_id ?? '',
      currentPlayback?.torrent?.id ?? '',
      20,
    );
    if (token === generation) otherTorrents.value = items;
  } catch (reason) {
    if (token === generation) {
      otherError.value = reason instanceof Error ? reason.message : '其他种子加载失败';
    }
  }
}

async function selectFile(file: PlaybackMedia) {
  if (!file.available) return;
  playerError.value = '';
  autoplayBlocked.value = false;
  const context = playback.value;
  if (!context) return;
  const target = playbackRoute({ ...context, current_file_index: file.index }, false);
  if (router.resolve(target).fullPath !== route.fullPath) await router.push(target);
}

async function selectSeriesFile(file: SeriesVideo) {
  const context = playback.value;
  if (!context?.series || !file.available || file.path === context.current_path) return;
  playerError.value = '';
  autoplayBlocked.value = false;
  try {
    await api.selectSeriesVideo(context.series.id, { path: file.path });
    preserveDirectoryOnNextLoad = true;
    await router.push({
      name: 'playback-series',
      params: { series_id: context.series.id },
      query: playbackQuery({ path: file.path }),
    });
  } catch (reason) {
    playerError.value = reason instanceof Error ? reason.message : '剧集选集切换失败';
  }
}

async function openDirectoryEntry(file: FileEntry) {
  if (file.is_dir) {
    await browsePlaybackDirectory(file.path);
    return;
  }
  if (file.media_type && file.path !== playback.value?.current_path) {
    preserveDirectoryOnNextLoad = true;
    await router.push({ name: 'playback-file', query: playbackQuery({ path: file.path }) });
  }
}

async function openOther(torrent: PlaybackTorrent) {
  await router.push({
    name: 'playback',
    params: { site_id: torrent.site_id, torrent_id: torrent.id },
    query: playbackQuery(),
  });
  window.scrollTo({ top: 0, behavior: 'smooth' });
}

async function selectExternalSubtitle(path: string) {
  const videoPath = playback.value?.current_path ?? '';
  if (!videoPath || subtitleSaving.value) return;
  subtitleSaving.value = true;
  subtitleError.value = '';
  try {
    await api.savePlaybackExternalSubtitle(videoPath, path);
    subtitlePickerOpen.value = false;
    await refreshManifest(generation, true, true);
  } catch (reason) {
    subtitleError.value = reason instanceof Error ? reason.message : '外挂字幕保存失败';
  } finally {
    subtitleSaving.value = false;
  }
}

async function removeExternalSubtitle() {
  const videoPath = playback.value?.current_path ?? '';
  if (!videoPath || subtitleSaving.value) return;
  subtitleSaving.value = true;
  subtitleError.value = '';
  try {
    await api.deletePlaybackExternalSubtitle(videoPath);
    await refreshManifest(generation, true, true);
  } catch (reason) {
    subtitleError.value = reason instanceof Error ? reason.message : '外挂字幕关联删除失败';
  } finally {
    subtitleSaving.value = false;
  }
}

async function releaseFile(ids: number[]) {
  if (currentFile.value && ids.includes(currentFile.value.index)) {
    releasing.value = true;
    if (pollTimer) window.clearTimeout(pollTimer);
    await nextTick();
  }
}

async function reloadFiles() {
  const token = ++generation;
  if (pollTimer) window.clearTimeout(pollTimer);
  try {
    await refreshManifest(token, true);
    if (token !== generation) return;
    if (playback.value && !playback.value.series) await normalizePlaybackURL(playback.value);
    if (directory.value) await browsePlaybackDirectory(directory.value.path);
  } catch (reason) {
    playerError.value = String(reason);
  } finally {
    releasing.value = false;
    if (token === generation) schedulePolling(token);
  }
}

function resumeFiles() {
  if (
    !document.hidden &&
    playback.value?.qb_hash &&
    !filesOpen.value &&
    !fileBusy.value &&
    !loading.value &&
    !updating.value &&
    !deletedQB.value
  )
    void reloadFiles();
}
onMounted(() => document.addEventListener('visibilitychange', resumeFiles));

async function changeFile(file: PlaybackMedia, action: QBFileAction, priority?: number) {
  const context = playback.value;
  if (!context?.qb_hash || checking.value || fileBusy.value) return;
  if (action === 'delete') {
    const last =
      file.media_type === 'video' &&
      !context.files.some((f) => f.index !== file.index && f.media_type === 'video' && f.available);
    if (
      last &&
      window.confirm('这是最后一个可播放视频。是否改为删除整个任务和全部文件？选择取消后可单独处理此文件。')
    ) {
      if (window.confirm('确认永久删除整个任务及其全部文件，包括字幕和封面？')) await deleteQBTask(true);
      return;
    }
    if ((last || file.index !== selectedIndex.value) && !window.confirm('确认永久删除此文件并取消下载？\n' + file.name))
      return;
  }
  fileBusy.value = true;
  deleteError.value = '';
  try {
    if (action === 'delete') await releaseFile([file.index]);
    await api.updateQBFiles(context.qb_hash, action, [
      { index: file.index, name: file.name, size: file.size, priority },
    ]);
  } catch (e) {
    deleteError.value = e instanceof Error ? e.message : String(e);
  } finally {
    fileBusy.value = false;
    await reloadFiles();
  }
}

/** 删除当前播放内容对应的 qB 任务，并停止继续读取已经失效的播放清单。 */
async function deleteQBTask(deleteFiles: boolean) {
  const hash = playback.value?.qb_hash?.trim() ?? '';
  if (!hash || deleteLoading.value) {
    deleteError.value = '当前播放内容没有可删除的 qB 任务 hash。';
    return;
  }
  deleteLoading.value = true;
  deleteError.value = '';
  try {
    if (deleteFiles && currentFile.value) await releaseFile([currentFile.value.index]);
    await api.deleteQBTorrent(hash, deleteFiles);
    generation++;
    if (pollTimer) window.clearTimeout(pollTimer);
    deletedQB.value = { deleteFiles };
  } catch (reason) {
    deleteError.value = reason instanceof Error ? reason.message : '删除 qB 任务失败';
  } finally {
    deleteLoading.value = false;
    releasing.value = false;
  }
}

watch(
  () => route.fullPath,
  () => {
    if (skipNextRouteLoad) {
      skipNextRouteLoad = false;
      return;
    }
    filesOpen.value = false;
    void loadPlayback();
  },
  { immediate: true },
);
onBeforeUnmount(() => {
  document.removeEventListener('visibilitychange', resumeFiles);
  generation++;
  if (pollTimer) window.clearTimeout(pollTimer);
});
</script>

<template>
  <section class="playback-view">
    <div v-if="loading" class="playback-loading">
      <NSpin size="large" />
      <span>正在识别媒体和文件归属…</span>
    </div>

    <NAlert v-else-if="error" type="error" :bordered="false" class="playback-page-error">
      <div class="playback-error-content">
        <span>{{ error }}</span>
        <NButton secondary size="small" @click="loadPlayback">
          <template #icon><NIcon :component="RefreshCw" /></template>
          重试
        </NButton>
      </div>
    </NAlert>

    <NResult
      v-else-if="deletedQB"
      status="success"
      title="qB 任务已删除"
      :description="deletedQB.deleteFiles ? 'qBittorrent 已同时删除下载文件。' : '下载文件已保留。'"
    >
      <template #footer>
        <NButton type="primary" @click="router.replace({ name: route.query.from === 'videos' ? 'videos' : 'media' })">{{
          route.query.from === 'videos' ? '返回全部视频' : '返回站点'
        }}</NButton>
      </template>
    </NResult>

    <template v-else-if="playback">
      <main class="playback-main">
        <div class="playback-primary">
          <div class="playback-stage">
            <div v-if="updating" class="playback-updating">
              <NSpin size="small" />
              <span>正在切换…</span>
            </div>
            <MediaCanvas
              v-if="currentFile && !releasing"
              :media="currentFile"
              :poster="coverURL"
              :title="playback.title"
              @error="playerError = $event"
              @autoplay-blocked="autoplayBlocked = true"
            />
            <NEmpty v-else description="当前没有已下载数据可供浏览器尝试播放" />
          </div>

          <NAlert v-if="currentFile && currentFile.progress < 1" type="warning" :bordered="false">
            该文件尚未下载完成。浏览器可以尝试读取已有数据，但跳转到缺失片段时可能停止或报错。
          </NAlert>
          <NAlert v-if="autoplayBlocked" type="info" :bordered="false">
            浏览器阻止了自动播放，请在播放器中点击播放。
          </NAlert>
          <NAlert v-if="playerError" type="error" :bordered="false">{{ playerError }}</NAlert>

          <NCard :bordered="false" class="playback-description">
            <div class="playback-title-row">
              <h1 ref="titleElement" :class="{ 'is-clamped': !titleExpanded }">{{ playback.title }}</h1>
              <div class="playback-meta">
                <p class="muted">
                  <template v-if="playback.torrent">
                    {{ playback.torrent.site_id }}
                    <template v-if="playback.torrent.published_at">
                      · {{ formatDate(playback.torrent.published_at) }}
                    </template>
                  </template>
                  <template v-else-if="playback.source === 'qb'">qB 任务 · {{ playback.qb_hash }}</template>
                  <template v-else>本机文件</template>
                </p>
                <NTag size="small" v-if="playback.torrent?.category" type="info">{{ playback.torrent.category }}</NTag>
                <NTag size="small" v-if="playback.qb_status">{{ playback.qb_status.state || 'qB 已关联' }}</NTag>
                <NTag size="small" v-if="currentFile" :type="currentFile.complete ? 'success' : 'warning'">
                  {{ mediaLabel(currentFile.media_type) }} · {{ formatByteSize(currentFile.size) }}
                </NTag>
                <NTag size="small" v-if="currentFile?.subtitles?.length" type="info">
                  字幕 · {{ currentFile.subtitles.length }}
                </NTag>
                <NButton
                  v-if="titleClipped"
                  text
                  type="primary"
                  size="small"
                  :aria-expanded="titleExpanded"
                  @click="titleExpanded = !titleExpanded"
                >
                  {{ titleExpanded ? '收起标题' : '展开标题' }}
                </NButton>
              </div>
            </div>
            <NSpace v-if="playback.torrent?.detail_url || playback.qb_hash" size="small" align="center">
              <NButton
                v-if="playback.torrent?.detail_url"
                tag="a"
                :href="playback.torrent.detail_url"
                target="_blank"
                rel="noopener noreferrer"
                secondary
              >
                <template #icon><NIcon :component="ExternalLink" /></template>
                查看来源
              </NButton>
              <NButton v-if="playback.qb_hash" secondary :disabled="fileBusy || deleteLoading" @click="filesOpen = true"
                >管理文件</NButton
              >
              <QBDeleteButton
                v-if="playback.qb_hash"
                :loading="deleteLoading || fileBusy || checking"
                :file-count="playback.qb_file_count"
                :current-file="(playback.qb_file_count ?? 0) > 1 && !!currentFile"
                @remove-file="currentFile && changeFile(currentFile, 'delete')"
                :error="deleteError"
                @confirm="deleteQBTask"
              />
            </NSpace>
            <p v-if="currentFile" class="current-media-name">{{ currentFile.name }}</p>
            <div v-if="currentFile?.media_type === 'video'" class="external-subtitle-row">
              <div class="external-subtitle-copy">
                <NIcon :component="Paperclip" />
                <span v-if="playback.external_subtitle" :title="playback.external_subtitle.subtitle_path">
                  {{ playback.external_subtitle.subtitle_path }}
                  <small v-if="!playback.external_subtitle.available"> · 文件暂不可用</small>
                </span>
                <span v-else class="muted">未指定外挂字幕</span>
              </div>
              <NSpace>
                <NButton size="small" secondary :loading="subtitleSaving" @click="subtitlePickerOpen = true">
                  {{ playback.external_subtitle ? '更换字幕' : '选择字幕' }}
                </NButton>
                <NButton
                  v-if="playback.external_subtitle"
                  size="small"
                  tertiary
                  type="error"
                  :loading="subtitleSaving"
                  @click="removeExternalSubtitle"
                >
                  移除关联
                </NButton>
              </NSpace>
            </div>
            <div v-if="currentFile?.subtitles?.length" class="subtitle-management-list">
              <div
                v-for="subtitle in currentFile.subtitles"
                :key="`${subtitle.external ? 'external' : 'embedded'}:${subtitle.track_id}`"
                class="subtitle-management-item"
              >
                <span :title="subtitle.label">{{ subtitle.label }}</span>
                <NSpace size="small">
                  <NTag size="small" :type="subtitle.external ? 'success' : 'info'">
                    {{ subtitle.external ? '外挂' : 'MKV 内嵌' }}
                  </NTag>
                  <NTag size="small">{{ subtitle.codec.toUpperCase() }}</NTag>
                  <NTag v-if="subtitle.rich_url" size="small" type="warning">ASS 富样式</NTag>
                </NSpace>
              </div>
              <small class="muted">播放时可在播放器设置中的“字幕”切换轨道、关闭字幕或调整时间偏移。</small>
            </div>
            <NAlert v-if="subtitleError" type="error" :bordered="false">{{ subtitleError }}</NAlert>
            <p v-if="playback.source !== 'file'" class="playback-summary">{{ description }}</p>
          </NCard>
        </div>

        <aside class="playback-sidebar">
          <NCard :bordered="false" class="playback-panel media-browser-panel">
            <NTabs v-model:value="mediaTab" type="line" animated>
              <NTabPane v-if="playback.series" name="series">
                <template #tab>
                  <span>选集</span>
                  <NTag size="small">
                    {{ playback.series.available_video_count }} / {{ playback.series.video_count }}
                  </NTag>
                </template>
                <NAlert
                  v-if="playback.series.scan_errors.length"
                  type="warning"
                  :bordered="false"
                  class="series-playback-alert"
                >
                  部分目录暂时不可读，已保留上次扫描到的文件。
                </NAlert>
                <div class="series-selection-heading">
                  <strong>{{ playback.series.name }}</strong>
                  <small v-if="playback.series.episode_number_detection">已启用自动集数识别</small>
                </div>
                <div v-if="playback.series_files?.length" class="episode-list">
                  <button
                    v-for="file in playback.series_files"
                    :key="file.path"
                    type="button"
                    class="episode-item"
                    :class="{
                      active: file.path === playback.current_path,
                      disabled: !file.available,
                    }"
                    :disabled="!file.available"
                    @click="selectSeriesFile(file)"
                  >
                    <MediaThumbnail :src="file.thumbnail_url" :alt="`${file.name} 缩略图`" media-type="video" />
                    <span class="episode-copy">
                      <strong class="series-episode-title" :title="file.name">
                        <span v-if="file.episode_label" class="series-episode-label">{{ file.episode_label }}</span>
                        <span v-if="seriesEpisodeTitle(file)">{{ seriesEpisodeTitle(file) }}</span>
                        <span v-else-if="!file.episode_label">{{ file.name }}</span>
                      </strong>
                      <small :title="file.path">
                        {{ formatByteSize(file.size) }}
                        <template v-if="!file.available"> · 目录不可用</template>
                      </small>
                    </span>
                    <NIcon v-if="file.available" :component="Play" size="17" />
                  </button>
                </div>
                <NEmpty v-else description="剧集中没有扫描到支持的视频" />
              </NTabPane>

              <NTabPane v-if="playback.source !== 'file'" name="episodes">
                <template #tab>
                  <span>种子文件</span>
                  <NTag size="small"
                    >{{ playback.files.filter((f) => f.complete && f.available).length }} /
                    {{ playback.files.length }}</NTag
                  >
                </template>
                <div v-if="playback.files.length" class="episode-list">
                  <div v-for="file in playback.files" :key="file.index">
                    <button
                      type="button"
                      class="episode-item"
                      :class="{
                        active: file.index === selectedIndex,
                        disabled: !file.available,
                      }"
                      :disabled="!file.available"
                      @click="selectFile(file)"
                    >
                      <MediaThumbnail
                        v-if="file.media_type === 'video' || file.media_type === 'image'"
                        :src="file.thumbnail_url"
                        :alt="`${baseName(file.name)} 缩略图`"
                        :media-type="file.media_type"
                      />
                      <NIcon v-else :component="mediaIcon(file.media_type)" size="18" />
                      <span class="episode-copy">
                        <strong>{{ baseName(file.name) }}</strong>
                        <small>
                          {{ mediaLabel(file.media_type) }} · {{ formatByteSize(file.size) }} ·
                          {{
                            checking
                              ? '正在校验或移动'
                              : file.complete && !file.available
                                ? '文件缺失'
                                : file.selected
                                  ? formatProgress(file.progress)
                                  : '未选择下载'
                          }}
                        </small>
                        <span class="episode-progress">
                          <i :style="{ width: `${Math.max(0, Math.min(100, file.progress * 100))}%` }" />
                        </span>
                      </span>
                      <NIcon v-if="file.available" :component="Play" size="17" />
                    </button>
                    <NSpace v-if="playback.qb_hash && !checking" justify="end" size="small">
                      <NButton
                        v-if="file.complete && !file.available"
                        size="tiny"
                        :disabled="fileBusy"
                        @click="changeFile(file, 'redownload', 1)"
                        >重新下载</NButton
                      >
                      <NButton
                        v-else-if="!file.selected"
                        size="tiny"
                        :disabled="fileBusy"
                        @click="changeFile(file, 'download', 1)"
                        >开始下载</NButton
                      >
                      <template v-else-if="!file.complete">
                        <NButton
                          size="tiny"
                          :disabled="fileBusy"
                          @click="changeFile(file, 'priority', file.priority === 7 ? 1 : 7)"
                          >{{ file.priority === 7 ? '恢复正常优先级' : '最高优先级' }}</NButton
                        >
                        <NButton size="tiny" :disabled="fileBusy" @click="changeFile(file, 'priority', 0)"
                          >取消下载</NButton
                        >
                      </template>
                      <NButton
                        v-if="file.complete && file.available && (playback.qb_file_count ?? 0) > 1"
                        size="tiny"
                        type="error"
                        secondary
                        :disabled="fileBusy"
                        @click="changeFile(file, 'delete')"
                        >删除此文件</NButton
                      >
                    </NSpace>
                  </div>
                </div>
                <NEmpty v-else description="种子中没有支持的图片、视频或音频" />
              </NTabPane>

              <NTabPane name="files">
                <template #tab>
                  <span>浏览</span>
                  <NTag size="small">{{ directory?.entries.length ?? 0 }}</NTag>
                </template>
                <p class="directory-path" :title="directory?.path">{{ directory?.path }}</p>
                <NAlert v-if="directoryError" type="warning" :bordered="false">{{ directoryError }}</NAlert>
                <NSpin :show="directoryLoading">
                  <div v-if="directory" class="directory-list">
                    <button
                      v-if="directory.parent"
                      type="button"
                      class="directory-item"
                      @click="browsePlaybackDirectory(directory.parent)"
                    >
                      <NIcon :component="Folder" size="18" />
                      <span><strong>..</strong><small>上一个目录</small></span>
                    </button>
                    <button
                      v-for="file in directory.entries"
                      :key="file.path"
                      type="button"
                      class="directory-item"
                      :class="{
                        active: file.path === playback.current_path,
                        disabled: !file.is_dir && !file.media_type,
                      }"
                      :disabled="(!file.is_dir && !file.media_type) || file.path === playback.current_path"
                      @click="openDirectoryEntry(file)"
                    >
                      <MediaThumbnail
                        v-if="file.media_type === 'video' || file.media_type === 'image'"
                        :src="file.thumbnail_url"
                        :alt="`${file.name} 缩略图`"
                        :media-type="file.media_type"
                        size="compact"
                      />
                      <NIcon
                        v-else
                        :component="file.is_dir ? Folder : file.media_type ? mediaIcon(file.media_type) : File"
                        size="18"
                      />
                      <span>
                        <strong>{{ file.name }}</strong>
                        <small>
                          {{ file.is_dir ? '目录' : file.media_type ? mediaLabel(file.media_type) : '文件' }}
                          <template v-if="!file.is_dir"> · {{ formatByteSize(file.size ?? 0) }}</template>
                        </small>
                      </span>
                      <NIcon v-if="!file.is_dir && file.media_type" :component="Play" size="17" />
                    </button>
                  </div>
                </NSpin>
              </NTabPane>
            </NTabs>
          </NCard>

          <NCard v-if="playback.source !== 'file'" :bordered="false" class="playback-panel other-panel">
            <template #header>
              <div class="panel-heading">
                <span>其他种子</span>
                <NTag size="small">{{ otherTorrents.length }}</NTag>
              </div>
            </template>
            <NAlert v-if="otherError" type="warning" :bordered="false">{{ otherError }}</NAlert>
            <div v-else-if="otherTorrents.length" class="other-torrent-list">
              <button
                v-for="torrent in otherTorrents"
                :key="`${torrent.site_id}:${torrent.id}`"
                type="button"
                class="other-torrent"
                @click="openOther(torrent)"
              >
                <div class="other-cover">
                  <MediaCover :src="siteCoverURL(torrent)" :alt="torrent.title" />
                </div>
                <span>
                  <strong>{{ torrent.title }}</strong>
                  <small>{{ torrent.site_id }} · {{ formatDate(torrent.published_at) }}</small>
                </span>
              </button>
            </div>
            <NEmpty v-else description="暂无其他含完整音视频的种子" />
          </NCard>
        </aside>
      </main>
    </template>

    <QBFileManager
      v-if="filesOpen && playback?.qb_hash"
      :key="playback.qb_hash"
      :hash="playback.qb_hash"
      :before-remove="releaseFile"
      @close="filesOpen = false"
      @changed="reloadFiles"
    />
    <FilePickerDialog
      v-model:show="subtitlePickerOpen"
      mode="file"
      title="选择外挂字幕（ASS、SSA、SRT、VTT）"
      :initial-path="playback?.current_directory || ''"
      @select="selectExternalSubtitle"
    />
  </section>
</template>
