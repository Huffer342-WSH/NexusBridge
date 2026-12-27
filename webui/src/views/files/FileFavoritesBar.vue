<script setup lang="ts">
import { Settings2 } from '@lucide/vue';
import { NButton, NIcon } from 'naive-ui';
import type { FileFavorite } from '../../types';
import { directoryName, sameDirectory } from './filePaths';

defineProps<{ items: FileFavorite[]; path: string; manageable?: boolean }>();
defineEmits<{ navigate: [path: string]; manage: [] }>();
</script>

<template>
  <nav v-if="items.length" class="favorites-bar" aria-label="收藏目录">
    <div class="favorites-links">
      <NButton
        v-for="item in items"
        :key="item.path"
        size="small"
        :type="sameDirectory(item.path, path) ? 'primary' : 'default'"
        :aria-current="sameDirectory(item.path, path) ? 'location' : undefined"
        :title="item.path"
        secondary
        @click="$emit('navigate', item.path)"
      >
        <span class="favorite-name">{{ item.name || directoryName(item.path) }}</span>
      </NButton>
    </div>
    <NButton
      v-if="manageable"
      quaternary
      size="small"
      aria-label="管理收藏目录"
      title="管理收藏目录"
      @click="$emit('manage')"
    >
      <template #icon><NIcon :component="Settings2" /></template>
    </NButton>
  </nav>
</template>

<style scoped>
.favorites-bar,
.favorites-links {
  display: flex;
  align-items: center;
  min-width: 0;
  gap: 8px;
}
.favorites-bar {
  flex: none;
}
.favorites-links {
  overflow-x: auto;
  padding: 2px;
  scrollbar-width: thin;
}
.favorite-name {
  max-width: min(180px, 45vw);
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}
[aria-current] {
  font-weight: 600;
}
</style>
