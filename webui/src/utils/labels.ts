/** 已知枚举显示中文，新版本返回的其他值原样保留。 */
function labelFor(labels: Record<string, string>, value?: string) {
  if (!value) return '';
  return Object.hasOwn(labels, value) ? labels[value] : value;
}

const qbStates = {
  downloading: '下载中',
  stalledDL: '等待下载',
  metaDL: '获取元数据中',
  forcedMetaDL: '强制获取元数据中',
  forcedDL: '强制下载中',
  queuedDL: '排队下载',
  allocating: '分配空间中',
  checkingDL: '校验中',
  stoppedDL: '已暂停',
  pausedDL: '已暂停',
  uploading: '做种中',
  stalledUP: '等待上传',
  forcedUP: '强制做种中',
  queuedUP: '排队做种',
  checkingUP: '校验中',
  stoppedUP: '已暂停',
  pausedUP: '已暂停',
  moving: '移动中',
  error: '错误',
  missingFiles: '文件缺失',
  checkingResumeData: '校验恢复数据中',
  unknown: '未知',
};

const fetchJobStatuses = {
  queued: '排队中',
  running: '扫描中',
  completed: '已完成',
  completed_with_errors: '已完成，部分失败',
  failed: '扫描失败',
};

const fetchStopReasons = {
  existing_boundary: '已到达已有种子边界',
  max_pages: '已达扫描页数上限',
  empty_page: '页面为空',
  no_normal_torrents: '没有非置顶种子',
  no_next_page: '没有下一页',
  end_of_list: '已到列表末尾',
  interrupted: '扫描中断',
  completed: '扫描完成',
  error: '扫描出错',
};

const recoveryStatuses = {
  matched: '已匹配',
  ambiguous: '多个匹配',
  none: '未匹配',
  error: '出错',
  recovered: '已恢复',
  needs_attention: '需处理',
  failed: '失败',
  skipped: '已跳过',
  verified: '校验通过',
  start_failed: '启动失败',
  ok: '成功',
};

const recoverySources = {
  database: '本地数据库',
  site_web: '站点搜索',
  site_search: '站点搜索',
  url: '种子链接',
  none: '无来源',
};

export function formatQBStateLabel(state?: string) {
  return labelFor(qbStates, state);
}

export function formatFetchJobStatusLabel(status?: string) {
  return labelFor(fetchJobStatuses, status);
}

export function formatFetchStopReasonLabel(reason?: string) {
  return labelFor(fetchStopReasons, reason);
}

export function formatRecoveryStatusLabel(status?: string) {
  return labelFor(recoveryStatuses, status);
}

export function formatRecoverySourceLabel(source?: string) {
  return labelFor(recoverySources, source);
}

export function resolveSiteName(siteID: string | undefined, sites: Array<{ id: string; name: string }>) {
  return sites.find((site) => site.id === siteID)?.name || siteID || '';
}
