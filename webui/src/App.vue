<!-- 应用壳负责页面导航、共享状态和跨组件操作协调。 -->
<script setup lang="ts">
import {
  CloudDownload,
  Clapperboard,
  Database,
  ExternalLink,
  Film,
  FolderOpen,
  KeyRound,
  Network,
  RefreshCw,
  ScrollText,
  Settings,
  ShieldCheck,
} from '@lucide/vue';
import { computed, onMounted, ref, watch } from 'vue';
import {
  createDiscreteApi,
  NAlert,
  NButton,
  NCard,
  NCheckbox,
  NConfigProvider,
  NForm,
  NFormItem,
  NGlobalStyle,
  NIcon,
  NInput,
  NLayout,
  NLayoutContent,
  NLayoutHeader,
  NLayoutSider,
  NModal,
  NSpace,
  type GlobalThemeOverrides,
} from 'naive-ui';
import { RouterLink, RouterView, useRoute } from 'vue-router';
import { api } from './api';
import QBFilePicker from './components/QBFilePicker.vue';
import { useQBStatusPolling } from './composables/useQBStatusPolling';
import { useSiteFetchJobs } from './composables/useSiteFetchJobs';
import { createDefaultQBittorrentConfig, resolveQBWebUIURL } from './config/qbittorrent';
import { isWailsDesktop, openExternalURL } from './utils/runtime';
import type {
  DownloadPreview,
  Health,
  FetchSettings,
  NetworkConfig,
  QBittorrentConfig,
  Session,
  Site,
  SiteAttendance,
  SiteFetchJob,
  SiteFetchRequest,
  Torrent,
  TorrentPageQuery,
  QBPollResult,
} from './types';

type PageKey = 'media' | 'videos' | 'libraries' | 'files' | 'logs' | 'settings';
type SettingsPageKey = 'sites' | 'media-libraries' | 'network' | 'qbittorrent' | 'mihomo';
type SiteCredentialDraft = { user_agent: string; cookie: string };

const themeOverrides: GlobalThemeOverrides = {
  common: {
    primaryColor: '#2563eb',
    primaryColorHover: '#1d4ed8',
    primaryColorPressed: '#1e40af',
    borderRadius: '6px',
  },
  Card: {
    borderRadius: '8px',
  },
  Button: {
    borderRadiusMedium: '6px',
  },
};

const navItems: Array<{ key: PageKey; label: string; icon: typeof CloudDownload; to: string }> = [
  { key: 'media', label: '站点', icon: CloudDownload, to: '/media' },
  { key: 'videos', label: '全部视频', icon: Clapperboard, to: '/videos' },
  { key: 'libraries', label: '媒体库', icon: Film, to: '/libraries' },
  { key: 'files', label: '文件', icon: FolderOpen, to: '/files' },
  { key: 'logs', label: '日志', icon: ScrollText, to: '/logs' },
  { key: 'settings', label: '设置', icon: Settings, to: '/settings/sites' },
];

const settingsItems: Array<{ key: SettingsPageKey; label: string; icon: typeof KeyRound; to: string }> = [
  { key: 'sites', label: '站点设置', icon: KeyRound, to: '/settings/sites' },
  { key: 'media-libraries', label: '媒体库设置', icon: Film, to: '/settings/media-libraries' },
  { key: 'network', label: '网络代理', icon: Network, to: '/settings/network' },
  { key: 'qbittorrent', label: 'qBittorrent', icon: Database, to: '/settings/qbittorrent' },
  { key: 'mihomo', label: 'Mihomo', icon: Network, to: '/settings/mihomo' },
];

const route = useRoute();
const session = ref<Session | null>(null);
const loggedIn = ref(false);
const health = ref<Health | null>(null);
const sites = ref<Site[]>([]);
const torrents = ref<Torrent[]>([]);
const torrentTotal = ref(0);
const videosRevision = ref(0);
const mediaQuery = ref<TorrentPageQuery>({
  offset: 0,
  limit: 50,
  include_pinned: true,
  sort_by: 'published_at',
  sort_direction: 'desc',
});
const siteCredentials = ref<Record<string, SiteCredentialDraft>>({});
const siteAttendances = ref<Record<string, SiteAttendance>>({});
const siteActions = ref<Record<string, 'fetch' | 'save' | 'attendance' | ''>>({});
const fetchSettings = ref<FetchSettings>({ max_pages: 3 });
const fetchJobs = ref<SiteFetchJob[]>([]);
const qbConfig = ref<QBittorrentConfig>(createDefaultQBittorrentConfig());
const networkConfig = ref<NetworkConfig>({ mode: 'system', proxy_url: '', no_proxy: '' });
const qbTagsText = ref('');
const downloadPreview = ref<DownloadPreview | null>(null);
const downloadFiles = ref<Record<number, number>>({});
const downloadOptions = ref({ paused: false, category: '', save_path: '' });
const selectedDownloadFiles = computed(() =>
  (downloadPreview.value?.files ?? [])
    .filter((f) => downloadFiles.value[f.index])
    .map(({ index, name, size }) => ({ index, name, size })),
);
const downloadDialogOpen = ref(false);
const downloadDialogLoading = ref(false);
const downloadDialogSending = ref(false);
const downloadDialogError = ref('');
const loading = ref(true);
const qbSyncing = ref(false);
const qbActioning = ref('');
const message = ref('');
const username = ref('');
const password = ref('');
const { message: floatingMessage } = createDiscreteApi(['message']);
const qbOptimisticUntil = new Map<string, number>();
const qbOptimisticUpdateDelayMs = 800;
type QBFilterBucket = 'absent' | 'incomplete' | 'complete';
let qbFilterBuckets = new Map<string, QBFilterBucket>();
let qbVideoRevision: number | undefined;
let filteredPageReloadQueued = false;
let torrentPageRequestVersion = 0;
const autoFetchedSites = new Set<string>();
const fetchingSites = ref(new Set<string>());
const fetchingLatest = computed(() => {
  const siteID = mediaQuery.value.site_id;
  return siteID ? fetchingSites.value.has(siteID) : fetchingSites.value.size > 0;
});

const showLogin = computed(() => session.value?.requires_login && !loggedIn.value);
const activePage = computed(() => route.meta.page as PageKey | 'playback' | 'not-found');
const activeSettingsPage = computed(() => route.meta.settingsPage as SettingsPageKey | undefined);
const currentTitle = computed(() => (typeof route.meta.title === 'string' ? route.meta.title : 'NexusBridge'));
const playbackReturn = computed(() => {
  if (route.query.from === 'videos') return { path: '/videos', label: '返回全部视频' };
  if (route.name === 'playback-series') return { path: '/libraries', label: '返回媒体库' };
  return { path: '/media', label: '返回站点' };
});
const isPlaybackLayout = computed(() => route.meta.layout === 'playback');

/** 为当前路由组件提供所需状态，避免页面组件接管全局状态。 */
const currentViewProps = computed<Record<string, unknown>>(() => {
  switch (route.name) {
    case 'media':
      return {
        sites: sites.value,
        torrents: torrents.value,
        total: torrentTotal.value,
        loading: loading.value,
        qbActioning: qbActioning.value,
        qbConnected: qbConnected.value,
        qbStatusReady: qbStatusReady.value,
      };
    case 'videos':
      return { revision: videosRevision.value };
    case 'files':
      return { sites: sites.value };
    case 'settings-sites':
      return {
        sites: sites.value,
        credentials: siteCredentials.value,
        attendances: siteAttendances.value,
        actions: siteActions.value,
        fetchSettings: fetchSettings.value,
        fetchJobs: fetchJobs.value,
      };
    case 'settings-network':
      return { config: networkConfig.value };
    case 'settings-qbittorrent':
      return {
        config: qbConfig.value,
        tagsText: qbTagsText.value,
        connected: qbConnected.value,
        polling: qbPolling.value,
      };
    default:
      return {};
  }
});

/** 为当前路由组件连接现有业务动作。 */
const currentViewListeners = computed((): Record<string, CallableFunction> => {
  switch (route.name) {
    case 'media':
      return {
        download: openDownloadDialog,
        controlQb: controlTorrentQB,
        queryChange: handleMediaQueryChange,
      };
    case 'files':
    case 'settings-mihomo':
      return { message: setMessage };
    case 'settings-sites':
      return {
        updateCredential: updateSiteCredential,
        updateAttendance: updateSiteAttendance,
        save: saveSiteCredential,
        saveAttendance: saveSiteAttendance,
        fetch: fetchSite,
        saveFetchSettings,
      };
    case 'settings-network':
      return { update: updateNetworkConfig, save: saveNetwork };
    case 'settings-qbittorrent':
      return {
        update: updateQBConfig,
        updateTags: setQBTagsText,
        save: saveQBittorrent,
        sync: syncQBittorrent,
      };
    default:
      return {};
  }
});

function qbFilterBucket(status: Torrent['qb_status']): QBFilterBucket {
  if (!status?.added) return 'absent';
  return (status.progress ?? 0) >= 1 ? 'complete' : 'incomplete';
}

function matchesQBFilter(bucket: QBFilterBucket | undefined, query: TorrentPageQuery) {
  const normalized = bucket ?? 'absent';
  if (query.qb_task === 'absent') return normalized === 'absent';
  if (query.qb_task !== 'present') return true;
  if (normalized === 'absent') return false;
  if (query.qb_progress === 'complete') return normalized === 'complete';
  if (query.qb_progress === 'incomplete') return normalized === 'incomplete';
  return true;
}

function qbFilterMembershipChanged(
  previous: Map<string, QBFilterBucket>,
  next: Map<string, QBFilterBucket>,
  query: TorrentPageQuery,
) {
  if (!query.qb_task) return false;
  const keys = new Set([...previous.keys(), ...next.keys()]);
  for (const key of keys) {
    if (matchesQBFilter(previous.get(key), query) !== matchesQBFilter(next.get(key), query)) return true;
  }
  return false;
}

function scheduleMediaPageReload() {
  if (filteredPageReloadQueued) return;
  filteredPageReloadQueued = true;
  queueMicrotask(() => {
    filteredPageReloadQueued = false;
    if (activePage.value === 'media' && !document.hidden) void loadTorrentPage();
  });
}

/** 按当前页面分别处理站点筛选结果和视频列表变更。 */
function applyQBPollResult(result: QBPollResult, refreshPage: boolean) {
  const previousBuckets = qbFilterBuckets;
  const nextBuckets = result.full_update ? new Map<string, QBFilterBucket>() : new Map(previousBuckets);
  const torrentsByKey = new Map(torrents.value.map((torrent) => [`${torrent.site_id}:${torrent.id}`, torrent]));
  for (const update of result.updates) {
    const key = `${update.site_id}:${update.torrent_id}`;
    nextBuckets.set(key, qbFilterBucket(update.qb_status));
    if ((qbOptimisticUntil.get(key) ?? 0) > Date.now()) continue;
    const torrent = torrentsByKey.get(key);
    if (!torrent) continue;
    // 同一任务可沿用已知路径，实时字段省略时则必须清空旧值。
    const status = update.qb_status;
    const previous = torrent.qb_status;
    torrent.qb_status =
      status.added && status.hash && status.hash === previous?.hash
        ? {
            ...status,
            save_path: status.save_path ?? previous.save_path,
            content_path: status.content_path ?? previous.content_path,
          }
        : status;
  }
  qbFilterBuckets = nextBuckets;
  const query = mediaQuery.value;
  const videosChanged = qbVideoRevision !== undefined && qbVideoRevision !== result.video_revision;
  qbVideoRevision = result.video_revision;
  if (activePage.value === 'videos' && (refreshPage || videosChanged)) videosRevision.value++;
  if (refreshPage || qbFilterMembershipChanged(previousBuckets, nextBuckets, query)) {
    scheduleMediaPageReload();
  }
}

const {
  connected: qbConnected,
  polling: qbPolling,
  ready: qbStatusReady,
  trigger: triggerQBPoll,
  reset: resetQBStatusPolling,
  markReady: markQBStatusReady,
} = useQBStatusPolling({
  config: qbConfig,
  isForeground: () => loggedIn.value && (activePage.value === 'media' || activePage.value === 'videos'),
  applyResult: applyQBPollResult,
});

watch(message, (value) => {
  if (!value) return;
  floatingMessage.info(value, { duration: 3200, closable: true });
  message.value = '';
});

/** 更新跨页面提示消息。 */
function setMessage(value: string) {
  message.value = value;
}

/** 更新 qB 标签文本。 */
function setQBTagsText(value: string) {
  qbTagsText.value = value;
}

/** 更新站点凭据草稿。 */
function updateSiteCredential(siteID: string, patch: Partial<SiteCredentialDraft>) {
  siteCredentials.value[siteID] = {
    user_agent: siteCredentials.value[siteID]?.user_agent ?? '',
    cookie: siteCredentials.value[siteID]?.cookie ?? '',
    ...patch,
  };
}

/** 更新 qB 配置草稿。 */
function updateQBConfig(patch: Partial<QBittorrentConfig>) {
  qbConfig.value = { ...qbConfig.value, ...patch };
}

/** 更新网络代理配置草稿。 */
function updateNetworkConfig(patch: Partial<NetworkConfig>) {
  networkConfig.value = { ...networkConfig.value, ...patch };
}

/** 更新单个站点的签到配置草稿。 */
function updateSiteAttendance(siteID: string, patch: Partial<SiteAttendance>) {
  const current = siteAttendances.value[siteID];
  if (!current) return;
  siteAttendances.value[siteID] = { ...current, ...patch };
}

function browserTimeZone(): string {
  try {
    return Intl.DateTimeFormat().resolvedOptions().timeZone || 'UTC';
  } catch {
    return 'UTC';
  }
}

/** 刷新后端健康状态、设置和数据库快照。 */
async function refresh(clearMessage = true) {
  const pageVersion = torrentPageRequestVersion;
  loading.value = true;
  if (clearMessage) {
    message.value = '';
  }
  try {
    const [healthData, siteData, torrentData, fetchSettingsData, fetchJobData] = await Promise.all([
      api.health(),
      api.sites(),
      activePage.value === 'media' ? api.torrents(mediaQuery.value) : undefined,
      api.getFetchSettings(),
      api.getSiteFetchJobs(undefined, 100),
    ]);
    const attendanceRequest = Promise.allSettled(siteData.map((site) => api.getSiteAttendance(site.id)));
    const [qbData, networkData] = await Promise.all([api.getQBittorrent(), api.getNetwork()]);
    const attendanceResults = await attendanceRequest;
    health.value = healthData;
    sites.value = siteData;
    for (const site of siteData) {
      if (!siteCredentials.value[site.id]) {
        siteCredentials.value[site.id] = { user_agent: site.user_agent ?? '', cookie: '' };
      } else if (!siteCredentials.value[site.id].user_agent) {
        siteCredentials.value[site.id].user_agent = site.user_agent ?? '';
      }
    }
    const nextAttendances: Record<string, SiteAttendance> = {};
    for (const [index, site] of siteData.entries()) {
      const result = attendanceResults[index];
      const attendance =
        result?.status === 'fulfilled'
          ? result.value
          : {
              site_id: site.id,
              configured: false,
              enabled: false,
              time_of_day: '09:00',
              timezone: '',
            };
      nextAttendances[site.id] = {
        ...attendance,
        timezone: attendance.timezone || browserTimeZone(),
      };
    }
    siteAttendances.value = nextAttendances;
    if (torrentData && pageVersion === torrentPageRequestVersion) {
      mediaQuery.value = { ...mediaQuery.value, offset: torrentData.offset, limit: torrentData.limit };
      replaceMediaItems(torrentData.items);
      torrentTotal.value = torrentData.total;
    }
    fetchSettings.value = fetchSettingsData;
    fetchJobs.value = fetchJobData;
    qbConfig.value = { ...qbData, auth_mode: qbData.auth_mode ?? 'uid' };
    qbTagsText.value = qbData.tags?.join(', ') ?? '';
    networkConfig.value = networkData;
    if (activePage.value === 'media') void triggerMediaFetch(mediaQuery.value.site_id);
  } catch (error) {
    message.value = error instanceof Error ? error.message : 'Failed to load dashboard data';
  } finally {
    loading.value = false;
  }
}

/** 翻页请求返回时保留请求期间收到的较新状态和正在确认的暂停、恢复操作。 */
function replaceMediaItems(items: Torrent[]) {
  const previous = new Map(torrents.value.map((item) => [`${item.site_id}:${item.id}`, item.qb_status]));
  for (const item of items) {
    const key = `${item.site_id}:${item.id}`;
    const status = previous.get(key);
    if (!status) continue;
    if (
      (qbOptimisticUntil.get(key) ?? 0) > Date.now() ||
      (item.qb_status && Date.parse(status.fetched_at) > Date.parse(item.qb_status.fetched_at))
    ) {
      item.qb_status = status;
    }
  }
  torrents.value = items;
}

/** 按媒体视图给出的范围和筛选条件读取数据库。 */
async function loadTorrentPage(query: TorrentPageQuery = mediaQuery.value) {
  const normalizedQuery = { ...query, sort_by: 'published_at', sort_direction: 'desc' } as TorrentPageQuery;
  mediaQuery.value = normalizedQuery;
  const requestVersion = ++torrentPageRequestVersion;
  loading.value = true;
  try {
    const result = await api.torrents(normalizedQuery);
    if (requestVersion !== torrentPageRequestVersion) return;
    replaceMediaItems(result.items);
    torrentTotal.value = result.total;
  } catch (error) {
    if (requestVersion !== torrentPageRequestVersion) return;
    message.value = error instanceof Error ? error.message : '媒体列表加载失败';
  } finally {
    if (requestVersion === torrentPageRequestVersion) loading.value = false;
  }
}

const { merge: mergeFetchJobs, monitor: monitorFetchJob } = useSiteFetchJobs({
  jobs: fetchJobs,
  onSettled: (siteID, job) => {
    if (!fetchingSites.value.delete(siteID) || activePage.value !== 'media') return;
    if (!job || job.status !== 'completed') {
      const name = sites.value.find((site) => site.id === siteID)?.name ?? siteID;
      floatingMessage.warning(name + (job ? ' 抓取异常，请查看扫描记录' : ' 无法获取扫描状态'));
    }
  },
  onCompleted: async (siteID) => {
    if (activePage.value === 'media' && (!mediaQuery.value.site_id || mediaQuery.value.site_id === siteID))
      await loadTorrentPage();
  },
});

async function startSiteFetch(siteID: string, request: SiteFetchRequest, trigger: 'manual' | 'homepage') {
  const job = await api.fetchSite(siteID, request, trigger);
  mergeFetchJobs([job]);
  monitorFetchJob(siteID, job.id);
  return job;
}

/** 手动增量抓取允许再次扫描，首页自动抓取每个站点只提交一次。 */
async function triggerMediaFetch(siteID?: string, manual = false) {
  const eligibleSites = sites.value.filter(
    (site) =>
      (!siteID || site.id === siteID) &&
      site.has_cookie &&
      !fetchingSites.value.has(site.id) &&
      (manual || !autoFetchedSites.has(site.id)),
  );
  if (!eligibleSites.length) {
    if (manual) message.value = '请先在站点设置中配置 Cookie';
    return;
  }

  const results = await Promise.allSettled(
    eligibleSites.map(async (site) => {
      fetchingSites.value.add(site.id);
      try {
        await startSiteFetch(site.id, { mode: 'incremental' }, manual ? 'manual' : 'homepage');
        autoFetchedSites.add(site.id);
      } catch (error) {
        fetchingSites.value.delete(site.id);
        throw error;
      }
    }),
  );
  const failures = results.flatMap((result, index) => {
    if (result.status === 'fulfilled') return [];
    const error = result.reason instanceof Error ? result.reason.message : '抓取提交失败';
    return [`${eligibleSites[index].name}：${error}`];
  });
  if (failures.length) floatingMessage.warning(failures.join('；'));
  else if (manual) message.value = `正在获取 ${eligibleSites.length} 个站点的最新种子`;
}

/** 响应媒体分页、筛选和首页自动抓取。 */
async function handleMediaQueryChange(query: Omit<TorrentPageQuery, 'sort_by' | 'sort_direction'>) {
  await loadTorrentPage({ ...query, sort_by: 'published_at', sort_direction: 'desc' });
  await triggerMediaFetch(query.site_id);
}

/** 登录需要鉴权的本地服务。 */
async function login() {
  message.value = '';
  try {
    await api.login(username.value, password.value);
    loggedIn.value = true;
    if (!isPlaybackLayout.value) await refresh();
  } catch (error) {
    message.value = error instanceof Error ? error.message : 'Login failed';
  }
}

/** 保存单个站点凭据。 */
async function saveSiteCredential(site: Site) {
  message.value = '';
  siteActions.value[site.id] = 'save';
  const draft = siteCredentials.value[site.id] ?? { user_agent: '', cookie: '' };
  try {
    const saved = await api.saveSiteCredential(site.id, {
      site_id: site.id,
      base_url: site.base_url,
      user_agent: draft.user_agent,
      cookie: draft.cookie,
      has_cookie: site.has_cookie,
    });
    siteCredentials.value[site.id] = { user_agent: saved.user_agent, cookie: '' };
    message.value = `Credential saved for ${site.name}`;
    await refresh(false);
  } catch (error) {
    message.value = error instanceof Error ? error.message : 'Failed to save site credential';
  } finally {
    siteActions.value[site.id] = '';
  }
}

/** 保存单个站点的自动签到配置。 */
async function saveSiteAttendance(siteID: string) {
  const attendance = siteAttendances.value[siteID];
  if (!attendance) return;
  message.value = '';
  siteActions.value[siteID] = 'attendance';
  try {
    siteAttendances.value[siteID] = await api.saveSiteAttendance(siteID, {
      enabled: attendance.enabled,
      time_of_day: attendance.time_of_day,
      timezone: attendance.timezone,
    });
    message.value = '自动签到设置已保存';
  } catch (error) {
    message.value = error instanceof Error ? error.message : '自动签到设置保存失败';
  } finally {
    siteActions.value[siteID] = '';
  }
}

/** 抓取单个站点并刷新数据库列表。 */
async function fetchSite(siteID: string, request: SiteFetchRequest) {
  message.value = '';
  siteActions.value[siteID] = 'fetch';
  try {
    const result = await startSiteFetch(siteID, request, 'manual');
    message.value = `扫描任务已提交：${result.id}`;
  } catch (error) {
    message.value = error instanceof Error ? error.message : 'Fetch failed';
  } finally {
    siteActions.value[siteID] = '';
  }
}

/** 保存全局站点扫描页数限制。 */
async function saveFetchSettings(settings: FetchSettings) {
  try {
    fetchSettings.value = await api.saveFetchSettings(settings);
    message.value = '抓取设置已保存';
  } catch (error) {
    message.value = error instanceof Error ? error.message : '抓取设置保存失败';
  }
}

/** 保存 qBittorrent 配置。 */
async function saveQBittorrent() {
  message.value = '';
  try {
    const payload = {
      ...qbConfig.value,
      tags: qbTagsText.value
        .split(',')
        .map((tag) => tag.trim())
        .filter(Boolean),
    };
    const saved = await api.saveQBittorrent(payload);
    qbConfig.value = saved;
    qbTagsText.value = saved.tags?.join(', ') ?? '';
    qbFilterBuckets = new Map();
    resetQBStatusPolling();
    message.value = 'qBittorrent settings saved';
  } catch (error) {
    message.value = error instanceof Error ? error.message : 'Failed to save qBittorrent settings';
  }
}

/** 保存网络代理配置。 */
async function saveNetwork() {
  message.value = '';
  try {
    const saved = await api.saveNetwork(networkConfig.value);
    networkConfig.value = saved;
    message.value = '网络代理设置已保存';
  } catch (error) {
    message.value = error instanceof Error ? error.message : '保存网络代理设置失败';
  }
}

/** 预览站点种子并确认下载文件。 */
async function openDownloadDialog(torrent: Torrent) {
  downloadFiles.value = {};
  downloadOptions.value = { paused: false, category: qbConfig.value.category ?? '', save_path: '' };
  downloadDialogOpen.value = true;
  downloadDialogLoading.value = true;
  downloadDialogSending.value = false;
  downloadDialogError.value = '';
  downloadPreview.value = null;
  try {
    downloadPreview.value = await api.previewTorrentDownload(torrent.site_id, torrent.id);
    downloadFiles.value = Object.fromEntries(downloadPreview.value.files.map((f) => [f.index, 1]));
  } catch (error) {
    downloadDialogError.value = error instanceof Error ? error.message : 'Failed to preview download';
    downloadPreview.value = null;
  } finally {
    downloadDialogLoading.value = false;
  }
}

/** 在未发送时关闭下载确认弹窗。 */
function closeDownloadDialog() {
  if (downloadDialogSending.value) {
    return;
  }
  downloadDialogOpen.value = false;
  downloadPreview.value = null;
  downloadDialogError.value = '';
}

/** 发送当前确认的 torrent 到 qB。 */
async function sendDownload() {
  if (!downloadPreview.value?.info_hash || !selectedDownloadFiles.value.length || downloadDialogSending.value) {
    return;
  }
  downloadDialogSending.value = true;
  downloadDialogError.value = '';
  try {
    const result = await api.sendTorrentDownload(downloadPreview.value.site_id, downloadPreview.value.torrent_id, {
      ...downloadOptions.value,
      info_hash: downloadPreview.value.info_hash,
      files: selectedDownloadFiles.value,
    });
    message.value = result.status === 'exists' ? '任务已存在，未修改其文件选择。' : '已发送到 qBittorrent';
    downloadDialogOpen.value = false;
    await refresh(false);
  } catch (error) {
    downloadDialogError.value = error instanceof Error ? error.message : 'Failed to send download';
  } finally {
    downloadDialogSending.value = false;
  }
}

/** 显式同步 qB 状态并刷新媒体卡片快照。 */
async function syncQBittorrent() {
  message.value = '';
  qbSyncing.value = true;
  try {
    const result = await api.syncQB();
    markQBStatusReady();
    message.value = `qB 同步：匹配 ${result.torrent_matched ?? 0}，更新 ${result.torrent_updated ?? 0}，移除 ${result.torrent_removed ?? 0}`;
    await refresh(false);
    triggerQBPoll(true);
  } catch (error) {
    message.value = error instanceof Error ? error.message : 'qB sync failed';
  } finally {
    qbSyncing.value = false;
  }
}

/** 控制单个 qB 任务暂停或恢复并刷新媒体快照。 */
async function controlTorrentQB(torrent: Torrent, action: 'start' | 'stop') {
  const key = `${torrent.site_id}:${torrent.id}`;
  qbActioning.value = key;
  message.value = '';
  try {
    const status = await api.controlTorrentQB(torrent.site_id, torrent.id, action);
    const completed = (status.progress ?? torrent.qb_status?.progress ?? 0) >= 1;
    status.state =
      action === 'stop' ? (completed ? 'stoppedUP' : 'stoppedDL') : completed ? 'uploading' : 'downloading';
    if (action === 'stop') {
      status.download_speed = 0;
      status.upload_speed = 0;
    }
    status.fetched_at = new Date().toISOString();
    message.value = action === 'stop' ? 'qB 任务已暂停' : 'qB 任务已恢复';
    torrent.qb_status = status;
    const optimisticUntil = Date.now() + qbOptimisticUpdateDelayMs;
    qbOptimisticUntil.set(key, optimisticUntil);
    window.setTimeout(() => {
      if (qbOptimisticUntil.get(key) !== optimisticUntil) return;
      qbOptimisticUntil.delete(key);
      triggerQBPoll(true);
    }, qbOptimisticUpdateDelayMs);
  } catch (error) {
    message.value = error instanceof Error ? error.message : 'qB control failed';
  } finally {
    qbActioning.value = '';
  }
}

/** 使用浏览器或桌面系统默认浏览器打开 qBittorrent WebUI。 */
async function openQBittorrent() {
  if (!qbConfig.value.url.trim()) {
    message.value = '请先配置 qBittorrent WebUI URL';
    return;
  }

  try {
    const nexusHostname = isWailsDesktop() ? '' : window.location.hostname;
    const target = resolveQBWebUIURL(qbConfig.value.url, nexusHostname);
    await openExternalURL(target);
  } catch (error) {
    message.value = error instanceof Error ? error.message : '无法打开 qBittorrent WebUI';
  }
}

onMounted(async () => {
  try {
    session.value = await api.session();
    loggedIn.value = !session.value.requires_login;
    if (loggedIn.value && !isPlaybackLayout.value) {
      await refresh();
    }
  } catch (error) {
    loading.value = false;
    message.value = error instanceof Error ? error.message : 'Failed to connect to service';
  }
});

watch(isPlaybackLayout, (playbackLayout, previous) => {
  if (!playbackLayout && previous && loggedIn.value) void refresh();
});
</script>

<template>
  <NConfigProvider :theme-overrides="themeOverrides">
    <NGlobalStyle />
    <div v-if="isPlaybackLayout && !showLogin" class="playback-app-shell">
      <header class="playback-app-header">
        <RouterLink :to="playbackReturn.path" class="playback-brand">
          <NIcon :component="Database" size="25" class="brand-icon" />
          <span>
            <strong>NexusBridge</strong>
            <small>{{ currentTitle }}</small>
          </span>
        </RouterLink>
        <RouterLink v-slot="{ href, navigate }" :to="playbackReturn.path" custom>
          <NButton tag="a" :href="href" secondary @click="navigate">{{ playbackReturn.label }}</NButton>
        </RouterLink>
      </header>
      <RouterView />
    </div>

    <NLayout v-else class="app-shell" has-sider>
      <NLayoutSider class="desktop-sider" bordered :width="248">
        <div class="brand-block sider-brand">
          <NIcon :component="Database" size="28" class="brand-icon" />
          <div>
            <h1>NexusBridge</h1>
            <p>Local PT bridge</p>
          </div>
        </div>

        <nav class="side-nav">
          <RouterLink v-for="item in navItems" :key="item.key" v-slot="{ href, navigate }" :to="item.to" custom>
            <NButton
              tag="a"
              :href="href"
              :type="activePage === item.key ? 'primary' : 'default'"
              :secondary="activePage !== item.key"
              block
              @click="navigate"
            >
              <template #icon>
                <NIcon :component="item.icon" />
              </template>
              {{ item.label }}
            </NButton>
          </RouterLink>
        </nav>

        <div class="side-section">
          <p>工具</p>
          <NButton block secondary :disabled="!qbConfig.url.trim()" @click="openQBittorrent">
            <template #icon>
              <NIcon :component="ExternalLink" />
            </template>
            打开 qB WebUI
          </NButton>
        </div>

        <div class="side-section">
          <p>设置</p>
          <RouterLink v-for="item in settingsItems" :key="item.key" v-slot="{ href, navigate }" :to="item.to" custom>
            <NButton
              tag="a"
              :href="href"
              :type="activePage === 'settings' && activeSettingsPage === item.key ? 'primary' : 'default'"
              :secondary="activePage !== 'settings' || activeSettingsPage !== item.key"
              block
              @click="navigate"
            >
              <template #icon>
                <NIcon :component="item.icon" />
              </template>
              {{ item.label }}
            </NButton>
          </RouterLink>
        </div>
      </NLayoutSider>

      <NLayout>
        <NLayoutHeader v-if="activePage === 'media' && !showLogin" class="app-header media-header" bordered>
          <div class="media-heading">
            <h2>{{ currentTitle }}</h2>
            <span class="muted">{{ torrentTotal.toLocaleString() }} 条</span>
          </div>
          <NButton secondary :loading="qbSyncing" @click="syncQBittorrent">同步 qB</NButton>
          <NButton
            type="primary"
            :loading="fetchingLatest"
            :disabled="loading"
            @click="triggerMediaFetch(mediaQuery.site_id, true)"
          >
            <template #icon><NIcon :component="RefreshCw" /></template>
            获取最新
          </NButton>
        </NLayoutHeader>
        <NLayoutHeader v-else class="app-header" bordered>
          <div class="brand-block mobile-brand">
            <NIcon :component="Database" size="26" class="brand-icon" />
            <div>
              <h1>NexusBridge</h1>
              <p>{{ currentTitle }}</p>
            </div>
          </div>
          <div class="page-title">
            <strong>{{ currentTitle }}</strong>
            <span>{{ health?.addr ?? '0.0.0.0:8090' }}</span>
          </div>
          <NButton
            v-if="!showLogin && activePage !== 'libraries' && activePage !== 'logs' && activePage !== 'videos'"
            type="primary"
            :loading="loading"
            @click="() => refresh()"
          >
            <template #icon>
              <NIcon :component="RefreshCw" />
            </template>
            Refresh
          </NButton>
        </NLayoutHeader>

        <NLayoutContent class="app-content">
          <NCard v-if="showLogin" class="login-card" title="Sign in" :bordered="false">
            <NForm @submit.prevent="login">
              <NFormItem label="Username">
                <NInput v-model:value="username" autocomplete="username" />
              </NFormItem>
              <NFormItem label="Password">
                <NInput
                  v-model:value="password"
                  type="password"
                  show-password-on="click"
                  autocomplete="current-password"
                />
              </NFormItem>
              <NButton type="primary" attr-type="submit" block>
                <template #icon>
                  <NIcon :component="ShieldCheck" />
                </template>
                Sign in
              </NButton>
            </NForm>
          </NCard>

          <template v-else>
            <RouterView v-slot="{ Component }">
              <section v-if="activePage === 'settings'" class="settings-page">
                <nav class="settings-tabs">
                  <RouterLink
                    v-for="item in settingsItems"
                    :key="item.key"
                    v-slot="{ href, navigate }"
                    :to="item.to"
                    custom
                  >
                    <NButton
                      tag="a"
                      :href="href"
                      :type="activeSettingsPage === item.key ? 'primary' : 'default'"
                      :secondary="activeSettingsPage !== item.key"
                      @click="navigate"
                    >
                      <template #icon>
                        <NIcon :component="item.icon" />
                      </template>
                      {{ item.label }}
                    </NButton>
                  </RouterLink>
                </nav>

                <component :is="Component" v-bind="currentViewProps" v-on="currentViewListeners" />
              </section>
              <component :is="Component" v-else v-bind="currentViewProps" v-on="currentViewListeners" />
            </RouterView>
          </template>
        </NLayoutContent>
      </NLayout>
    </NLayout>

    <nav v-if="!showLogin && !isPlaybackLayout" class="mobile-bottom-nav">
      <RouterLink v-for="item in navItems" :key="item.key" :to="item.to" :class="{ active: activePage === item.key }">
        <NIcon :component="item.icon" />
        <span>{{ item.label }}</span>
      </RouterLink>
    </nav>

    <NModal
      v-if="!isPlaybackLayout"
      v-model:show="downloadDialogOpen"
      preset="card"
      title="添加到 qBittorrent"
      class="download-modal"
      :mask-closable="!downloadDialogSending"
      :closable="!downloadDialogSending"
      @close="closeDownloadDialog"
    >
      <NAlert v-if="downloadDialogLoading" type="info" :bordered="false"> 正在读取标题和文件清单… </NAlert>
      <NAlert v-if="downloadDialogError" type="warning" :bordered="false" class="dialog-alert">
        {{ downloadDialogError }}
      </NAlert>
      <NForm v-if="downloadPreview" class="dialog-form">
        <strong class="text-break">{{ downloadPreview.original_title }}</strong>
        <NFormItem label="保存路径"
          ><NInput v-model:value="downloadOptions.save_path" placeholder="使用 qB 默认路径"
        /></NFormItem>
        <NFormItem label="分类"><NInput v-model:value="downloadOptions.category" placeholder="默认分类" /></NFormItem>
        <QBFilePicker
          v-model="downloadFiles"
          :files="downloadPreview.files"
          preview
          :disabled="downloadDialogSending"
        />
        <NCheckbox v-model:checked="downloadOptions.paused">添加后保持暂停</NCheckbox>
      </NForm>

      <template #footer>
        <NSpace justify="end">
          <NButton :disabled="downloadDialogSending" @click="closeDownloadDialog">取消</NButton>
          <NButton
            type="primary"
            :loading="downloadDialogSending"
            :disabled="downloadDialogLoading || !downloadPreview?.info_hash || !selectedDownloadFiles.length"
            @click="sendDownload"
          >
            发送到 qBittorrent
          </NButton>
        </NSpace>
      </template>
    </NModal>
  </NConfigProvider>
</template>
