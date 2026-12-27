<!-- 应用壳负责页面导航、共享状态和跨组件操作协调。 -->
<script setup lang="ts">
import {
  CloudDownload,
  Clapperboard,
  Database,
  ExternalLink,
  Film,
  FolderOpen,
  Globe,
  KeyRound,
  Network,
  RefreshCw,
  ScrollText,
  Settings,
  ShieldCheck,
} from '@lucide/vue';
import { resolvePlaybackReturn } from './utils/playbackReturn';
import { computed, onMounted, ref, useTemplateRef, watch } from 'vue';
import {
  createDiscreteApi,
  NButton,
  NCard,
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
  type GlobalThemeOverrides,
} from 'naive-ui';
import { RouterLink, RouterView, useRoute } from 'vue-router';
import { api } from './api';
import TorrentDownloadDialog from './views/media/TorrentDownloadDialog.vue';
import { useQBStatusPolling } from './composables/useQBStatusPolling';
import { useSiteFetchJobs } from './composables/useSiteFetchJobs';
import { createDefaultQBittorrentConfig, resolveQBWebUIURL } from './config/qbittorrent';
import { resolveSiteName } from './utils/labels';
import { isWailsDesktop, openExternalURL } from './utils/runtime';
import type {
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

const desktopNavItems = navItems.filter((item) => item.key !== 'settings');

const settingsItems: Array<{ key: SettingsPageKey; label: string; icon: typeof KeyRound; to: string }> = [
  { key: 'sites', label: '站点设置', icon: KeyRound, to: '/settings/sites' },
  { key: 'media-libraries', label: '媒体库设置', icon: Film, to: '/settings/media-libraries' },
  { key: 'network', label: '网络代理', icon: Globe, to: '/settings/network' },
  { key: 'qbittorrent', label: 'qBittorrent', icon: Database, to: '/settings/qbittorrent' },
  { key: 'mihomo', label: 'Mihomo', icon: Network, to: '/settings/mihomo' },
];

const route = useRoute();
const session = ref<Session | null>(null);
const loggedIn = ref(false);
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
const downloadDialog = useTemplateRef('downloadDialog');
const loading = ref(true);
const qbSyncing = ref(false);
const qbActioning = ref('');
const qbSaving = ref(false);
const networkSaving = ref(false);
const fetchSettingsSaving = ref(false);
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
const isPlaybackLayout = computed(() => route.meta.layout === 'playback');

const playbackReturn = computed(() => resolvePlaybackReturn(route));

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
      return { revision: videosRevision.value, sites: sites.value };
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
        savingFetchSettings: fetchSettingsSaving.value,
      };
    case 'settings-network':
      return { config: networkConfig.value, saving: networkSaving.value };
    case 'settings-qbittorrent':
      return {
        config: qbConfig.value,
        tagsText: qbTagsText.value,
        connected: qbConnected.value,
        polling: qbPolling.value,
        syncing: qbSyncing.value,
        saving: qbSaving.value,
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
        download: (torrent: Torrent) => downloadDialog.value?.open(torrent),
        controlQb: controlTorrentQB,
        queryChange: handleMediaQueryChange,
        message: setMessage,
      };
    case 'files':
    case 'libraries':
    case 'library-detail':
    case 'settings-media-libraries':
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

type MessageType = 'info' | 'success' | 'warning' | 'error';

function notify(text: string, type: MessageType = 'info') {
  if (text) floatingMessage[type](text, { duration: 3200, closable: true });
}

function notifyError(title: string, error: unknown) {
  let detail = error instanceof Error ? error.message : '';
  if (detail === 'invalid credentials') detail = '用户名或密码错误';
  if (detail === 'Failed to fetch') detail = '无法连接服务，请检查网络';
  notify(detail ? `${title}：${detail}` : title, 'error');
}

/** 兼容仅发送文本的旧组件，显式级别优先。 */
function setMessage(text: string, type?: MessageType) {
  if (type) return notify(text, type);
  if (/失败(?! 0)|错误|异常|无法|failed|error/i.test(text)) return notify(text, 'error');
  if (/请先|请重新|已存在|需处理 [1-9]/.test(text)) return notify(text, 'warning');
  if (/已|成功|完成/.test(text)) return notify(text, 'success');
  notify(text);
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

/** 刷新设置和数据库快照。 */
async function refresh() {
  const pageVersion = torrentPageRequestVersion;
  loading.value = true;
  try {
    const [siteData, torrentData, fetchSettingsData, fetchJobData] = await Promise.all([
      api.sites(),
      activePage.value === 'media' ? api.torrents(mediaQuery.value) : undefined,
      api.getFetchSettings(),
      api.getSiteFetchJobs(undefined, 100),
    ]);
    const attendanceRequest = Promise.allSettled(siteData.map((site) => api.getSiteAttendance(site.id)));
    const [qbData, networkData] = await Promise.all([api.getQBittorrent(), api.getNetwork()]);
    const attendanceResults = await attendanceRequest;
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
    notifyError('加载应用数据失败', error);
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
    notifyError('媒体列表加载失败', error);
  } finally {
    if (requestVersion === torrentPageRequestVersion) loading.value = false;
  }
}

const { merge: mergeFetchJobs, monitor: monitorFetchJob } = useSiteFetchJobs({
  jobs: fetchJobs,
  onSettled: (siteID, job) => {
    if (!fetchingSites.value.delete(siteID) || activePage.value !== 'media') return;
    if (!job || job.status !== 'completed') {
      const name = resolveSiteName(siteID, sites.value);
      notify(
        name + (job ? ' 抓取异常，请查看扫描记录' : ' 无法获取扫描状态'),
        job?.status === 'failed' ? 'error' : 'warning',
      );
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
    if (manual) notify('请先在站点设置中配置 Cookie', 'warning');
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
    const name = eligibleSites[index].name;
    return [result.reason instanceof Error ? `${name}：${result.reason.message}` : name];
  });
  if (failures.length) notify('抓取提交失败：' + failures.join('；'), 'error');
  else if (manual) notify(`正在获取 ${eligibleSites.length} 个站点的最新种子`);
}

/** 响应媒体分页、筛选和首页自动抓取。 */
async function handleMediaQueryChange(query: Omit<TorrentPageQuery, 'sort_by' | 'sort_direction'>) {
  await loadTorrentPage({ ...query, sort_by: 'published_at', sort_direction: 'desc' });
  await triggerMediaFetch(query.site_id);
}

/** 登录需要鉴权的本地服务。 */
async function login() {
  try {
    await api.login(username.value, password.value);
    loggedIn.value = true;
    if (!isPlaybackLayout.value) await refresh();
  } catch (error) {
    notifyError('登录失败', error);
  }
}

/** 保存单个站点凭据。 */
async function saveSiteCredential(site: Site) {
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
    notify(`${site.name} 的站点凭据已保存`, 'success');
    await refresh();
  } catch (error) {
    notifyError('保存站点凭据失败', error);
  } finally {
    siteActions.value[site.id] = '';
  }
}

/** 保存单个站点的自动签到配置。 */
async function saveSiteAttendance(siteID: string) {
  const attendance = siteAttendances.value[siteID];
  if (!attendance) return;
  siteActions.value[siteID] = 'attendance';
  try {
    siteAttendances.value[siteID] = await api.saveSiteAttendance(siteID, {
      enabled: attendance.enabled,
      time_of_day: attendance.time_of_day,
      timezone: attendance.timezone,
    });
    notify('自动签到设置已保存', 'success');
  } catch (error) {
    notifyError('自动签到设置保存失败', error);
  } finally {
    siteActions.value[siteID] = '';
  }
}

/** 抓取单个站点并刷新数据库列表。 */
async function fetchSite(siteID: string, request: SiteFetchRequest) {
  siteActions.value[siteID] = 'fetch';
  try {
    const result = await startSiteFetch(siteID, request, 'manual');
    notify(`扫描任务已提交：${result.id}`, 'success');
  } catch (error) {
    notifyError('提交扫描任务失败', error);
  } finally {
    siteActions.value[siteID] = '';
  }
}

/** 保存全局站点扫描页数限制。 */
async function saveFetchSettings(settings: FetchSettings) {
  if (fetchSettingsSaving.value) return;
  fetchSettingsSaving.value = true;
  try {
    fetchSettings.value = await api.saveFetchSettings(settings);
    notify('抓取设置已保存', 'success');
  } catch (error) {
    notifyError('抓取设置保存失败', error);
  } finally {
    fetchSettingsSaving.value = false;
  }
}

/** 保存 qBittorrent 配置。 */
async function saveQBittorrent() {
  if (qbSaving.value) return;
  qbSaving.value = true;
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
    notify('qBittorrent 设置已保存', 'success');
  } catch (error) {
    notifyError('保存 qBittorrent 设置失败', error);
  } finally {
    qbSaving.value = false;
  }
}

/** 保存网络代理配置。 */
async function saveNetwork() {
  if (networkSaving.value) return;
  networkSaving.value = true;
  try {
    const saved = await api.saveNetwork(networkConfig.value);
    networkConfig.value = saved;
    notify('网络代理设置已保存', 'success');
  } catch (error) {
    notifyError('保存网络代理设置失败', error);
  } finally {
    networkSaving.value = false;
  }
}

/** 显式同步 qB 状态并刷新媒体卡片快照。 */
async function syncQBittorrent() {
  if (qbSyncing.value) return;
  qbSyncing.value = true;
  try {
    const result = await api.syncQB();
    markQBStatusReady();
    notify(
      `qB 同步：匹配 ${result.torrent_matched ?? 0}，更新 ${result.torrent_updated ?? 0}，移除 ${result.torrent_removed ?? 0}`,
      'success',
    );
    if (activePage.value === 'media') await loadTorrentPage();
    triggerQBPoll(true);
  } catch (error) {
    notifyError('同步 qB 状态失败', error);
  } finally {
    qbSyncing.value = false;
  }
}

/** 控制单个 qB 任务暂停或恢复并刷新媒体快照。 */
async function controlTorrentQB(torrent: Torrent, action: 'start' | 'stop') {
  const key = `${torrent.site_id}:${torrent.id}`;
  qbActioning.value = key;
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
    notify(action === 'stop' ? 'qB 任务已暂停' : 'qB 任务已恢复', 'success');
    torrent.qb_status = status;
    const optimisticUntil = Date.now() + qbOptimisticUpdateDelayMs;
    qbOptimisticUntil.set(key, optimisticUntil);
    window.setTimeout(() => {
      if (qbOptimisticUntil.get(key) !== optimisticUntil) return;
      qbOptimisticUntil.delete(key);
      triggerQBPoll(true);
    }, qbOptimisticUpdateDelayMs);
  } catch (error) {
    notifyError('操作 qB 任务失败', error);
  } finally {
    qbActioning.value = '';
  }
}

/** 使用浏览器或桌面系统默认浏览器打开 qBittorrent WebUI。 */
async function openQBittorrent() {
  if (!qbConfig.value.url.trim()) {
    notify('请先配置 qBittorrent WebUI 地址', 'warning');
    return;
  }

  try {
    const nexusHostname = isWailsDesktop() ? '' : window.location.hostname;
    const target = resolveQBWebUIURL(qbConfig.value.url, nexusHostname);
    await openExternalURL(target);
  } catch (error) {
    notifyError('无法打开 qBittorrent WebUI', error);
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
    notifyError('连接服务失败', error);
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
        <RouterLink :to="playbackReturn.to" class="playback-brand">
          <NIcon :component="Database" size="25" class="brand-icon" />
          <span>
            <strong>NexusBridge</strong>
            <small>{{ currentTitle }}</small>
          </span>
        </RouterLink>
        <RouterLink v-slot="{ href, navigate }" :to="playbackReturn.to" custom>
          <NButton tag="a" :href="href" secondary @click="navigate">{{ playbackReturn.label }}</NButton>
        </RouterLink>
      </header>
      <RouterView />
    </div>

    <NLayout v-else class="app-shell" has-sider>
      <NLayoutSider class="desktop-sider" bordered :width="248">
        <div class="brand-block sider-brand">
          <NIcon :component="Database" size="28" class="brand-icon" />
          <h1>NexusBridge</h1>
        </div>

        <nav class="side-nav">
          <RouterLink v-for="item in desktopNavItems" :key="item.key" v-slot="{ href, navigate }" :to="item.to" custom>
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
          </div>
        </NLayoutHeader>

        <NLayoutContent class="app-content">
          <NCard v-if="showLogin" class="login-card" title="登录" :bordered="false">
            <NForm @submit.prevent="login">
              <NFormItem label="用户名">
                <NInput v-model:value="username" autocomplete="username" />
              </NFormItem>
              <NFormItem label="密码">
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
                登录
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

    <TorrentDownloadDialog
      ref="downloadDialog"
      :active="!isPlaybackLayout"
      :default-category="qbConfig.category"
      :refresh="refresh"
      @message="setMessage"
    />
  </NConfigProvider>
</template>
