<!-- 封面的失败状态只属于当前卡片和图片源，翻页或更换地址后重新加载。 -->
<script setup lang="ts">
import { Film } from '@lucide/vue';
import { NIcon } from 'naive-ui';
import { onBeforeUnmount, ref } from 'vue';

defineProps<{ src: string; alt: string; label?: string }>();
const failed = ref(false);
let retryTimer: ReturnType<typeof setTimeout> | undefined;

function onError() {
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
  <img v-if="src && !failed" :src="src" :alt="alt" loading="lazy" @error="onError" />
  <div v-else class="media-poster-placeholder">
    <NIcon :component="Film" size="28" />
    <span v-if="label">{{ label }}</span>
  </div>
</template>
