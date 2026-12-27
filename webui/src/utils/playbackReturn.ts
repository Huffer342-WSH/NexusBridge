import type { RouteLocationNormalizedLoaded } from 'vue-router';

function parentDirectory(path: string) {
  const separator = path.startsWith('/')
    ? path.lastIndexOf('/')
    : Math.max(path.lastIndexOf('/'), path.lastIndexOf('\\'));
  if (separator < 0) return '';
  if (separator === 0 || (separator === 2 && path[1] === ':')) return path.slice(0, separator + 1);
  return path.slice(0, separator);
}

// 在替换播放地址之前解析来源，避免丢失本机文件的原始父目录。
export function playbackOrigin(route: RouteLocationNormalizedLoaded) {
  const { from, dir, path, library_id } = route.query;
  if (from === 'videos') return { from };
  if (from === 'files' || (!from && route.name === 'playback-file')) {
    const directory = (typeof dir === 'string' && dir) || (typeof path === 'string' && parentDirectory(path));
    return { from: 'files', dir: directory || undefined };
  }
  if (from === 'library' || route.name === 'playback-series') {
    return { from: 'library', library_id: typeof library_id === 'string' && library_id ? library_id : undefined };
  }
  return {};
}

export function resolvePlaybackReturn(route: RouteLocationNormalizedLoaded) {
  const { from, dir, library_id } = playbackOrigin(route);
  if (from === 'videos') return { to: '/videos', label: '返回全部视频' };
  if (from === 'files') return { to: { path: '/files', query: { path: dir } }, label: '返回文件' };
  if (from === 'library') {
    const to = library_id ? { name: 'library-detail', params: { library_id } } : '/libraries';
    return { to, label: '返回媒体库' };
  }
  return { to: '/media', label: '返回站点' };
}
