<script setup lang="ts">
import { ChevronRight, Pencil, RefreshCw, Star, X } from '@lucide/vue';
import { computed, nextTick, ref, useTemplateRef, watch } from 'vue';
import { NButton, NIcon, NInput } from 'naive-ui';
import { breadcrumbs } from './filePaths';

const props = defineProps<{ path: string; favorite: boolean; canFavorite: boolean; refreshing: boolean }>();
const emit = defineEmits<{ navigate: [path: string]; toggle: []; refresh: [] }>();
const crumbs = computed(() => breadcrumbs(props.path));
const favoriteLabel = computed(() => (props.favorite ? '取消收藏当前目录' : '收藏当前目录'));
const editing = ref(false);
const draft = ref('');
const input = useTemplateRef('input');
const trail = useTemplateRef('trail');

watch(
  [trail, () => props.path],
  ([element], _, onCleanup) => {
    if (!element) return;
    const observer = new ResizeObserver(() => {
      element.scrollLeft = element.scrollWidth;
    });
    observer.observe(element);
    onCleanup(() => observer.disconnect());
  },
  { flush: 'post' },
);

async function edit() {
  draft.value = props.path;
  editing.value = true;
  await nextTick();
  input.value?.focus();
  input.value?.select();
}

function submit(event?: KeyboardEvent) {
  if (event?.isComposing) return;
  editing.value = false;
  emit('navigate', draft.value.trim());
}
</script>

<template>
  <div class="file-address" @keydown.esc="editing = false">
    <template v-if="editing">
      <NInput
        ref="input"
        v-model:value="draft"
        placeholder="输入本机完整目录路径"
        :input-props="{ 'aria-label': '目录路径' }"
        @keydown.enter="submit"
      />
      <NButton size="small" type="primary" text class="go-button" @mousedown.prevent @click="submit()">转到</NButton>
      <NButton quaternary size="small" aria-label="取消编辑路径" title="取消编辑路径" @click="editing = false">
        <template #icon><NIcon :component="X" /></template>
      </NButton>
    </template>
    <template v-else>
      <nav ref="trail" class="file-crumbs" aria-label="目录路径" @click="edit">
        <template v-for="(item, index) in crumbs" :key="item.path">
          <NIcon v-if="index" :component="ChevronRight" />
          <NButton
            quaternary
            size="small"
            :title="item.path || item.name"
            :aria-current="item.path === path ? 'page' : undefined"
            @click.stop="emit('navigate', item.path)"
          >
            <span class="crumb-name">{{ item.name }}</span>
          </NButton>
        </template>
      </nav>
      <NButton quaternary size="small" aria-label="编辑路径" title="编辑路径" @click="edit">
        <template #icon><NIcon :component="Pencil" /></template>
      </NButton>
    </template>
    <NButton
      quaternary
      size="small"
      :disabled="!path || !canFavorite"
      :aria-label="favoriteLabel"
      :title="favoriteLabel"
      :aria-pressed="favorite"
      @click="emit('toggle')"
    >
      <template #icon
        ><NIcon><Star :fill="favorite ? 'currentColor' : 'none'" :class="{ starred: favorite }" /></NIcon
      ></template>
    </NButton>
    <NButton quaternary size="small" aria-label="刷新" title="刷新" @click="emit('refresh')">
      <template #icon><NIcon :class="{ rotating: refreshing }" :component="RefreshCw" /></template>
    </NButton>
  </div>
</template>

<style scoped>
.file-address,
.file-crumbs {
  display: flex;
  align-items: center;
  min-width: 0;
}
.file-address {
  padding: 0 4px;
  background: #fff;
  border: 1px solid #e4e7ec;
  border-radius: 6px;
  color: #667085;
  min-height: 36px;
}
.file-address :deep(.n-input),
.file-crumbs {
  flex: 1;
  min-width: 0;
}
.go-button {
  padding-inline: 8px;
}
.file-crumbs {
  align-self: stretch;
  overflow-x: auto;
  cursor: text;
  scrollbar-width: thin;
}
.file-crumbs > * {
  flex: none;
}
.file-crumbs :deep(.n-button) {
  padding-inline: 6px;
}
.crumb-name {
  max-width: min(220px, 36vw);
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}
[aria-current] {
  font-weight: 600;
}
.starred {
  color: #d97706;
}
.rotating {
  animation: refresh 1s linear infinite;
}
@keyframes refresh {
  to {
    transform: rotate(360deg);
  }
}
@media (prefers-reduced-motion: reduce) {
  .rotating {
    animation: none;
    color: #2563eb;
  }
}
</style>
