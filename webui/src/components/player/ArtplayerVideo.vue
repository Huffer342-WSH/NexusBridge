<!-- Artplayer 视频适配器使用 JASSUB 渲染 ASS/SSA，并保留同轨 WebVTT 降级。 -->
<script setup lang="ts">
import Artplayer, { type Option, type Setting, type SettingOption } from 'artplayer';
import artplayerPluginJassub, { type JassubInstance } from 'artplayer-plugin-jassub';
import defaultFontUrl from 'jassub/dist/default.woff2?url';
import modernWasmUrl from 'jassub/dist/wasm/jassub-worker-modern.wasm?url';
import workerUrl from 'jassub/dist/wasm/jassub-worker.js?url';
import wasmUrl from 'jassub/dist/wasm/jassub-worker.wasm?url';
import { nextTick, onBeforeUnmount, onMounted, ref } from 'vue';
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
  compatAudioCodec?: PlaybackMedia['compat_audio_codec'];
}>();

const emit = defineEmits<{
  error: [message: string];
  autoplayBlocked: [];
}>();

const router = useRouter();
const container = ref<HTMLDivElement | null>(null);
let player: Artplayer | undefined;
let jassub: JassubInstance | undefined;
let activeSubtitle: PlaybackSubtitle | undefined;
let richSubtitlesAvailable = false;

let audio: ReturnType<typeof attachCompatAudio>;
let autoplayTimer: number | undefined;
function destroyPlayer() {
  window.clearTimeout(autoplayTimer);
  audio?.dispose();
  audio = undefined;
  player?.destroy(false);
  player = undefined;
  jassub = undefined;
  activeSubtitle = undefined;
  richSubtitlesAvailable = false;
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

function showNativeSubtitle(art: Artplayer, subtitle: PlaybackSubtitle) {
  jassub?.freeTrack?.();
  art.subtitle.show = true;
  void art.subtitle.switch(subtitle.stream_url, {
    name: subtitle.label,
    type: 'vtt',
    encoding: 'utf-8',
    escape: true,
  });
}

function selectSubtitle(art: Artplayer, subtitle?: PlaybackSubtitle) {
  activeSubtitle = subtitle;
  if (!subtitle) {
    jassub?.freeTrack?.();
    art.subtitle.show = false;
    return '关闭';
  }
  if (richSubtitlesAvailable && subtitle.rich_url && jassub) {
    art.subtitle.show = false;
    jassub.setTrackByUrl?.(subtitle.rich_url);
  } else {
    showNativeSubtitle(art, subtitle);
  }
  return escapeHTML(subtitle.label);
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
  art.on('fullscreen', changed);
  art.on('fullscreenWeb', changed);
  window.addEventListener('popstate', back);
  art.on('destroy', () => {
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

async function mountPlayer() {
  await nextTick();
  if (!container.value) return;
  destroyPlayer();
  const extension = props.name.split('.').pop()?.toLowerCase() ?? '';
  const { selected: selectedSubtitle, remember } = subtitlePreference(props.subtitleKey, props.subtitles);
  const useRichSubtitle = Boolean(selectedSubtitle?.rich_url && supportsRichSubtitles());
  const settings: Setting[] = props.subtitles.length
    ? [
        {
          html: '字幕',
          width: 260,
          tooltip: selectedSubtitle?.label ?? '关闭',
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
      ]
    : [];
  const nativeSubtitle: Option['subtitle'] = selectedSubtitle
    ? {
        name: selectedSubtitle.label,
        url: selectedSubtitle.stream_url,
        type: 'vtt',
        encoding: 'utf-8',
        escape: true,
        style: {
          color: '#ffffff',
          fontSize: 'clamp(18px, 2.2vw, 32px)',
          textShadow: '0 1px 4px #000000, 0 1px 8px #000000',
        },
      }
    : undefined;
  const option: Option = {
    container: container.value,
    url: props.source,
    type: extension,
    poster: props.poster,
    autoplay: false,
    lang: 'zh-cn',
    theme: '#2563eb',
    hotkey: true,
    mutex: true,
    pip: true,
    setting: true,
    settings,
    plugins: useRichSubtitle
      ? [
          artplayerPluginJassub({
            subUrl: selectedSubtitle?.rich_url,
            workerUrl,
            wasmUrl,
            modernWasmUrl,
            availableFonts: { 'liberation sans': defaultFontUrl },
            fallbackFont: 'liberation sans',
            useLocalFonts: false,
            libassMemoryLimit: 64,
            libassGlyphLimit: 32,
          }),
        ]
      : [],
    playbackRate: true,
    subtitleOffset: props.subtitles.length > 0,
    fullscreen: true,
    fullscreenWeb: true,
    airplay: true,
    ...(selectedSubtitle && !useRichSubtitle ? { subtitle: nativeSubtitle } : {}),
    moreVideoAttr: {
      playsInline: true,
      preload: 'metadata',
    },
  };
  try {
    activeSubtitle = selectedSubtitle;
    player = new Artplayer(option);
    if (useRichSubtitle) {
      const plugin = player.plugins.artplayerPluginJassub as { instance?: JassubInstance } | undefined;
      jassub = plugin?.instance;
      richSubtitlesAvailable = Boolean(jassub);
      jassub?.addEventListener?.('error', () => {
        richSubtitlesAvailable = false;
        if (player && activeSubtitle) showNativeSubtitle(player, activeSubtitle);
      });
    }
  } catch (reason) {
    if (useRichSubtitle) {
      richSubtitlesAvailable = false;
      jassub = undefined;
      container.value.replaceChildren();
      try {
        player = new Artplayer({ ...option, plugins: [], subtitle: nativeSubtitle });
      } catch (fallbackReason) {
        const message = fallbackReason instanceof Error ? fallbackReason.message : String(fallbackReason);
        emit('error', `播放器初始化失败：${message}`);
        return;
      }
    } else {
      const message = reason instanceof Error ? reason.message : String(reason);
      emit('error', `播放器初始化失败：${message}`);
      return;
    }
  }
  player.on('video:error', () => emit('error', '浏览器无法加载或解码这个视频源文件'));
  const art = player;
  if (Artplayer.utils.isMobile) bindFullscreenBack(art);
  if (props.subtitles.length) {
    if (!selectedSubtitle) art.subtitle.show = false;
    positionTextSubtitles(art);
  }
  audio = attachCompatAudio(art.video, props.source, props.compatAudioCodec, (message) => emit('error', message));
  let ready = false;
  let started = false;
  let waiting = Boolean(art.option.subtitle?.url);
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
    if (!activeSubtitle || !art.subtitle.show || !art.subtitle.cues.length) return;
    art.subtitleOffset = Math.max(-10, Math.min(10, Number((art.subtitleOffset + delta).toFixed(1))));
  }
  art.hotkey.add('BracketLeft', () => adjustSubtitle(-0.2));
  art.hotkey.add('BracketRight', () => adjustSubtitle(0.2));
  art.once('video:playing', () => remember(activeSubtitle));
  art.on('video:play', () => {
    started = true;
  });
  art.on('subtitleLoad', () => {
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
</style>
