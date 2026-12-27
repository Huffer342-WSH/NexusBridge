/** 定义 WebUI 与后端共享的接口数据结构。 */

export type Session = {
  mode: 'local';
  requires_login: boolean;
};

export type Health = {
  status: string;
  addr: string;
};

export type LogEntry = {
  timestamp: string;
  level: string;
  module: string;
  message: string;
  fields: string[];
  text: string;
};

export type LogSnapshot = {
  items: LogEntry[];
  total: number;
  capacity: number;
};

export type Site = {
  id: string;
  name: string;
  base_url: string;
  user_agent?: string;
  has_cookie: boolean;
};

export type MediaFilterOption = {
  value: string;
  label: string;
};

export type MediaFilterGroup = {
  name: string;
  label: string;
  options: MediaFilterOption[];
};

export type MediaFilterOptions = {
  site_id: string;
  category_label: string;
  categories: MediaFilterOption[];
  checkboxes: MediaFilterGroup[];
  promotion_label: string;
  promotions: MediaFilterOption[];
};

export type SiteCredential = {
  site_id: string;
  base_url: string;
  user_agent: string;
  cookie?: string;
  has_cookie: boolean;
};

export type SiteAttendance = {
  site_id: string;
  configured: boolean;
  enabled: boolean;
  time_of_day: string;
  timezone: string;
  last_run_at?: string;
  next_run_at?: string;
  last_error?: string;
  updated_at?: string;
};

export type SiteAttendanceInput = Pick<SiteAttendance, 'enabled' | 'time_of_day' | 'timezone'>;

export type Torrent = {
  id: string;
  site_id: string;
  category?: string;
  category_query?: string;
  title: string;
  detail_url: string;
  download_url?: string;
  cover_url?: string;
  tags?: string[];
  tag_ids?: string[];
  description?: string;
  detail_title?: string;
  subtitle?: string;
  product_url?: string;
  detail_info_hash?: string;
  detail_description?: string;
  detail_raw_text?: string;
  detail_fetched_at?: string;
  promotion?: string;
  promotion_class?: string;
  promotion_ends_at?: string;
  size_bytes?: number;
  seeders?: number;
  leechers?: number;
  snatches?: number;
  comments?: number;
  published_at?: string;
  published_text?: string;
  first_seen_at?: string;
  last_seen_at?: string;
  source_order: number;
  sticky_level: number;
  torrent_file_saved: boolean;
  info_hash_v1?: string;
  info_hash_v2?: string;
  torrent_file_error?: string;
  qb_status?: QBTorrentStatus;
};

export type QBTorrentStatus = {
  available: boolean;
  added: boolean;
  source: string;
  error?: string;
  fetched_at: string;
  hash?: string;
  name?: string;
  state?: string;
  progress?: number;
  category?: string;
  tags?: string;
  save_path?: string;
  content_path?: string;
  download_speed?: number;
  upload_speed?: number;
  eta?: number;
  ratio?: number;
  size?: number;
  completed?: number;
  amount_left?: number;
};

export type QBSyncResult = {
  torrent_matched?: number;
  torrent_updated?: number;
  torrent_removed?: number;
  detail_failed?: number;
};

export type QBTorrentUpdate = {
  site_id: string;
  torrent_id: string;
  qb_status: QBTorrentStatus;
};

export type QBPollResult = {
  video_revision?: number;
  rid: number;
  full_update: boolean;
  connected: boolean;
  updated: number;
  removed: number;
  updates: QBTorrentUpdate[];
};

export type QBittorrentConfig = {
  auth_mode: 'uid' | 'api_key';
  url: string;
  api_key: string;
  username: string;
  user_id: string;
  password: string;
  category: string;
  tags: string[];
  auto_sync: boolean;
  sync_interval_seconds: number;
  inactive_sync_interval_seconds: number;
  disconnected_sync_interval_seconds: number;
};

export type NetworkConfig = {
  mode: 'system' | 'manual' | 'direct';
  proxy_url: string;
  no_proxy: string;
};

export type FetchSettings = {
  max_pages: number;
};

export type SiteFetchRequest = {
  mode: 'incremental' | 'pages';
  pages?: number;
};

export type SiteFetchJob = {
  id: string;
  site_id: string;
  trigger: string;
  mode: 'incremental' | 'pages' | string;
  requested_pages: number;
  status: 'queued' | 'running' | 'completed' | 'completed_with_errors' | 'failed' | string;
  current_page: number;
  pages_fetched: number;
  fetched: number;
  inserted: number;
  changed: number;
  torrent_files_saved: number;
  torrent_files_failed: number;
  stop_reason?: string;
  error?: string;
  started_at?: string;
  finished_at?: string;
  created_at: string;
  updated_at: string;
};

export type VideoSource = 'site' | 'qb_only' | 'local' | 'unknown';
export type VideoItem = {
  path: string;
  name: string;
  size: number;
  modified_at: string;
  source: VideoSource;
  cover_url: string;
  thumbnail_url?: string;
  library_id?: string;
  library_name?: string;
  library_kind?: MediaLibraryKind;
  site_id?: string;
  torrent_id?: string;
  torrent_title?: string;
  qb_hash?: string;
  qb_name?: string;
  qb_file?: string;
};

export type VideoPage = {
  items: VideoItem[];
  total: number;
  offset: number;
  limit: number;
  warning?: string;
};

export type VideoPageQuery = {
  offset: number;
  limit: number;
  source: 'all' | 'qb' | Exclude<VideoSource, 'unknown'>;
  sort: 'time-desc' | 'time-asc' | 'name-asc' | 'name-desc' | 'size-desc' | 'size-asc';
  q: string;
};

export type TorrentPage = {
  items: Torrent[];
  offset: number;
  limit: number;
  total: number;
};

export type TorrentPageQuery = {
  offset: number;
  limit: number;
  site_id?: string;
  q?: string;
  qb_task?: 'present' | 'absent';
  qb_progress?: 'complete' | 'incomplete';
  categories?: string[];
  site_checkboxes?: string[];
  promotions?: string[];
  include_pinned: boolean;
  sort_by?: 'published_at';
  sort_direction?: 'desc';
};

export type PlaybackMediaType = 'video' | 'audio' | 'image';

export type PlaybackMedia = {
  priority?: number;
  index: number;
  name: string;
  media_type: PlaybackMediaType;
  mime_type: string;
  size: number;
  progress: number;
  selected: boolean;
  complete: boolean;
  available: boolean;
  stream_url: string;
  thumbnail_url?: string;
  compat_audio_codec?: 'eac3' | 'ac3' | 'dts' | 'truehd';
  subtitles?: PlaybackSubtitle[];
};

export type PlaybackSubtitle = {
  track_id: number;
  label: string;
  language?: string;
  codec: string;
  default: boolean;
  forced: boolean;
  stream_url: string;
  rich_url?: string;
  external?: boolean;
};

export type PlaybackExternalSubtitle = {
  video_path: string;
  subtitle_path: string;
  available: boolean;
};

export type PlaybackDirectoryFile = {
  name: string;
  path: string;
  size: number;
  modified_at: string;
  media_type?: PlaybackMediaType;
  mime_type?: string;
  thumbnail_url?: string;
  playable: boolean;
  current: boolean;
};

export type SeriesDirectory = {
  path: string;
  order: number;
  available: boolean;
  last_error?: string;
  last_scanned_at?: string;
};

export type SeriesVideo = {
  path: string;
  directory_path: string;
  relative_path: string;
  name: string;
  size: number;
  modified_at: string;
  available: boolean;
  episode_number?: number;
  episode_version?: number;
  episode_label?: string;
  thumbnail_url?: string;
};

export type SeriesSummary = {
  id: string;
  name: string;
  episode_number_detection: boolean;
  directories: SeriesDirectory[];
  video_count: number;
  available_video_count: number;
  last_selected_path?: string;
  last_scanned_at?: string;
  scan_errors: string[];
  created_at: string;
  updated_at: string;
};

export type SeriesDetail = SeriesSummary & {
  videos: SeriesVideo[];
};

export type SeriesSelectionRequest = {
  path: string;
};

export type MediaLibraryKind = 'collection' | 'series';

export type MediaLibrarySettingsOverride = {
  episode_number_detection?: boolean;
  auto_detect_series?: boolean;
};

export type MediaLibrarySettings = {
  episode_number_detection: boolean;
  auto_detect_series: boolean;
};

export type MediaLibrarySummary = {
  id: string;
  name: string;
  kind: MediaLibraryKind;
  parent_id?: string;
  directories: SeriesDirectory[];
  settings: MediaLibrarySettingsOverride;
  effective_settings: MediaLibrarySettings;
  video_count: number;
  available_video_count: number;
  last_scanned_at?: string;
  scan_errors: string[];
  created_at: string;
  updated_at: string;
};

export type MediaLibraryDetail = MediaLibrarySummary & {
  videos: SeriesVideo[];
};

export type MediaLibrarySaveRequest = {
  name: string;
  kind: MediaLibraryKind;
  parent_id: string;
  directories: string[];
  settings: MediaLibrarySettingsOverride;
};

export type SubtitleScanSettings = {
  interval_minutes: number;
};

export type PlaybackContext = {
  qb_file_count?: number;
  source: 'torrent' | 'qb' | 'file';
  title: string;
  current_path: string;
  current_directory: string;
  torrent?: Torrent;
  qb_status?: QBTorrentStatus;
  qb_hash?: string;
  files: PlaybackMedia[];
  directory_files: PlaybackDirectoryFile[];
  default_file_index?: number;
  current_file_index?: number;
  series?: SeriesSummary;
  series_files?: SeriesVideo[];
  external_subtitle?: PlaybackExternalSubtitle;
};

export type PlaybackTorrent = {
  id: string;
  site_id: string;
  title: string;
  cover_url?: string;
  category?: string;
  published_at?: string;
};

export type MihomoKind = 'monthly' | 'quota';

export type MihomoProvider = {
  name: string;
  has_url: boolean;
  kind?: MihomoKind;
  needs_kind?: boolean;
  type?: 'http' | 'inline' | 'file' | 'unknown';
  nodes: number;
  updated_at?: string;
};

export type MihomoConnection = {
  name: string;
  controller: string;
  panel: string;
  config_path: string;
  reload_path: string;
};

export type MihomoInstance = MihomoConnection & {
  id: string;
  has_secret: boolean;
  managed: boolean;
  frozen: boolean;
  state:
    | 'unverified'
    | 'pending_reload'
    | 'running'
    | 'source_error'
    | 'uncertain'
    | 'rollback_failed'
    | 'external_change'
    | 'unreadable';
  file_sha256?: string;
  template_sha256?: string;
  original_path?: string;
  original_sha256?: string;
  backup_path?: string;
  external_changes?: string[];
  hint?: string;
};

export type MihomoInstances = {
  default_config_dir: string;
  default_config_path: string;
  instances: MihomoInstance[];
};

export type MihomoProbe = {
  address: string;
  status: 'disconnected' | 'connected' | 'auth_required' | 'configure_controller' | 'unavailable';
  version?: string;
};

export type MihomoDetail = {
  instance: MihomoInstance;
  controller: MihomoProbe;
  controller_error?: string;
  config_exists: boolean;
  config_error?: string;
  providers: (MihomoProvider & { live: boolean })[];
};

export type MihomoAction = 'initialize' | 'takeover' | 'template' | 'delete' | 'restore' | 'rollback' | 'exit';
export type MihomoPlan = {
  action: MihomoAction;
  name?: string;
  source?: 'builtin' | 'github' | 'custom';
  custom?: string;
  keep_static?: boolean;
  kinds?: Record<string, MihomoKind>;
  reset?: string[];
  discard?: string[];
};

export type MihomoPreview = {
  instance_id: string;
  config_path: string;
  action: MihomoAction;
  file_sha256: string;
  template_sha256: string;
  token?: string;
  preserved: string[] | null;
  replaced: string[] | null;
  changed?: string[];
  reset?: string[];
  discarded?: string[];
  providers: MihomoProvider[] | null;
  issues:
    | {
        name: string;
        reason:
          | 'needs_kind'
          | 'static_proxies'
          | 'header'
          | 'override'
          | 'custom_options'
          | 'shared_path'
          | 'sample_subscription'
          | 'unsupported_provider';
      }[]
    | null;
  affected_groups?: string[];
  last_provider: boolean;
  groups: number;
  rules: number;
};

export type MihomoSubscription = { name: string; kind: MihomoKind; url: string };

export type MihomoSettings = {
  config_dir: string;
  default_config_dir: string;
  config_path: string;
  config_exists: boolean;
  backup_path?: string;
  providers: MihomoProvider[];
};

export type MihomoProviderCreateRequest = {
  config_dir: string;
  name: string;
  url: string;
  kind: 'monthly' | 'quota';
  template_source: 'builtin' | 'github';
  apply_template: boolean;
};

export type QBFile = {
  index: number;
  name: string;
  size: number;
  priority: number;
  progress: number;
  available: boolean;
  video: boolean;
};

export type QBFileList = { hash: string; name: string; state: string; files: QBFile[] };
export type QBFileChange = Pick<QBFile, 'index' | 'name' | 'size'> & { priority?: number };
export type QBFileAction = 'priority' | 'delete' | 'download' | 'redownload';
export type DownloadSelection = {
  info_hash: string;
  files: QBFileChange[];
  paused: boolean;
  save_path: string;
  category: string;
};

export type DownloadPreview = {
  files: QBFile[];
  info_hash: string;
  site_id: string;
  torrent_id: string;
  original_title: string;
};

export type DownloadResult = {
  status: 'sent' | 'exists';
  qb_hash: string;
};

export type SiteSchedule = {
  site_id: string;
  enabled: boolean;
  interval_seconds: number;
  last_run_at?: string;
  next_run_at?: string;
  last_error?: string;
  updated_at?: string;
};

export type SiteScheduleInput = Pick<SiteSchedule, 'enabled' | 'interval_seconds'>;

export type DeletedResult = {
  deleted: boolean;
};

export type QBCategory = {
  name: string;
  save_path: string;
  path_segments: string[];
  synced_at?: string;
};

export type QBCategoriesResult = {
  default_save_path?: string;
  items: QBCategory[];
  stale: boolean;
  connected: boolean;
  error?: string;
  synced_at?: string;
};

export type QBTagsResult = {
  items: string[];
  stale: boolean;
  connected: boolean;
  error?: string;
  synced_at?: string;
};

export type RecoveryPreviewRequest = {
  path: string;
  site_ids?: string[];
  search_mode?: RecoverySearchMode;
  torrent_url?: string;
  category?: string;
};

export type RecoveryRequest = {
  path: string;
  expected_info_hash?: string;
  site_id?: string;
  torrent_id?: string;
  search_mode?: RecoverySearchMode;
  torrent_url?: string;
  category?: string;
};

export type RecoverySearchMode = 'database' | 'site' | 'database_then_site' | 'url';

export type RecoveryMatch = {
  torrent: Torrent;
  source: 'database' | 'site_search' | 'url';
  original_name: string;
  save_path: string;
  root_folder: boolean;
  info_hash_v1?: string;
  info_hash_v2?: string;
  file_count: number;
  total_size: number;
  match_method: 'size';
  mapping_complete: boolean;
};

export type TorrentSizeIndexStatus = {
  version: number;
  total: number;
  indexed: number;
  pending: number;
  failed: number;
  processed?: number;
  last_error?: string;
};

export type RecoverySearchAttempt = {
  site_id: string;
  keyword: string;
  status: 'ok' | 'failed';
  candidates: number;
  files_saved: number;
  files_failed: number;
  error?: string;
};

export type RecoveryPreview = {
  path: string;
  folder_name: string;
  save_path: string;
  source: 'database' | 'site_search' | 'url' | 'none';
  search_mode: RecoverySearchMode;
  category?: string;
  evaluated: number;
  matches: RecoveryMatch[];
  search_attempts?: RecoverySearchAttempt[];
};

export type RecoveryResult = {
  path: string;
  save_path: string;
  category?: string;
  match: RecoveryMatch;
  qb_status: QBTorrentStatus;
  verification_status: 'verified' | 'failed' | 'start_failed';
  verification_error?: string;
  recheck_attempts: number;
  started: boolean;
  can_start: boolean;
  can_delete: boolean;
};

export type RecoveryActionResult = {
  hash: string;
  action: 'start' | 'delete';
  deleted: boolean;
  qb_status?: QBTorrentStatus;
};

export type FileBrowseRequest = {
  path?: string;
  include_qb?: boolean;
  qb_mode?: '' | 'sync' | 'cached';
  refresh_qb?: boolean;
};

export type FileFavorite = {
  path: string;
  name?: string;
};

export type FileFavoritesResult = { items: FileFavorite[] };
export type SaveFileFavoritesRequest = { items: FileFavorite[] };

export type FileQBTask = {
  hash: string;
  name: string;
  state: string;
  category?: string;
  save_path?: string;
  content_path: string;
};

export type FileEntry = {
  name: string;
  path: string;
  is_dir: boolean;
  size?: number;
  modified_at?: string;
  media_type?: PlaybackMediaType;
  thumbnail_url?: string;
  qb_tasks: FileQBTask[];
};

export type FileBrowseResult = {
  path: string;
  parent?: string;
  is_root: boolean;
  qb_connected: boolean;
  qb_error?: string;
  qb_syncing?: boolean;
  qb_synced_at?: string;
  entries: FileEntry[];
};

export type RecoveryScanRequest = {
  path: string;
  site_ids?: string[];
  search_mode?: Exclude<RecoverySearchMode, 'url'>;
  max_depth?: number;
  limit?: number;
};

export type RecoveryScanItem = {
  path: string;
  name: string;
  is_dir: boolean;
  status: 'matched' | 'ambiguous' | 'none' | 'error';
  reason?: string;
  preview: RecoveryPreview;
};

export type RecoveryScanResult = {
  path: string;
  evaluated: number;
  matched: number;
  truncated: boolean;
  items: RecoveryScanItem[];
};

export type RecoveryBatchItemRequest = {
  path: string;
  expected_info_hash?: string;
  site_id: string;
  torrent_id: string;
  category?: string;
};

export type RecoveryBatchRequest = {
  items: RecoveryBatchItemRequest[];
  web_search?: boolean;
};

export type RecoveryBatchItemResult = {
  path: string;
  site_id: string;
  torrent_id: string;
  status: 'recovered' | 'needs_attention' | 'failed' | 'skipped';
  error?: string;
  result?: RecoveryResult;
};

export type RecoveryBatchResult = {
  attempted: number;
  recovered: number;
  needs_attention: number;
  failed: number;
  skipped: number;
  items: RecoveryBatchItemResult[];
};
