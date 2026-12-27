<script setup lang="ts">
import { ArrowDown, ArrowUp, Trash2 } from '@lucide/vue';
import { ref } from 'vue';
import { NButton, NEmpty, NIcon, NInput, NModal, NSpace } from 'naive-ui';
import type { FileFavorite } from '../../types';
import { directoryName } from './filePaths';

const props = defineProps<{ saving: boolean; save: (items: FileFavorite[]) => Promise<boolean> }>();
const show = ref(false);
const draft = ref<FileFavorite[]>([]);

function open(items: FileFavorite[]) {
  draft.value = items.map((item) => ({ ...item }));
  show.value = true;
}

function move(index: number, offset: number) {
  const [item] = draft.value.splice(index, 1);
  draft.value.splice(index + offset, 0, item);
}

async function submit() {
  if (await props.save(draft.value)) show.value = false;
}

defineExpose({ open });
</script>

<template>
  <NModal
    v-model:show="show"
    preset="card"
    title="管理收藏目录"
    style="width: min(600px, calc(100vw - 32px))"
    :closable="!saving"
    :mask-closable="!saving"
    :close-on-esc="!saving"
  >
    <div class="favorite-list">
      <NEmpty v-if="!draft.length" description="暂无收藏目录" />
      <div v-for="(item, index) in draft" :key="item.path" class="favorite-row">
        <NInput
          v-model:value="item.name"
          :disabled="saving"
          :input-props="{ 'aria-label': '目录别名' }"
          :placeholder="directoryName(item.path)"
          :maxlength="80"
          clearable
        />
        <NSpace :size="4" :wrap="false">
          <NButton quaternary aria-label="上移" :disabled="saving || !index" @click="move(index, -1)">
            <template #icon><NIcon :component="ArrowUp" /></template>
          </NButton>
          <NButton
            quaternary
            aria-label="下移"
            :disabled="saving || index === draft.length - 1"
            @click="move(index, 1)"
          >
            <template #icon><NIcon :component="ArrowDown" /></template>
          </NButton>
          <NButton
            quaternary
            type="error"
            aria-label="删除收藏"
            title="删除收藏"
            :disabled="saving"
            @click="draft.splice(index, 1)"
          >
            <template #icon><NIcon :component="Trash2" /></template>
          </NButton>
        </NSpace>
        <small>{{ item.path }}</small>
      </div>
    </div>
    <template #footer>
      <NSpace justify="end">
        <NButton :disabled="saving" @click="show = false">取消</NButton>
        <NButton type="primary" :loading="saving" @click="submit">保存</NButton>
      </NSpace>
    </template>
  </NModal>
</template>

<style scoped>
.favorite-list {
  display: grid;
  gap: 16px;
  max-height: min(60vh, 520px);
  overflow-y: auto;
}
.favorite-row {
  display: grid;
  grid-template-columns: minmax(0, 1fr) auto;
  align-items: center;
  gap: 4px 8px;
}
.favorite-row small {
  color: #667085;
  grid-column: 1 / -1;
  overflow-wrap: anywhere;
}
</style>
