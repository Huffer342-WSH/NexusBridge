<!-- 媒体画布按构建配置和媒体类型懒加载具体播放器。 -->
<script setup lang="ts">
import { computed, defineAsyncComponent, h, ref, watch, type Component } from 'vue';
import { NIcon, NSpin } from 'naive-ui';
import { Music2 } from '@lucide/vue';
import { mediaPlayerConfig } from '../../config/mediaPlayer';
import type { PlaybackMedia } from '../../types';

const props = defineProps<{
  media: PlaybackMedia;
  videoPath: string;
  subtitleRevision: number;
  poster?: string;
  title: string;
}>();

const emit = defineEmits<{
  error: [message: string];
  autoplayBlocked: [];
  playing: [];
}>();

const host = ref<HTMLElement>();
const coverFailed = ref(false);
watch(
  () => props.poster,
  () => {
    coverFailed.value = false;
  },
);
const trackName = computed(() => props.media.name.split(/[\\/]/).pop() || props.title);

function lazyPlayer(loader: () => Promise<{ default: Component }>) {
  return defineAsyncComponent({
    loader,
    delay: 0,
    loadingComponent: () => h(NSpin, { size: 'large', 'aria-label': '正在加载播放器' }),
    errorComponent: () => h('span', { role: 'alert' }, '播放器加载失败，请刷新页面重试。'),
  });
}

async function play() {
  const media = host.value?.querySelector<HTMLMediaElement>('media-player, video, audio');
  if (!media) return;
  try {
    await media.play();
    emit('playing');
  } catch {
    emit('error', '播放失败，请检查媒体文件后重试。');
  }
}
defineExpose({ play });

const ArtplayerVideo = lazyPlayer(() => import('./ArtplayerVideo.vue'));
const NativeVideo = lazyPlayer(() => import('./NativeVideo.vue'));
const VidstackAudio = lazyPlayer(() => import('./VidstackAudio.vue'));
const NativeAudio = lazyPlayer(() => import('./NativeAudio.vue'));
const NativeImageViewer = lazyPlayer(() => import('./NativeImageViewer.vue'));

const subtitleKey = computed(() =>
  /\.mkv$/i.test(props.media.name)
    ? JSON.stringify([props.videoPath || props.media.stream_url, props.media.size])
    : undefined,
);

const renderer = computed(() => {
  if (props.media.media_type === 'video') {
    return mediaPlayerConfig.video === 'artplayer' ? ArtplayerVideo : NativeVideo;
  }
  if (props.media.media_type === 'audio') {
    return mediaPlayerConfig.audio === 'vidstack' ? VidstackAudio : NativeAudio;
  }
  return NativeImageViewer;
});
</script>

<template>
  <div
    ref="host"
    class="media-canvas-renderer"
    :class="{ 'audio-stage': media.media_type === 'audio' }"
    @playing.capture="emit('playing')"
  >
    <div v-if="media.media_type === 'audio'" class="audio-track">
      <img v-if="poster && !coverFailed" :src="poster" alt="" @error="coverFailed = true" />
      <NIcon v-else :component="Music2" size="56" />
      <strong :title="trackName">{{ trackName }}</strong>
    </div>
    <component
      :is="renderer"
      :key="`${media.media_type}:${media.index}:${media.stream_url}`"
      :source="media.stream_url"
      :mime-type="media.mime_type"
      :name="media.name"
      :poster="poster"
      :title="title"
      v-bind="
        media.media_type === 'video'
          ? {
              subtitles: media.subtitles ?? [],
              subtitleKey,
              subtitleRevision,
              compatAudioCodec: media.compat_audio_codec,
            }
          : {}
      "
      @error="emit('error', $event)"
      @autoplay-blocked="emit('autoplayBlocked')"
    />
  </div>
</template>

<style scoped>
.media-canvas-renderer {
  display: grid;
  grid-template-columns: minmax(0, 1fr);
  grid-template-rows: minmax(0, 1fr);
  place-items: center;
  width: 100%;
  height: 100%;
}
.audio-stage {
  grid-template-rows: minmax(0, 1fr) auto;
  gap: 16px;
  padding: clamp(16px, 4vw, 40px);
  color: #f8fafc;
  background: #0f172a;
}
.audio-track {
  display: flex;
  flex-direction: column;
  align-items: center;
  justify-content: center;
  gap: 12px;
  width: 100%;
  height: 100%;
  min-height: 0;
}
.audio-track img {
  max-height: min(75%, 220px);
  max-width: min(100%, 220px);
  min-height: 0;
  border-radius: 8px;
  object-fit: contain;
}
.audio-track strong {
  flex: none;
  max-width: 100%;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}
</style>
