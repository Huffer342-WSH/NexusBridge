<!-- 原生视频适配器用于构建配置切换和播放器降级。 -->
<script setup lang="ts">
import { onBeforeUnmount, onMounted, ref } from 'vue';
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

const { selected, remember } = subtitlePreference(props.subtitleKey, props.subtitles);
function rememberTrack() {
  const video = element.value;
  if (!video) return;
  const index = Array.from(video.querySelectorAll('track')).findIndex((el) => el.track.mode === 'showing');
  remember(props.subtitles[index]);
}

const element = ref<HTMLVideoElement>();
let audio: ReturnType<typeof attachCompatAudio>;
onMounted(() => {
  if (props.subtitleKey && element.value) {
    element.value.textTracks.addEventListener('change', rememberTrack);
  }
  if (element.value)
    audio = attachCompatAudio(element.value, props.source, props.compatAudioCodec, (message) => emit('error', message));
});
onBeforeUnmount(() => {
  element.value?.textTracks.removeEventListener('change', rememberTrack);
  audio?.dispose();
});

function attemptAutoplay(event: Event) {
  const video = event.currentTarget as HTMLVideoElement;
  if (audio?.blocked()) {
    emit('autoplayBlocked');
    return;
  }
  void video.play().catch(() => emit('autoplayBlocked'));
}
</script>

<template>
  <video
    ref="element"
    class="native-video"
    controls
    playsinline
    preload="metadata"
    :poster="poster"
    :aria-label="title"
    @playing.once="rememberTrack"
    @canplay.once="attemptAutoplay"
    @error="emit('error', '浏览器无法加载或解码这个视频源文件')"
  >
    <source :src="source" :type="mimeType" />
    <track
      v-for="subtitle in subtitles"
      :key="subtitle.track_id"
      kind="subtitles"
      :src="subtitle.stream_url"
      :label="subtitle.label"
      :srclang="subtitle.language || 'und'"
      :default="subtitle.track_id === selected?.track_id"
    />
  </video>
</template>

<style scoped>
.native-video {
  width: 100%;
  height: 100%;
  background: #020617;
  object-fit: contain;
}
</style>
