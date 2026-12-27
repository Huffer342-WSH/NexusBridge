<script setup lang="ts">
import { ArrowDown, ArrowUp, FolderPlus, Trash2 } from '@lucide/vue';
import { computed, ref } from 'vue';
import { NButton, NEmpty, NIcon, NInput, NModal, NSpace } from 'naive-ui';
import FilePickerDialog from '../../components/FilePickerDialog.vue';
import type { FileFavorite } from '../../types';
import { directoryName, sameDirectory } from './filePaths';

const props = defineProps<{ saving: boolean; save: (items: FileFavorite[]) => Promise<boolean> }>();
const show = ref(false);
const pickerOpen = ref(false);
const duplicate = ref('');
const original = ref<FileFavorite[]>([]);
const draft = ref<FileFavorite[]>([]);
const dirty = computed(
  () =>
    draft.value.length !== original.value.length ||
    draft.value.some((item, index) => {
      const saved = original.value[index];
      return item.path !== saved.path || (item.name || '') !== (saved.name || '');
    }),
);

function open(items: FileFavorite[]) {
  original.value = items;
  duplicate.value = '';
  draft.value = items.map((item) => ({ ...item }));
  show.value = true;
}

function addDirectory(path: string) {
  if (draft.value.some((item) => sameDirectory(item.path, path))) {
    duplicate.value = path;
    return;
  }
  duplicate.value = '';
  draft.value.push({ path });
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
    :mask-closable="!saving && !dirty"
    :close-on-esc="!saving"
  >
    <div class="favorite-list">
      <NEmpty v-if="!draft.length" description="暂无收藏目录。可点击地址栏星标收藏当前目录，或点击「添加目录」。" />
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
            @click="
              draft.splice(index, 1);
              duplicate = '';
            "
          >
            <template #icon><NIcon :component="Trash2" /></template>
          </NButton>
        </NSpace>
        <small>{{ item.path }}</small>
      </div>
    </div>
    <template #footer>
      <p v-if="duplicate" class="muted" role="status" style="overflow-wrap: anywhere">
        目录已在列表中：{{ duplicate }}
      </p>
      <NSpace justify="space-between">
        <NButton :disabled="saving" @click="pickerOpen = true">
          <template #icon><NIcon :component="FolderPlus" /></template>
          添加目录
        </NButton>
        <NSpace>
          <NButton :disabled="saving" @click="show = false">取消</NButton>
          <NButton type="primary" :loading="saving" :disabled="!dirty" @click="submit">保存</NButton>
        </NSpace>
      </NSpace>
    </template>
  </NModal>
  <FilePickerDialog v-model:show="pickerOpen" mode="directory" title="添加收藏目录" @select="addDirectory" />
</template>

<style scoped>
.favorite-list {
  display: grid;
  grid-template-columns: minmax(0, 1fr);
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
