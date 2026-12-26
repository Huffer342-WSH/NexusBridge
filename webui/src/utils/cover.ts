/** 通过站点封面接口读取远程缓存或同一任务的本地封面。 */
export function siteCoverURL(torrent: { site_id: string; id: string }) {
  return `/api/torrents/${encodeURIComponent(torrent.site_id)}/${encodeURIComponent(torrent.id)}/cover`;
}
