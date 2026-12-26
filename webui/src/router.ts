/** 定义 WebUI 页面路由、标题和按页面加载边界。 */

import { createRouter, createWebHistory, type RouteRecordRaw } from 'vue-router';
import MediaView from './views/media/MediaView.vue';

const routes: RouteRecordRaw[] = [
  { path: '/', redirect: { name: 'media' } },
  {
    path: '/media',
    name: 'media',
    component: MediaView,
    meta: { page: 'media', title: '站点' },
  },
  {
    path: '/videos',
    name: 'videos',
    component: () => import('./views/VideosView.vue'),
    meta: { page: 'videos', title: '全部视频' },
  },
  {
    path: '/libraries',
    name: 'libraries',
    component: () => import('./views/libraries/MediaLibrariesView.vue'),
    meta: { page: 'libraries', title: '媒体库目录' },
  },
  {
    path: '/libraries/:library_id',
    name: 'library-detail',
    component: () => import('./views/libraries/MediaLibraryDetailView.vue'),
    meta: { page: 'libraries', title: '媒体库内容' },
  },
  { path: '/series', redirect: { name: 'libraries' } },
  {
    path: '/play/series/:series_id',
    name: 'playback-series',
    component: () => import('./views/playback/PlaybackView.vue'),
    meta: { page: 'playback', layout: 'playback', title: '剧集播放' },
  },
  {
    path: '/play/file',
    name: 'playback-file',
    component: () => import('./views/playback/PlaybackView.vue'),
    meta: { page: 'playback', layout: 'playback', title: '媒体播放' },
  },
  {
    path: '/play/qb/:hash',
    name: 'playback-qb',
    component: () => import('./views/playback/PlaybackView.vue'),
    meta: { page: 'playback', layout: 'playback', title: '媒体播放' },
  },
  {
    path: '/play/:site_id/:torrent_id',
    name: 'playback',
    component: () => import('./views/playback/PlaybackView.vue'),
    meta: { page: 'playback', layout: 'playback', title: '媒体播放' },
  },
  {
    path: '/files',
    name: 'files',
    component: () => import('./views/files/FileManagerView.vue'),
    meta: { page: 'files', title: '文件与恢复' },
  },
  {
    path: '/logs',
    name: 'logs',
    component: () => import('./views/LogsView.vue'),
    meta: { page: 'logs', title: '日志' },
  },
  { path: '/settings', redirect: { name: 'settings-sites' } },
  {
    path: '/settings/sites',
    name: 'settings-sites',
    component: () => import('./views/settings/SettingsSites.vue'),
    meta: { page: 'settings', settingsPage: 'sites', title: '设置 / 站点' },
  },
  {
    path: '/settings/media-libraries',
    name: 'settings-media-libraries',
    component: () => import('./views/settings/SettingsMediaLibraries.vue'),
    meta: { page: 'settings', settingsPage: 'media-libraries', title: '设置 / 媒体库' },
  },
  {
    path: '/settings/network',
    name: 'settings-network',
    component: () => import('./views/settings/SettingsNetwork.vue'),
    meta: { page: 'settings', settingsPage: 'network', title: '设置 / 网络代理' },
  },
  {
    path: '/settings/qbittorrent',
    name: 'settings-qbittorrent',
    component: () => import('./views/settings/SettingsQB.vue'),
    meta: { page: 'settings', settingsPage: 'qbittorrent', title: '设置 / qBittorrent' },
  },
  {
    path: '/settings/mihomo',
    name: 'settings-mihomo',
    component: () => import('./views/settings/SettingsMihomo.vue'),
    meta: { page: 'settings', settingsPage: 'mihomo', title: '设置 / Mihomo' },
  },
  {
    path: '/:pathMatch(.*)*',
    name: 'not-found',
    component: () => import('./views/NotFoundView.vue'),
    meta: { page: 'not-found', title: '页面不存在' },
  },
];

export const router = createRouter({
  history: createWebHistory(import.meta.env.BASE_URL),
  routes,
  scrollBehavior: () => ({ top: 0 }),
});

router.afterEach((to) => {
  const title = typeof to.meta.title === 'string' ? to.meta.title : '';
  document.title = title ? `${title} - NexusBridge` : 'NexusBridge';
});
