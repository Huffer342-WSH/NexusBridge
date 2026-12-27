<!-- Artplayer 视频适配器使用 JASSUB 渲染 ASS/SSA，并保留同轨 WebVTT 降级。 -->
<script setup lang="ts">
import Artplayer, { type Option, type Setting, type SettingOption } from 'artplayer';
import JASSUB from 'jassub';
import defaultFontUrl from 'jassub/dist/default.woff2?url';
import modernWasmUrl from 'jassub/dist/wasm/jassub-worker-modern.wasm?url';
import workerUrl from 'jassub/dist/worker/worker.js?worker&url';
import wasmUrl from 'jassub/dist/wasm/jassub-worker.wasm?url';
import { nextTick, onBeforeUnmount, onMounted, ref, watch } from 'vue';
import { useRouter } from 'vue-router';
import { subtitlePreference } from './subtitlePreference';
import { attachCompatAudio } from './compatAudio';
import type { PlaybackMedia, PlaybackSubtitle } from '../../types';

const props = defineProps<{
  source: string;
  mimeType: string;
  name: string;
  poster?: string;
  title: string;
  subtitles: PlaybackSubtitle[];
  subtitleKey?: string;
  subtitleRevision: number;
  compatAudioCodec?: PlaybackMedia['compat_audio_codec'];
}>();

const emit = defineEmits<{
  error: [message: string];
  autoplayBlocked: [];
}>();

const router = useRouter();
const container = ref<HTMLDivElement | null>(null);
let player: Artplayer | undefined;
let jassub: JASSUB | undefined;
let activeSubtitle: PlaybackSubtitle | undefined;
let subtitleOffset = 0;
let subtitleSwitchSeq = 0;
let subtitleRequest: AbortController | undefined;
let subtitleBlob: string | undefined;
let nativeSwitch = Promise.resolve();
let richTimer: number | undefined;

let audio: ReturnType<typeof attachCompatAudio>;
let autoplayTimer: number | undefined;
function destroyPlayer() {
  window.clearTimeout(autoplayTimer);
  audio?.dispose();
  audio = undefined;
  cancelSubtitle();
  player?.destroy(false);
  player = undefined;
  activeSubtitle = undefined;
  subtitleOffset = 0;
}

function textElement(value: string) {
  const element = document.createElement('span');
  element.textContent = value;
  return element;
}

function escapeHTML(value: string) {
  return value.replace(/[&<>"']/g, (character) => {
    const entities: Record<string, string> = {
      '&': '&amp;',
      '<': '&lt;',
      '>': '&gt;',
      '"': '&quot;',
      "'": '&#39;',
    };
    return entities[character] ?? character;
  });
}

function supportsRichSubtitles() {
  return (
    typeof WebAssembly !== 'undefined' &&
    typeof Worker !== 'undefined' &&
    typeof OffscreenCanvas !== 'undefined' &&
    typeof HTMLCanvasElement !== 'undefined' &&
    'transferControlToOffscreen' in HTMLCanvasElement.prototype
  );
}

function disposeRichSubtitle() {
  subtitleRequest?.abort();
  subtitleRequest = undefined;
  window.clearTimeout(richTimer);
  const previous = jassub;
  jassub = undefined;
  if (!previous) return;
  // destroy 会等待 ready，Worker 初始化挂起时也必须能退出。
  const stop = () => previous._worker.terminate();
  const timeout = window.setTimeout(stop, 500);
  void previous
    .destroy()
    .catch(stop)
    .finally(() => window.clearTimeout(timeout));
}

function cancelSubtitle() {
  subtitleSwitchSeq++;
  disposeRichSubtitle();
  if (subtitleBlob) URL.revokeObjectURL(subtitleBlob);
  subtitleBlob = undefined;
  // Artplayer 会把输入再转换为单独的 VTT Blob，关闭或改用富字幕也要释放它。
  const track = player?.video.querySelector('track');
  if (track?.src.startsWith('blob:')) {
    URL.revokeObjectURL(track.src);
    track.removeAttribute('src');
  }
}

async function showNativeSubtitle(art: Artplayer, subtitle: PlaybackSubtitle, seq: number) {
  const request = new AbortController();
  subtitleRequest = request;
  const current = () => seq === subtitleSwitchSeq && art === player;
  try {
    const response = await fetch(subtitle.stream_url, { signal: request.signal, cache: 'no-cache' });
    if (!response.ok) throw new Error('WebVTT 请求失败');
    const blob = await response.blob();
    if (!current()) return;
    const url = URL.createObjectURL(blob);
    subtitleBlob = url;
    // Artplayer 内部也会异步读取 Blob，串行提交并只显示最后一次选择。
    nativeSwitch = nativeSwitch
      .then(async () => {
        if (!current()) return;
        const src = await art.subtitle.switch(url, {
          name: subtitle.label,
          type: 'vtt',
          encoding: 'utf-8',
          escape: true,
        });
        if (current()) art.subtitle.show = true;
        else if (src) URL.revokeObjectURL(src);
      })
      .catch(() => {
        if (current()) art.notice.show = '字幕加载失败';
      });
  } catch {
    if (current()) art.notice.show = '字幕加载失败';
  }
}

function fallbackSubtitle(art: Artplayer, seq: number) {
  if (seq !== subtitleSwitchSeq || art !== player || !activeSubtitle) return;
  disposeRichSubtitle();
  void showNativeSubtitle(art, activeSubtitle, ++subtitleSwitchSeq);
}

function redrawSubtitle(art: Artplayer, renderer: JASSUB) {
  const video = art.video;
  if (!video.paused || !video.videoWidth) return;
  const seq = subtitleSwitchSeq;
  void renderer.ready
    .then(() => {
      if (renderer !== jassub) return;
      return renderer.manualRender(
        {
          mediaTime: video.currentTime,
          width: video.videoWidth,
          height: video.videoHeight,
          expectedDisplayTime: performance.now(),
        },
        true,
      );
    })
    .catch(() => fallbackSubtitle(art, seq));
}

async function showRichSubtitle(art: Artplayer, url: string, seq: number) {
  const request = new AbortController();
  subtitleRequest = request;
  const fallback = () => fallbackSubtitle(art, seq);
  richTimer = window.setTimeout(fallback, 8000);
  try {
    const response = await fetch(url, { signal: request.signal, cache: 'no-cache' });
    if (!response.ok) throw new Error('ASS/SSA 请求失败');
    const subContent = await response.text();
    if (seq !== subtitleSwitchSeq || art !== player) return;
    if (!/^\s*\[Events\]\s*$/im.test(subContent) || !/^\s*Dialogue\s*:\s*[^,\r\n]*,\s*\d+:\d+:\d+/im.test(subContent)) {
      throw new Error('无效的 ASS/SSA 字幕');
    }
    window.clearTimeout(richTimer);
    const renderer = new JASSUB({
      video: art.video,
      subContent,
      workerUrl,
      wasmUrl,
      modernWasmUrl,
      availableFonts: { 'liberation sans': defaultFontUrl },
      defaultFont: 'liberation sans',
      queryFonts: false,
      libassMemoryLimit: 64,
      libassGlyphLimit: 32,
      timeOffset: -subtitleOffset,
    });
    jassub = renderer;
    renderer._worker.addEventListener('error', fallback, { once: true });
    renderer._worker.addEventListener('messageerror', fallback, { once: true });
    richTimer = window.setTimeout(fallback, 8000);
    await renderer.ready;
    if (renderer !== jassub) return;
    window.clearTimeout(richTimer);
    redrawSubtitle(art, renderer);
  } catch {
    fallback();
  }
}

function selectSubtitle(art: Artplayer, subtitle?: PlaybackSubtitle) {
  cancelSubtitle();
  activeSubtitle = subtitle;
  art.subtitle.show = false;
  if (!subtitle) return '关闭';
  if (subtitle.rich_url && supportsRichSubtitles()) {
    void showRichSubtitle(art, subtitle.rich_url, subtitleSwitchSeq);
  } else {
    void showNativeSubtitle(art, subtitle, subtitleSwitchSeq);
  }
  return escapeHTML(subtitle.label);
}

function setSubtitleOffset(art: Artplayer, value: number) {
  subtitleOffset = Math.max(-10, Math.min(10, Number(value.toFixed(1))));
  if (jassub) {
    // Artplayer 正值延后字幕，JASSUB 把偏移加到视频时钟上，方向相反。
    jassub.timeOffset = -subtitleOffset;
    redrawSubtitle(art, jassub);
    art.notice.show = `字幕偏移：${subtitleOffset} 秒`;
  } else if (activeSubtitle) art.subtitleOffset = subtitleOffset;
  const item = art.setting.find('subtitle-offset');
  if (item?.$range) {
    item.$range.value = String(subtitleOffset);
    item.tooltip = `${subtitleOffset}s`;
  }
  return `${subtitleOffset}s`;
}

// 移动端两种全屏共享一个同地址历史项，返回时不重新加载视频。
function bindFullscreenBack(art: Artplayer) {
  const history = router.options.history;
  let active = false;
  function back() {
    if (!active) return;
    active = false;
    if (art.fullscreenWeb) art.fullscreenWeb = false;
    if (art.fullscreen) art.fullscreen = false;
  }
  function changed(open: boolean) {
    if (open && !active) {
      history.push(history.location, { playbackFullscreen: true });
      active = true;
    } else if (!open && active) {
      // 原生全屏和网页全屏互切时等待另一种模式生效。
      queueMicrotask(() => {
        if (!active || art.fullscreen || art.fullscreenWeb) return;
        active = false;
        if (history.state.playbackFullscreen) router.back();
      });
    }
  }
  // 在路由写入新地址前先移除占位项，否则离开后返回会多出一次同页导航。
  const removeGuard = router.beforeEach(() => {
    if (!active || !history.state.playbackFullscreen) return;
    return new Promise<void>((resolve) => {
      window.addEventListener('popstate', () => resolve(), { once: true });
      history.go(-1, false);
    });
  });
  art.on('fullscreen', changed);
  art.on('fullscreenWeb', changed);
  window.addEventListener('popstate', back);
  art.on('destroy', () => {
    removeGuard();
    if (active && history.state.playbackFullscreen && history.state.back === history.location) history.go(-1, false);
    active = false;
    window.removeEventListener('popstate', back);
  });
}

// 控制栏隐藏时只预留底部间距，宽黑边仍优先贴近画面。
function positionTextSubtitles(art: Artplayer) {
  const { $video, $subtitle, $progress, $controls } = art.template;
  function update() {
    if (!$video.videoWidth || !$subtitle.offsetHeight) return;
    const height = $video.clientHeight;
    const pictureHeight = Math.min(height, ($video.clientWidth * $video.videoHeight) / $video.videoWidth);
    const belowPicture = $video.offsetTop + (height + pictureHeight) / 2 + 8;
    const limit = art.template.$player.classList.contains('art-hover') ? $progress.offsetTop : height - 12;
    const aboveProgress = limit - $subtitle.offsetHeight;
    $subtitle.style.bottom = 'auto';
    $subtitle.style.top = `${Math.max(0, Math.min(belowPicture, aboveProgress))}px`;
  }

  art.on('control', update);
  art.on('hover', update);
  const observer = new ResizeObserver(update);
  for (const element of [$video, $subtitle, $progress, $controls]) observer.observe(element);
  $video.addEventListener('resize', update);
  art.on('destroy', () => {
    observer.disconnect();
    $video.removeEventListener('resize', update);
  });
}

function subtitleSettings(selectedSubtitle?: PlaybackSubtitle): Setting[] {
  const { remember } = subtitlePreference(props.subtitleKey, props.subtitles);
  return props.subtitles.length
    ? [
        {
          name: 'subtitle-track',
          html: '字幕',
          width: 260,
          tooltip: escapeHTML(selectedSubtitle?.label ?? '关闭'),
          selector: [
            ...props.subtitles.map((subtitle) => ({
              html: textElement(subtitle.label),
              default: subtitle.track_id === selectedSubtitle?.track_id,
              subtitle,
            })),
            { html: '关闭', default: !selectedSubtitle, subtitle: undefined },
          ],
          onSelect(this: Artplayer, item: SettingOption) {
            const track = item.subtitle as PlaybackSubtitle | undefined;
            remember(track);
            return selectSubtitle(this, track);
          },
        },
        {
          name: 'subtitle-offset',
          html: '字幕偏移',
          tooltip: `${subtitleOffset}s`,
          range: [subtitleOffset, -10, 10, 0.1],
          onChange(this: Artplayer, item: SettingOption) {
            return setSubtitleOffset(this, item.range?.[0] ?? 0);
          },
        },
      ]
    : [];
}

// 更新外挂字幕菜单时保留视频实例和播放位置。
watch([() => JSON.stringify(props.subtitles), () => props.subtitleRevision], () => {
  const art = player;
  if (!art) return;
  const track =
    props.subtitles.find((item) => item.external) ??
    props.subtitles.find((item) => item.track_id === activeSubtitle?.track_id);
  if (props.subtitles.length) {
    for (const item of subtitleSettings(track)) art.setting.update(item);
  } else {
    for (const name of ['subtitle-track', 'subtitle-offset']) {
      if (art.setting.find(name)) art.setting.remove(name);
    }
  }
  selectSubtitle(art, track);
});

async function mountPlayer() {
  await nextTick();
  if (!container.value) return;
  destroyPlayer();
  const extension = props.name.split('.').pop()?.toLowerCase() ?? '';
  const { selected: selectedSubtitle, remember } = subtitlePreference(props.subtitleKey, props.subtitles);
  const useRichSubtitle = Boolean(selectedSubtitle?.rich_url && supportsRichSubtitles());
  const option: Option = {
    container: container.value,
    url: props.source,
    type: extension,
    poster: props.poster ?? '',
    autoplay: false,
    lang: 'zh-cn',
    theme: '#2563eb',
    hotkey: true,
    mutex: true,
    pip: true,
    setting: true,
    settings: subtitleSettings(selectedSubtitle),
    playbackRate: true,
    fullscreen: true,
    fullscreenWeb: true,
    airplay: true,
    subtitle: {
      url: '',
      escape: true,
      style: {
        color: '#ffffff',
        fontSize: 'clamp(18px, 2.2vw, 32px)',
        textShadow: '0 1px 4px #000000, 0 1px 8px #000000',
      },
    },
    moreVideoAttr: {
      playsInline: true,
      preload: 'metadata',
    },
  };
  try {
    player = new Artplayer(option);
    selectSubtitle(player, selectedSubtitle);
  } catch (reason) {
    const message = reason instanceof Error ? reason.message : String(reason);
    emit('error', `播放器初始化失败：${message}`);
    return;
  }
  player.on('video:error', () => emit('error', '浏览器无法加载或解码这个视频源文件'));
  const art = player;
  if (Artplayer.utils.isMobile) bindFullscreenBack(art);
  positionTextSubtitles(art);
  audio = attachCompatAudio(art.video, props.source, props.compatAudioCodec, (message) => emit('error', message));
  let ready = false;
  let started = false;
  let waiting = Boolean(selectedSubtitle && !useRichSubtitle);
  let buffering = Boolean(audio);
  audio?.ready.then(() => {
    buffering = false;
    if (!waiting) start();
  });
  function start() {
    if (!ready || started || art !== player) return;
    started = true;
    window.clearTimeout(autoplayTimer);
    if (audio?.blocked()) {
      emit('autoplayBlocked');
      return;
    }
    void Promise.resolve(art.play()).catch(() => emit('autoplayBlocked'));
  }
  // 首次加载和跳转可能落在字幕中段，此时浏览器未必再次发送 cuechange。
  function refreshCues() {
    art.video.querySelector('track')?.track.dispatchEvent(new Event('cuechange'));
  }
  art.on('video:seeked', refreshCues);
  function adjustSubtitle(delta: number) {
    if (activeSubtitle) setSubtitleOffset(art, subtitleOffset + delta);
  }
  art.hotkey.add('BracketLeft', () => adjustSubtitle(-0.2));
  art.hotkey.add('BracketRight', () => adjustSubtitle(0.2));
  art.once('video:playing', () => remember(activeSubtitle));
  art.on('video:play', () => {
    started = true;
  });
  art.on('subtitleLoad', () => {
    if (activeSubtitle && !jassub && subtitleOffset) art.subtitleOffset = subtitleOffset;
    refreshCues();
    waiting = false;
    if (!buffering) start();
  });
  art.on('ready', () => {
    ready = true;
    if (waiting || buffering) autoplayTimer = window.setTimeout(start, 3000);
    else start();
  });
}

onMounted(() => void mountPlayer());
onBeforeUnmount(destroyPlayer);
</script>

<template>
  <div ref="container" class="artplayer-host" />
</template>

<style scoped>
.artplayer-host {
  width: 100%;
  height: 100%;
}
.artplayer-host :deep(.JASSUB) {
  /* 与 Artplayer 的原生字幕图层同级。 */
  z-index: 20;
}
</style>
