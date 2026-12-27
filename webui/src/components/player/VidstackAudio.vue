<!-- Vidstack 音频适配器使用浏览器原生 audio provider。 -->
<script setup lang="ts">
import { computed } from 'vue';
import 'vidstack/define/media-player.js';
import 'vidstack/define/media-outlet.js';
import 'vidstack/define/media-community-skin.js';
import 'vidstack/styles/base.css';
import 'vidstack/styles/defaults.css';
import 'vidstack/styles/community-skin/audio.css';

const props = defineProps<{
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

const playerSource = computed(() => ({
  src: props.source,
  type: props.mimeType,
}));
</script>

<template>
  <media-player
    class="vidstack-player"
    view-type="audio"
    stream-type="on-demand"
    load="eager"
    autoplay
    :src="playerSource"
    :title="name || title"
    @error="emit('error', '浏览器无法加载或解码这个音频源文件')"
    @play-fail="emit('autoplayBlocked')"
  >
    <media-outlet />
    <media-community-skin />
  </media-player>
</template>

<style scoped>
.vidstack-player {
  min-width: 0;
  width: min(680px, 100%);
  --media-brand: #2563eb;
  --media-focus-ring-color: #60a5fa;
}
</style>
