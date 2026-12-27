<!-- 封面的失败状态只属于当前卡片和图片源，翻页或更换地址后重新加载。 -->
<script setup lang="ts">
import { Film } from '@lucide/vue';
import { NIcon } from 'naive-ui';
import { onBeforeUnmount, ref, watch } from 'vue';

const props = defineProps<{ src: string; alt: string; label?: string }>();
const failed = ref(false);
const loaded = ref(false);
let retryTimer: ReturnType<typeof setTimeout> | undefined;

watch(
  () => props.src,
  () => {
    clearTimeout(retryTimer);
    retryTimer = undefined;
    failed.value = false;
    loaded.value = false;
  },
);

function onError() {
  loaded.value = false;
  failed.value = true;
  // 等待服务端首轮 30 秒退避结束。同一张卡片最多自动补试一次。
  if (retryTimer !== undefined) return;
  retryTimer = setTimeout(() => {
    failed.value = false;
  }, 35_000);
}

onBeforeUnmount(() => clearTimeout(retryTimer));
</script>

<template>
  <div v-if="!loaded" class="media-poster-placeholder">
    <NIcon :component="Film" size="28" />
    <span v-if="label">{{ label }}</span>
  </div>
  <img
    v-if="src && !failed"
    :key="src"
    :src="src"
    :alt="alt"
    :class="{ 'cover-loading': !loaded }"
    loading="lazy"
    @load="loaded = true"
    @error="onError"
  />
</template>

<style scoped>
.cover-loading {
  position: absolute;
  inset: 0;
  opacity: 0;
  pointer-events: none;
}

/* 全部视频的封面与截图共用一格，两者都未加载时只显示首个占位。 */
.media-poster:has(> img.cover-loading):not(:has(> img:not(.cover-loading))) > .media-poster-placeholder:first-child {
  display: grid;
}

.cover-loading + img {
  grid-column: 1 / -1;
}
</style>
