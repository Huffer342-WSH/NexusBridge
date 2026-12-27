<!-- 原生音频适配器用于构建配置切换和播放器降级。 -->
<script setup lang="ts">
defineProps<{
  source: string;
  mimeType: string;
  name: string;
  poster?: string;
  title: string;
}>();

const emit = defineEmits<{
  error: [message: string];
  autoplayBlocked: [];
}>();

function attemptAutoplay(event: Event) {
  const audio = event.currentTarget as HTMLAudioElement;
  void audio.play().catch(() => emit('autoplayBlocked'));
}
</script>

<template>
  <audio
    class="native-audio-control"
    controls
    autoplay
    preload="metadata"
    :aria-label="name || title"
    @canplay.once="attemptAutoplay"
    @error="emit('error', '浏览器无法加载或解码这个音频源文件')"
  >
    <source :src="source" :type="mimeType" />
  </audio>
</template>

<style scoped>
.native-audio-control {
  min-width: 0;
  width: min(680px, 100%);
}
</style>
