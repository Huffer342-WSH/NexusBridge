<!-- 播放视图负责实时选集、媒体画布、简介和其他可播放种子。 -->
<script setup lang="ts">
import {
  ChevronLeft,
  ChevronRight,
  EllipsisVertical,
  ExternalLink,
  File,
  Film,
  Folder,
  Image,
  Music2,
  Paperclip,
  Play,
  RefreshCw,
} from '@lucide/vue';
import { computed, nextTick, onMounted, onBeforeUnmount, ref, watch } from 'vue';
import {
  NAlert,
  NButton,
  NCard,
  NDropdown,
  NEmpty,
  NIcon,
  NModal,
  NResult,
  NSpace,
  NSpin,
  NTabPane,
  NTabs,
  NTag,
} from 'naive-ui';
import { useRoute, useRouter } from 'vue-router';
import { api } from '../../api';
import { analyzeSeriesEpisodeTitles } from './seriesEpisodeTitles';
import type {
  QBFileAction,
  PlaybackContext,
  PlaybackMedia,
  PlaybackMediaType,
  PlaybackTorrent,
  FileBrowseResult,
  FileEntry,
  SeriesVideo,
} from '../../types';
import { playbackOrigin, resolvePlaybackReturn } from '../../utils/playbackReturn';
import { siteCoverURL } from '../../utils/cover';
import { formatQBStateLabel } from '../../utils/labels';
import { formatByteSize } from '../../utils/format';
import QBDeleteButton from '../../components/QBDeleteButton.vue';
import QBFileManager from '../../components/QBFileManager.vue';
import MediaThumbnail from '../../components/MediaThumbnail.vue';
import MediaCover from '../../components/MediaCover.vue';
import MediaCanvas from '../../components/player/MediaCanvas.vue';
import FilePickerDialog from '../../components/FilePickerDialog.vue';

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
const canvas = ref<InstanceType<typeof MediaCanvas>>();
const autoplayBlocked = ref(false);
const browserPanel = ref<HTMLElement>();
const pendingDelete = ref<{ file: PlaybackMedia; hash: string; last: boolean; onlySelected?: boolean } | null>(null);
const switchingSeries = ref(false);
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
const subtitleRevision = ref(0);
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
  return torrent?.detail_description?.trim() || torrent?.description?.trim() || torrent?.subtitle?.trim();
});
const hasActiveDownloads = computed(
  () => playback.value?.files.some((item) => item.selected && item.progress < 1) ?? false,
);
const seriesEpisodeTitles = computed(() => analyzeSeriesEpisodeTitles(playback.value?.series_files ?? []));

const availableEpisodes = computed(() => playback.value?.series_files?.filter((file) => file.available) ?? []);
const currentEpisode = computed(() =>
  availableEpisodes.value.findIndex((file) => file.path === playback.value?.current_path),
);
const previousEpisode = computed(() => availableEpisodes.value[currentEpisode.value - 1]);
const nextEpisode = computed(() => availableEpisodes.value[currentEpisode.value + 1]);

watch(
  [mediaTab, selectedIndex, () => playback.value?.current_path, loading],
  async () => {
    if (loading.value) return;
    await nextTick();
    const container = browserPanel.value?.querySelector<HTMLElement>('[data-list="' + mediaTab.value + '"]');
    if (!container || container.scrollHeight <= container.clientHeight) return;
    const active = container.querySelector('[aria-current="true"]');
    if (!active) return;
    const list = container.getBoundingClientRect();
    const item = active.getBoundingClientRect();
    if (item.top < list.top) container.scrollTop += item.top - list.top;
    else if (item.bottom > list.bottom) container.scrollTop += item.bottom - list.bottom;
  },
  { flush: 'post' },
);

watch(
  () => currentFile.value?.stream_url,
  () => {
    autoplayBlocked.value = false;
  },
);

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
  else if (!keepSelection && mediaTab.value === 'series') mediaTab.value = 'episodes';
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
  return { ...playbackOrigin(route), ...selection };
}

const playbackReturn = computed(() => resolvePlaybackReturn(route));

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

async function refreshManifest(
  token: number,
  keepSelection: boolean,
  options: { preserveDirectory?: boolean; subtitleChanged?: boolean } = {},
) {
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
  if (options.subtitleChanged) subtitleRevision.value++;
  applyManifest(next, keepSelection);
  if (!keepSelection && !options.preserveDirectory && next.current_directory) {
    await browsePlaybackDirectory(next.current_directory);
  }
  if (!keepSelection && token === generation) await normalizePlaybackURL(next);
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
  subtitleError.value = '';

  try {
    await refreshManifest(token, false, { preserveDirectory });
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
  if (!file.available || file.index === selectedIndex.value) return;
  playerError.value = '';
  const context = playback.value;
  if (!context) return;
  const target = playbackRoute({ ...context, current_file_index: file.index }, false);
  if (router.resolve(target).fullPath !== route.fullPath) await router.push(target);
}

async function selectSeriesFile(file: SeriesVideo) {
  const context = playback.value;
  if (
    switchingSeries.value ||
    updating.value ||
    !context?.series ||
    !file.available ||
    file.path === context.current_path
  )
    return;
  playerError.value = '';
  switchingSeries.value = true;
  try {
    await api.selectSeriesVideo(context.series.id, { path: file.path });
    if (context.series.id !== seriesID.value || context !== playback.value) return;
    preserveDirectoryOnNextLoad = true;
    await router.push({
      name: 'playback-series',
      params: { series_id: context.series.id },
      query: playbackQuery({ path: file.path }),
    });
  } catch (reason) {
    playerError.value = reason instanceof Error ? reason.message : '剧集选集切换失败';
  } finally {
    switchingSeries.value = false;
  }
}

async function openDirectoryEntry(file: FileEntry) {
  if (file.is_dir) {
    await browsePlaybackDirectory(file.path);
    return;
  }
  if (file.media_type && file.path !== playback.value?.current_path) {
    const episode = playback.value?.series_files?.find((item) => item.path === file.path);
    if (episode && playback.value?.series) return selectSeriesFile(episode);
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

async function updateExternalSubtitle(path?: string) {
  const videoPath = playback.value?.current_path;
  if (!videoPath || subtitleSaving.value || updating.value || fileBusy.value || deleteLoading.value) return;
  const token = generation;
  subtitleSaving.value = true;
  subtitleError.value = '';
  try {
    if (path) await api.savePlaybackExternalSubtitle(videoPath, path);
    else await api.deletePlaybackExternalSubtitle(videoPath);
    if (token !== generation) return;
    subtitlePickerOpen.value = false;
    await refreshManifest(token, true, { subtitleChanged: true });
  } catch (reason) {
    if (token === generation) subtitleError.value = reason instanceof Error ? reason.message : '外挂字幕更新失败';
  } finally {
    if (token === generation) subtitleSaving.value = false;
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
  subtitleSaving.value = false;
  if (pollTimer) window.clearTimeout(pollTimer);
  try {
    await refreshManifest(token, true);
    if (token !== generation) return;
    if (playback.value && !playback.value.series) await normalizePlaybackURL(playback.value);
    if (token === generation && directory.value) await browsePlaybackDirectory(directory.value.path);
  } catch (reason) {
    if (token === generation) playerError.value = String(reason);
  } finally {
    if (token === generation) {
      releasing.value = false;
      schedulePolling(token);
    }
  }
}

function resumeFiles() {
  if (
    !document.hidden &&
    playback.value?.qb_hash &&
    !filesOpen.value &&
    !fileBusy.value &&
    !deleteLoading.value &&
    !subtitleSaving.value &&
    !loading.value &&
    !updating.value &&
    !deletedQB.value
  )
    void reloadFiles();
}
onMounted(() => document.addEventListener('visibilitychange', resumeFiles));

function fileOptions(file: PlaybackMedia) {
  if (!playback.value?.qb_hash || checking.value) return [];
  if (file.complete && !file.available) return [{ key: 'redownload', label: '重新下载' }];
  if (!file.complete && !file.selected) return [{ key: 'download', label: '开始下载' }];
  if (!file.complete)
    return [
      { key: 'priority', label: file.priority === 7 ? '恢复正常优先级' : '最高优先级' },
      { key: 'cancel', label: '取消下载' },
    ];
  return (playback.value.qb_file_count ?? 0) > 1
    ? [{ key: 'delete', label: '删除此文件', props: { style: { color: '#d03050' } } }]
    : [];
}

const torrentRows = computed(() => playback.value?.files.map((file) => ({ file, options: fileOptions(file) })) ?? []);

async function requestDelete(file: PlaybackMedia) {
  const context = playback.value;
  if (
    !context?.qb_hash ||
    checking.value ||
    fileBusy.value ||
    deleteLoading.value ||
    updating.value ||
    !file.complete ||
    !file.available
  )
    return;
  const last =
    file.media_type === 'video' &&
    !context.files.some((other) => other.index !== file.index && other.media_type === 'video' && other.available);
  pendingDelete.value = { file, hash: context.qb_hash, last, onlySelected: false };
  if (!last || !file.selected || context.files.some((other) => other.index !== file.index && other.selected)) return;
  if (context.files.length === context.qb_file_count) {
    pendingDelete.value.onlySelected = true;
    return;
  }
  // 播放清单不含字幕等非媒体文件，只有完整 qB 清单能判定它们是否仍被选中。
  const dialog = pendingDelete.value;
  try {
    const { files } = await api.getQBFiles(dialog.hash);
    if (dialog === pendingDelete.value)
      dialog.onlySelected = !files.some((other) => other.index !== file.index && other.priority > 0);
  } catch {
    // 读取失败时仍允许用户选择删除范围，提交由后端复核。
    if (dialog === pendingDelete.value) dialog.onlySelected = undefined;
  }
}

function confirmDelete(wholeTask: boolean) {
  const pending = pendingDelete.value;
  pendingDelete.value = null;
  if (!pending || pending.hash !== playback.value?.qb_hash || checking.value || updating.value) return;
  if (wholeTask && pending.last) return deleteQBTask(true, pending.hash);
  if (!wholeTask && !pending.onlySelected) return changeFile(pending.file, 'delete');
}

function handleFileAction(file: PlaybackMedia, key: string) {
  if (key === 'delete') return requestDelete(file);
  if (key === 'cancel') return changeFile(file, 'priority', 0);
  if (key === 'priority') return changeFile(file, 'priority', file.priority === 7 ? 1 : 7);
  if (key === 'download' || key === 'redownload') return changeFile(file, key, 1);
}

function ownsOperation(token: number, targetHash: string) {
  return token === generation && playback.value?.qb_hash === targetHash;
}

async function changeFile(file: PlaybackMedia, action: QBFileAction, priority?: number) {
  const targetHash = playback.value?.qb_hash;
  const token = generation;
  if (!targetHash || checking.value || fileBusy.value || deleteLoading.value || updating.value) return;
  fileBusy.value = true;
  deleteError.value = '';
  try {
    if (action === 'delete') await releaseFile([file.index]);
    if (!ownsOperation(token, targetHash)) return;
    await api.updateQBFiles(targetHash, action, [{ index: file.index, name: file.name, size: file.size, priority }]);
  } catch (e) {
    if (ownsOperation(token, targetHash)) deleteError.value = e instanceof Error ? e.message : String(e);
  } finally {
    if (ownsOperation(token, targetHash)) {
      fileBusy.value = false;
      await reloadFiles();
    }
  }
}

/** 仅对打开确认框时的任务提交删除，并忽略已离开页面的响应。 */
async function deleteQBTask(deleteFiles: boolean, targetHash?: string) {
  const token = generation;
  if (
    !targetHash ||
    !ownsOperation(token, targetHash) ||
    deleteLoading.value ||
    fileBusy.value ||
    checking.value ||
    updating.value
  )
    return;
  deleteLoading.value = true;
  deleteError.value = '';
  try {
    if (deleteFiles && currentFile.value) await releaseFile([currentFile.value.index]);
    if (!ownsOperation(token, targetHash)) return;
    await api.deleteQBTorrent(targetHash, deleteFiles);
    if (!ownsOperation(token, targetHash)) return;
    deletedQB.value = { deleteFiles };
  } catch (reason) {
    if (ownsOperation(token, targetHash))
      deleteError.value = reason instanceof Error ? reason.message : '删除 qB 任务失败';
  } finally {
    if (ownsOperation(token, targetHash)) {
      deleteLoading.value = false;
      releasing.value = false;
      if (deletedQB.value) {
        generation++;
        window.clearTimeout(pollTimer);
      } else schedulePolling(token);
    }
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
    pendingDelete.value = null;
    fileBusy.value = false;
    deleteLoading.value = false;
    releasing.value = false;
    subtitleSaving.value = false;
    subtitlePickerOpen.value = false;
    deletedQB.value = null;
    deleteError.value = '';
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
        <NButton type="primary" @click="router.replace(playbackReturn.to)">{{ playbackReturn.label }}</NButton>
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
              ref="canvas"
              :media="currentFile"
              :subtitle-revision="subtitleRevision"
              :video-path="playback.current_path"
              :poster="coverURL"
              :title="playback.title"
              @autoplay-blocked="autoplayBlocked = true"
              @playing="autoplayBlocked = false"
              @error="playerError = $event"
            />
            <NEmpty v-else description="当前没有已下载数据可供浏览器尝试播放" />
            <NButton
              v-if="autoplayBlocked && currentFile && !releasing"
              class="playback-resume"
              type="primary"
              @click="canvas?.play()"
            >
              <template #icon><NIcon :component="Play" /></template>点击开始播放
            </NButton>
          </div>

          <NAlert v-if="currentFile && currentFile.progress < 1" type="warning" :bordered="false">
            文件尚未下载完成，跳转到未下载片段可能中断播放。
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
                <NTag size="small" v-if="playback.qb_status">{{
                  formatQBStateLabel(playback.qb_status.state) || 'qB 已关联'
                }}</NTag>
                <NTag size="small" v-if="currentFile" :type="currentFile.complete ? 'success' : 'warning'">
                  {{ mediaLabel(currentFile.media_type) }} · {{ formatByteSize(currentFile.size) }}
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
            <NSpace
              v-if="playback.torrent?.detail_url || playback.qb_hash || currentFile?.media_type === 'video'"
              size="small"
              align="center"
            >
              <NButton
                v-if="currentFile?.media_type === 'video'"
                secondary
                :loading="subtitleSaving"
                @click="subtitlePickerOpen = true"
              >
                <template #icon><NIcon :component="Paperclip" /></template>
                {{ playback.external_subtitle ? '更换字幕' : '选择字幕' }}
              </NButton>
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
                :key="playback.qb_hash"
                :target-hash="playback.qb_hash"
                :loading="deleteLoading || fileBusy || checking || updating"
                :file-count="playback.qb_file_count"
                :current-file="(playback.qb_file_count ?? 0) > 1 && currentFile?.complete && currentFile.available"
                @remove-file="currentFile && requestDelete(currentFile)"
                :error="deleteError"
                @confirm="deleteQBTask"
              />
            </NSpace>
            <p v-if="currentFile && currentFile.name !== playback.title" class="current-media-name">
              {{ currentFile.name }}
            </p>
            <div v-if="currentFile?.media_type === 'video' && playback.external_subtitle" class="external-subtitle-row">
              <div class="external-subtitle-copy">
                <NIcon :component="Paperclip" />
                <span :title="playback.external_subtitle.subtitle_path">
                  外挂字幕 · {{ baseName(playback.external_subtitle.subtitle_path) }}
                  <small v-if="!playback.external_subtitle.available"> · 文件暂不可用</small>
                </span>
              </div>
              <NButton size="small" tertiary type="error" :loading="subtitleSaving" @click="updateExternalSubtitle()">
                移除关联
              </NButton>
            </div>
            <NAlert v-if="subtitleError" type="error" :bordered="false">{{ subtitleError }}</NAlert>
            <p v-if="description" class="playback-summary">{{ description }}</p>
          </NCard>
        </div>

        <aside ref="browserPanel" class="playback-sidebar">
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
                  <div class="episode-navigation">
                    <NButton
                      size="small"
                      secondary
                      :disabled="!previousEpisode || updating || switchingSeries"
                      @click="previousEpisode && selectSeriesFile(previousEpisode)"
                    >
                      <template #icon><NIcon :component="ChevronLeft" /></template>上一集
                    </NButton>
                    <NButton
                      size="small"
                      secondary
                      :disabled="!nextEpisode || updating || switchingSeries"
                      @click="nextEpisode && selectSeriesFile(nextEpisode)"
                    >
                      下一集<template #icon><NIcon :component="ChevronRight" /></template>
                    </NButton>
                  </div>
                </div>
                <div v-if="playback.series_files?.length" class="episode-list" data-list="series">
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
                    :aria-current="file.path === playback.current_path ? 'true' : undefined"
                    @click="selectSeriesFile(file)"
                  >
                    <MediaThumbnail :src="file.thumbnail_url" :alt="`${file.name} 缩略图`" media-type="video" />
                    <span class="episode-copy">
                      <strong class="series-episode-title" :title="file.name">
                        <span v-if="file.episode_label" class="series-episode-label">{{ file.episode_label }}</span>
                        <span>{{ seriesEpisodeTitles.get(file.path) }}</span>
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
                <div v-if="playback.files.length" class="episode-list" data-list="episodes">
                  <div v-for="{ file, options } in torrentRows" :key="file.index" class="episode-row">
                    <button
                      type="button"
                      class="episode-item"
                      :class="{
                        active: file.index === selectedIndex,
                        disabled: !file.available,
                      }"
                      :disabled="!file.available"
                      :aria-current="file.index === selectedIndex ? 'true' : undefined"
                      @click="selectFile(file)"
                    >
                      <MediaThumbnail
                        v-if="file.media_type === 'video' || file.media_type === 'image'"
                        :src="file.thumbnail_url"
                        :alt="`${baseName(file.name)} 缩略图`"
                        :media-type="file.media_type"
                      />
                      <NIcon v-else :component="mediaIcon(file.media_type)" size="36" />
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
                    <NDropdown
                      v-if="options.length"
                      trigger="click"
                      :options="options"
                      :disabled="fileBusy || deleteLoading || updating"
                      @select="(key) => handleFileAction(file, key)"
                    >
                      <NButton
                        quaternary
                        size="small"
                        :disabled="fileBusy || deleteLoading || updating"
                        :aria-label="`${baseName(file.name)} 的文件操作`"
                      >
                        <template #icon><NIcon :component="EllipsisVertical" /></template>
                      </NButton>
                    </NDropdown>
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
                  <div v-if="directory" class="directory-list" data-list="files">
                    <button
                      v-if="directory.parent"
                      type="button"
                      class="directory-item"
                      @click="browsePlaybackDirectory(directory.parent)"
                    >
                      <NIcon :component="Folder" size="30" />
                      <span><strong>..</strong><small>上一个目录</small></span>
                    </button>
                    <button
                      v-for="file in directory.entries"
                      :key="file.path"
                      type="button"
                      class="directory-item"
                      :aria-current="file.path === playback.current_path ? 'true' : undefined"
                      :class="{
                        active: file.path === playback.current_path,
                        disabled: !file.is_dir && !file.media_type,
                      }"
                      :disabled="!file.is_dir && !file.media_type"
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
                        size="30"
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

    <NModal
      :show="!!pendingDelete"
      preset="dialog"
      type="error"
      :title="pendingDelete?.last ? '删除最后一个可播放视频？' : '删除此文件？'"
      :style="{ width: 'min(520px, calc(100vw - 28px))' }"
      @update:show="
        (show) => {
          if (!show) pendingDelete = null;
        }
      "
    >
      <template v-if="pendingDelete">
        <strong class="playback-delete-name">{{ pendingDelete.file.name }}</strong>
        <p v-if="pendingDelete.onlySelected">这是唯一已选下载项，无法单独取消下载。建议删除整个任务和文件。</p>
        <p v-else>选择“仅删除此文件”会永久删除该文件并取消下载，保留任务和其他文件。</p>
        <p v-if="pendingDelete.last">删除整个任务将永久删除全部文件，包括字幕和封面。此操作无法撤销。</p>
      </template>
      <template #action>
        <NSpace justify="end">
          <NButton @click="pendingDelete = null">取消</NButton>
          <NButton
            type="error"
            :secondary="!!pendingDelete?.last"
            :disabled="checking || fileBusy || deleteLoading || pendingDelete?.onlySelected"
            @click="confirmDelete(false)"
            >仅删除此文件</NButton
          >
          <NButton
            v-if="pendingDelete?.last"
            type="error"
            :disabled="checking || fileBusy || deleteLoading"
            @click="confirmDelete(true)"
            >删除整个任务和文件</NButton
          >
        </NSpace>
      </template>
    </NModal>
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
      @select="updateExternalSubtitle"
    />
  </section>
</template>
