/** 封装 WebUI 调用 NexusBridge HTTP API 的统一入口。 */

import type {
  QBFileList,
  QBFileChange,
  QBFileAction,
  DownloadSelection,
  DeletedResult,
  DownloadResult,
  DownloadPreview,
  FileBrowseRequest,
  FileBrowseResult,
  FileFavoritesResult,
  SaveFileFavoritesRequest,
  FetchSettings,
  Health,
  LogSnapshot,
  NetworkConfig,
  MihomoProviderCreateRequest,
  MihomoSettings,
  MihomoAction,
  MihomoConnection,
  MihomoDetail,
  MihomoInstance,
  MihomoInstances,
  MihomoPlan,
  MihomoPreview,
  MihomoProbe,
  MihomoProvider,
  MihomoSubscription,
  PlaybackTorrent,
  QBittorrentConfig,
  QBSyncResult,
  QBPollResult,
  QBCategoriesResult,
  QBTagsResult,
  QBTorrentStatus,
  RecoveryPreview,
  RecoveryPreviewRequest,
  TorrentSizeIndexStatus,
  RecoveryRequest,
  RecoveryActionResult,
  RecoveryBatchRequest,
  RecoveryBatchResult,
  RecoveryResult,
  RecoveryScanRequest,
  RecoveryScanResult,
  Session,
  Site,
  MediaFilterOptions,
  SiteAttendance,
  SiteAttendanceInput,
  SiteCredential,
  SiteSchedule,
  SiteScheduleInput,
  PlaybackContext,
  TorrentPage,
  TorrentPageQuery,
  VideoPage,
  VideoPageQuery,
  SiteFetchJob,
  SiteFetchRequest,
  SeriesDetail,
  SeriesSelectionRequest,
  MediaLibraryDetail,
  MediaLibrarySaveRequest,
  MediaLibrarySummary,
  SubtitleScanSettings,
} from './types';

/** 发送 API 请求并统一解析错误响应。 */
async function request<T>(path: string, init?: RequestInit): Promise<T> {
  const response = await fetch(path, {
    headers: {
      'Content-Type': 'application/json',
      ...(init?.headers ?? {}),
    },
    ...init,
  });
  if (!response.ok) {
    let detail = `${response.status} ${response.statusText}`;
    try {
      const body = (await response.clone().json()) as { error?: string };
      if (body.error) {
        detail = body.error;
      }
    } catch {
      const text = await response.text();
      if (text.trim()) {
        detail = text.trim();
      }
    }
    throw new Error(detail);
  }
  if (response.status === 204) {
    return undefined as T;
  }
  return response.json() as Promise<T>;
}

/** 任务写入成功后通知轮询器，避免预览、查询等只读操作触发刷新。 */
async function changeQBTask<T>(path: string, init: RequestInit): Promise<T> {
  const result = await request<T>(path, init);
  window.dispatchEvent(new Event('nexusbridge:qb-changed'));
  return result;
}

const mihomoInstances = '/api/settings/mihomo/instances';
const mihomoInstance = (id: string) => `${mihomoInstances}/${encodeURIComponent(id)}`;

export const api = {
  session: () => request<Session>('/api/session'),
  login: (username: string, password: string) =>
    request<{ token: string }>('/api/session/login', {
      method: 'POST',
      body: JSON.stringify({ username, password }),
    }),
  health: () => request<Health>('/api/health'),
  logs: (limit = 500) => request<LogSnapshot>(`/api/logs?limit=${Math.max(1, Math.trunc(limit))}`),
  sites: () => request<Site[]>('/api/sites'),
  getMediaFilterOptions: (siteID: string) =>
    request<MediaFilterOptions>(`/api/sites/${encodeURIComponent(siteID)}/media-filter-options`),
  getSiteCredential: (siteID: string) => request<SiteCredential>(`/api/sites/${siteID}/credential`),
  saveSiteCredential: (siteID: string, credential: SiteCredential) =>
    request<SiteCredential>(`/api/sites/${siteID}/credential`, {
      method: 'POST',
      body: JSON.stringify(credential),
    }),
  getSiteAttendance: (siteID: string) => request<SiteAttendance>(`/api/sites/${encodeURIComponent(siteID)}/attendance`),
  saveSiteAttendance: (siteID: string, attendance: SiteAttendanceInput) =>
    request<SiteAttendance>(`/api/sites/${encodeURIComponent(siteID)}/attendance`, {
      method: 'POST',
      body: JSON.stringify(attendance),
    }),
  /** 封面及可选的文件截图地址由服务端按完整任务清单提供。 */
  videos: (query: VideoPageQuery, refresh = false, signal?: AbortSignal) => {
    const params = new URLSearchParams({
      offset: String(query.offset),
      limit: String(query.limit),
      sort: query.sort,
      source: query.source,
    });
    if (query.q.trim()) params.set('q', query.q.trim());
    if (refresh) params.set('refresh', 'true');
    return request<VideoPage>('/api/videos?' + params, { signal });
  },
  torrents: (query: TorrentPageQuery) => {
    const params = new URLSearchParams({
      offset: String(query.offset),
      limit: String(query.limit),
      include_pinned: String(query.include_pinned),
      sort_by: query.sort_by ?? 'published_at',
      sort_direction: query.sort_direction ?? 'desc',
    });
    if (query.site_id) params.set('site_id', query.site_id);
    if (query.q?.trim()) params.set('q', query.q.trim());
    if (query.qb_task) params.set('qb_task', query.qb_task);
    if (query.qb_progress) params.set('qb_progress', query.qb_progress);
    for (const category of query.categories ?? []) params.append('category', category);
    for (const checkbox of query.site_checkboxes ?? []) params.append('site_checkbox', checkbox);
    for (const promotion of query.promotions ?? []) params.append('promotion', promotion);
    return request<TorrentPage>(`/api/torrents?${params.toString()}`);
  },
  getTorrentPlayback: (siteID: string, torrentID: string, fileName = '') => {
    const params = new URLSearchParams();
    if (fileName) params.set('file', fileName);
    const query = params.size ? `?${params.toString()}` : '';
    return request<PlaybackContext>(
      `/api/torrents/${encodeURIComponent(siteID)}/${encodeURIComponent(torrentID)}/playback${query}`,
    );
  },
  getQBPlayback: (hash: string, fileName = '') => {
    const params = new URLSearchParams();
    if (fileName) params.set('file', fileName);
    const query = params.size ? `?${params.toString()}` : '';
    return request<PlaybackContext>(`/api/playback/qb/${encodeURIComponent(hash)}${query}`);
  },
  playbackAudio: async (source: string, startMs: number, signal: AbortSignal) => {
    const url = new URL(source, location.href);
    url.searchParams.set('audio_ms', String(startMs));
    const response = await fetch(url, { signal });
    if (!response.ok) throw new Error('无法获取兼容音频，请检查服务端 FFmpeg');
    return response.arrayBuffer();
  },
  getFilePlayback: (path: string) => {
    const params = new URLSearchParams({ path });
    return request<PlaybackContext>(`/api/playback/file?${params.toString()}`);
  },
  savePlaybackExternalSubtitle: (videoPath: string, subtitlePath: string) =>
    request('/api/playback/external-subtitle', {
      method: 'PUT',
      body: JSON.stringify({ video_path: videoPath, subtitle_path: subtitlePath }),
    }),
  deletePlaybackExternalSubtitle: (videoPath: string) => {
    const params = new URLSearchParams({ path: videoPath });
    return request<void>(`/api/playback/external-subtitle?${params.toString()}`, { method: 'DELETE' });
  },
  getMediaLibraries: () => request<MediaLibrarySummary[]>('/api/media-libraries'),
  getMediaLibrary: (id: string) => request<MediaLibraryDetail>(`/api/media-libraries/${encodeURIComponent(id)}`),
  createMediaLibrary: (payload: MediaLibrarySaveRequest) =>
    request<MediaLibraryDetail>('/api/media-libraries', {
      method: 'POST',
      body: JSON.stringify(payload),
    }),
  updateMediaLibrary: (id: string, payload: MediaLibrarySaveRequest) =>
    request<MediaLibraryDetail>(`/api/media-libraries/${encodeURIComponent(id)}`, {
      method: 'PUT',
      body: JSON.stringify(payload),
    }),
  deleteMediaLibrary: (id: string) =>
    request<DeletedResult>(`/api/media-libraries/${encodeURIComponent(id)}`, { method: 'DELETE' }),
  scanMediaLibrary: (id: string) =>
    request<MediaLibraryDetail>(`/api/media-libraries/${encodeURIComponent(id)}/scan`, { method: 'POST' }),
  getSubtitleScanSettings: () => request<SubtitleScanSettings>('/api/settings/media-libraries'),
  saveSubtitleScanSettings: (settings: SubtitleScanSettings) =>
    request<SubtitleScanSettings>('/api/settings/media-libraries', {
      method: 'PUT',
      body: JSON.stringify(settings),
    }),
  selectSeriesVideo: (id: string, payload: SeriesSelectionRequest) =>
    request<SeriesDetail>(`/api/series/${encodeURIComponent(id)}/selection`, {
      method: 'POST',
      body: JSON.stringify(payload),
    }),
  getSeriesPlayback: (id: string, path = '') => {
    const params = new URLSearchParams();
    if (path) params.set('path', path);
    const query = params.size ? `?${params.toString()}` : '';
    return request<PlaybackContext>(`/api/series/${encodeURIComponent(id)}/playback${query}`);
  },
  getPlaybackTorrents: (excludeSiteID: string, excludeTorrentID: string, limit = 20) => {
    const params = new URLSearchParams({
      exclude_site_id: excludeSiteID,
      exclude_torrent_id: excludeTorrentID,
      limit: String(limit),
    });
    return request<PlaybackTorrent[]>(`/api/playback/torrents?${params.toString()}`);
  },
  fetchSite: (
    siteID: string,
    payload: SiteFetchRequest = { mode: 'incremental' },
    trigger: 'manual' | 'homepage' = 'manual',
  ) =>
    request<SiteFetchJob>(`/api/sites/${encodeURIComponent(siteID)}/fetch?trigger=${trigger}`, {
      method: 'POST',
      body: JSON.stringify(payload),
    }),
  getSiteFetchJobs: (siteID?: string, limit = 100) => {
    const params = new URLSearchParams({ limit: String(limit) });
    if (siteID) params.set('site_id', siteID);
    return request<SiteFetchJob[]>(`/api/site-fetch-jobs?${params.toString()}`);
  },
  getFetchSettings: () => request<FetchSettings>('/api/settings/fetch'),
  saveFetchSettings: (settings: FetchSettings) =>
    request<FetchSettings>('/api/settings/fetch', { method: 'POST', body: JSON.stringify(settings) }),
  getSiteSchedule: (siteID: string) => request<SiteSchedule>(`/api/sites/${encodeURIComponent(siteID)}/schedule`),
  saveSiteSchedule: (siteID: string, schedule: SiteScheduleInput) =>
    request<SiteSchedule>(`/api/sites/${encodeURIComponent(siteID)}/schedule`, {
      method: 'POST',
      body: JSON.stringify(schedule),
    }),
  getQBCategories: (refresh = false) =>
    request<QBCategoriesResult>(`/api/qb/categories${refresh ? '?refresh=true' : ''}`),
  createQBCategory: (name: string, savePath: string) =>
    request<QBCategoriesResult>('/api/qb/categories', {
      method: 'POST',
      body: JSON.stringify({ name, save_path: savePath }),
    }),
  getQBTags: (refresh = false) => request<QBTagsResult>(`/api/qb/tags${refresh ? '?refresh=true' : ''}`),
  createQBTags: (tags: string[]) =>
    request<QBTagsResult>('/api/qb/tags', {
      method: 'POST',
      body: JSON.stringify({ tags }),
    }),
  getFileFavorites: () => request<FileFavoritesResult>('/api/files/favorites'),
  saveFileFavorites: (payload: SaveFileFavoritesRequest) =>
    request<FileFavoritesResult>('/api/files/favorites', {
      method: 'PUT',
      body: JSON.stringify(payload),
    }),
  browseFiles: (path = '', options: Omit<FileBrowseRequest, 'path'> = {}) =>
    request<FileBrowseResult>('/api/files/browse', {
      method: 'POST',
      body: JSON.stringify({ ...options, path }),
    }),
  previewRecovery: (payload: RecoveryPreviewRequest) =>
    request<RecoveryPreview>('/api/qb/recovery/preview', {
      method: 'POST',
      body: JSON.stringify(payload),
    }),
  getTorrentSizeIndexStatus: () => request<TorrentSizeIndexStatus>('/api/qb/recovery/index'),
  rebuildTorrentSizeIndex: () => request<TorrentSizeIndexStatus>('/api/qb/recovery/index/rebuild', { method: 'POST' }),
  recoverFolder: (payload: RecoveryRequest) =>
    changeQBTask<RecoveryResult>('/api/qb/recovery', {
      method: 'POST',
      body: JSON.stringify(payload),
    }),
  controlRecoveryTorrent: (hash: string, action: 'start' | 'delete') =>
    changeQBTask<RecoveryActionResult>(`/api/qb/recovery/${encodeURIComponent(hash)}/action`, {
      method: 'POST',
      body: JSON.stringify({ action }),
    }),
  scanRecoveryCandidates: (payload: RecoveryScanRequest) =>
    request<RecoveryScanResult>('/api/qb/recovery/scan', {
      method: 'POST',
      body: JSON.stringify(payload),
    }),
  recoverFolders: (payload: RecoveryBatchRequest) =>
    changeQBTask<RecoveryBatchResult>('/api/qb/recovery/batch', {
      method: 'POST',
      body: JSON.stringify(payload),
    }),
  getQBittorrent: () => request<QBittorrentConfig>('/api/settings/qbittorrent'),
  saveQBittorrent: (config: QBittorrentConfig) =>
    request<QBittorrentConfig>('/api/settings/qbittorrent', {
      method: 'POST',
      body: JSON.stringify(config),
    }),
  getNetwork: () => request<NetworkConfig>('/api/settings/network'),
  saveNetwork: (config: NetworkConfig) =>
    request<NetworkConfig>('/api/settings/network', {
      method: 'POST',
      body: JSON.stringify(config),
    }),
  listMihomoInstances: () => request<MihomoInstances>(mihomoInstances),
  getMihomoInstance: (id: string) => request<MihomoDetail>(mihomoInstance(id)),
  saveMihomoInstance: (id: string, connection: MihomoConnection) =>
    request<MihomoInstance>(id ? mihomoInstance(id) : mihomoInstances, {
      method: id ? 'PUT' : 'POST',
      body: JSON.stringify(connection),
    }),
  deleteMihomoInstance: (id: string) => request<void>(mihomoInstance(id), { method: 'DELETE' }),
  probeMihomo: (id: string, address: string) =>
    request<MihomoProbe>(`${mihomoInstances}/probe`, {
      method: 'POST',
      body: JSON.stringify({ instance_id: id, address }),
    }),
  authorizeMihomo: (id: string, address: string, secret: string) =>
    request<void>(`${mihomoInstance(id)}/authorize`, { method: 'POST', body: JSON.stringify({ address, secret }) }),
  previewMihomo: (id: string, plan: MihomoPlan) =>
    request<MihomoPreview>(`${mihomoInstance(id)}/preview`, { method: 'POST', body: JSON.stringify(plan) }),
  confirmMihomo: (id: string, action: MihomoAction, token: string) =>
    request<MihomoInstance>(`${mihomoInstance(id)}/confirm`, {
      method: 'POST',
      body: JSON.stringify({ action, token }),
    }),
  cancelMihomo: (id: string, token: string) =>
    request<void>(`${mihomoInstance(id)}/cancel`, { method: 'POST', body: JSON.stringify({ token }), keepalive: true }),
  createMihomoProvider: (id: string, input: MihomoSubscription) =>
    request<void>(`${mihomoInstance(id)}/providers`, { method: 'POST', body: JSON.stringify(input) }),
  updateMihomoProvider: (id: string, name: string, url: string) =>
    request<void>(`${mihomoInstance(id)}/providers`, { method: 'PUT', body: JSON.stringify({ name, url }) }),
  refreshMihomoProvider: (id: string, name: string) =>
    request<MihomoProvider>(`${mihomoInstance(id)}/providers/refresh`, {
      method: 'POST',
      body: JSON.stringify({ name }),
    }),
  recoverMihomo: (id: string) => request<void>(`${mihomoInstance(id)}/recover`, { method: 'POST' }),
  getMihomo: (configDir?: string) =>
    request<MihomoSettings>(`/api/settings/mihomo${configDir ? `?config_dir=${encodeURIComponent(configDir)}` : ''}`),
  saveMihomoDirectory: (configDir: string) =>
    request<MihomoSettings>('/api/settings/mihomo/directory', {
      method: 'POST',
      body: JSON.stringify({ config_dir: configDir }),
    }),
  addMihomoProvider: (provider: MihomoProviderCreateRequest) =>
    request<MihomoSettings>('/api/settings/mihomo/providers', {
      method: 'POST',
      body: JSON.stringify(provider),
    }),
  previewTorrentDownload: (siteID: string, torrentID: string) =>
    request<DownloadPreview>(
      `/api/torrents/${encodeURIComponent(siteID)}/${encodeURIComponent(torrentID)}/download/preview`,
      {
        method: 'POST',
      },
    ),
  getQBFiles: (hash: string) => request<QBFileList>(`/api/qb/torrents/${encodeURIComponent(hash)}/files`),
  updateQBFiles: (hash: string, action: QBFileAction, files: QBFileChange[]) =>
    changeQBTask<QBFileList>(`/api/qb/torrents/${encodeURIComponent(hash)}/files`, {
      method: 'POST',
      body: JSON.stringify({ action, files }),
    }),
  sendTorrentDownload: (siteID: string, torrentID: string, selection: DownloadSelection) =>
    changeQBTask<DownloadResult>(
      `/api/torrents/${encodeURIComponent(siteID)}/${encodeURIComponent(torrentID)}/download`,
      {
        method: 'POST',
        body: JSON.stringify(selection),
      },
    ),
  torrentQBStatus: (siteID: string, torrentID: string) =>
    request<QBTorrentStatus>(`/api/torrents/${encodeURIComponent(siteID)}/${encodeURIComponent(torrentID)}/qb-status`),
  controlTorrentQB: (siteID: string, torrentID: string, action: 'start' | 'stop') =>
    changeQBTask<QBTorrentStatus>(
      `/api/torrents/${encodeURIComponent(siteID)}/${encodeURIComponent(torrentID)}/qb-control`,
      {
        method: 'POST',
        body: JSON.stringify({ action }),
      },
    ),
  deleteQBTorrent: (hash: string, deleteFiles: boolean) =>
    changeQBTask<DeletedResult>(`/api/qb/torrents/${encodeURIComponent(hash)}`, {
      method: 'DELETE',
      body: JSON.stringify({ delete_files: deleteFiles }),
    }),
  manageQBTorrent: (hash: string, body: { category?: string; location?: string }) =>
    changeQBTask<{ accepted: boolean }>(`/api/qb/torrents/${encodeURIComponent(hash)}/manage`, {
      method: 'POST',
      body: JSON.stringify(body),
    }),
  syncQB: () => request<QBSyncResult>('/api/qb/sync', { method: 'POST' }),
  pollQB: (rid: number) => request<QBPollResult>(`/api/qb/poll?rid=${Math.max(0, Math.trunc(rid))}`),
};
