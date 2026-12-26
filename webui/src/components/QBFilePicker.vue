<script setup lang="ts">
import { computed, ref } from 'vue';
import { NButton, NCheckbox, NInput, NSelect, NSpace } from 'naive-ui';
import { ChevronDown, ChevronRight, Folder } from '@lucide/vue';
import type { QBFile } from '../types';
import { formatByteSize } from '../utils/format';

const props = defineProps<{ files: QBFile[]; preview?: boolean; removing?: boolean; disabled?: boolean }>();
const values = defineModel<Record<number, number>>({ required: true });
const keyword = ref('');
const sort = ref('name');
const collapsed = ref(new Set<string>());
const priorities = [
  { label: '不下载', value: 0 },
  { label: '正常', value: 1 },
  { label: '高', value: 6 },
  { label: '最高', value: 7 },
];
const orderOptions = [
  { label: '名称', value: 'name' },
  { label: '大小 ↓', value: 'size' },
  { label: '进度 ↓', value: 'progress' },
];
const selected = computed(() => props.files.filter((f) => values.value[f.index] > 0));
const total = computed(() => selected.value.reduce((sum, f) => sum + f.size, 0));
const matching = computed(() =>
  props.files.filter((f) => f.name.toLowerCase().includes(keyword.value.trim().toLowerCase())),
);
const collator = new Intl.Collator('zh-CN', { numeric: true, sensitivity: 'base' });
type Group = { path: string; children: Map<string, Group>; files: QBFile[] };
type Row = { path: string; depth: number; file?: QBFile };
const rows = computed(() => {
  const root: Group = { path: '', children: new Map(), files: [] };
  for (const f of matching.value) {
    let group = root;
    for (const part of f.name.split('/').slice(0, -1)) {
      if (!group.children.has(part))
        group.children.set(part, { path: group.path ? group.path + '/' + part : part, children: new Map(), files: [] });
      group = group.children.get(part)!;
    }
    group.files.push(f);
  }
  const out: Row[] = [];
  function flatten(group: Group, depth: number) {
    for (const folder of [...group.children.values()].sort((a, b) => collator.compare(a.path, b.path))) {
      out.push({ path: folder.path, depth });
      if (keyword.value || !collapsed.value.has(folder.path)) flatten(folder, depth + 1);
    }
    for (const file of group.files.sort(
      (a, b) =>
        (sort.value === 'size' ? b.size - a.size : sort.value === 'progress' ? b.progress - a.progress : 0) ||
        collator.compare(a.name, b.name),
    )) {
      out.push({ file, path: file.name, depth });
    }
  }
  flatten(root, 0);
  return out;
});
function eligible(f: QBFile) {
  return !props.removing || (f.progress >= 1 && f.available);
}
function setMatching(choose: (f: QBFile) => number) {
  const next = { ...values.value };
  for (const f of matching.value) if (eligible(f)) next[f.index] = choose(f);
  values.value = next;
}
function setOne(index: number, p: number) {
  values.value = { ...values.value, [index]: p };
}
function toggle(path: string) {
  if (collapsed.value.has(path)) collapsed.value.delete(path);
  else collapsed.value.add(path);
}
</script>
<template>
  <div class="file-picker">
    <div class="filter">
      <NInput v-model:value="keyword" clearable placeholder="搜索文件或目录" size="small" />
      <NSelect
        v-model:value="sort"
        size="small"
        :options="preview ? orderOptions.slice(0, 2) : orderOptions"
        aria-label="文件排序"
      />
    </div>
    <NSpace size="small" align="center">
      <NButton size="tiny" :disabled="disabled" @click="setMatching((f) => values[f.index] || 1)">全选</NButton>
      <NButton size="tiny" :disabled="disabled" @click="setMatching((f) => (values[f.index] ? 0 : 1))">反选</NButton>
      <NButton size="tiny" :disabled="disabled" @click="setMatching((f) => (f.video ? 1 : 0))">仅视频</NButton>
      <NButton
        v-if="!preview && !removing"
        size="tiny"
        :disabled="disabled"
        @click="setMatching((f) => (f.progress < 1 ? 1 : 0))"
        >仅未完成</NButton
      >
      <NSelect
        v-if="!preview && !removing"
        size="small"
        style="width: 132px"
        :disabled="disabled"
        placeholder="已选文件优先级"
        :value="null"
        :options="priorities"
        @update:value="(p) => setMatching((f) => (values[f.index] ? p : 0))"
      />
    </NSpace>
    <small v-if="keyword">批量操作仅影响匹配的 {{ matching.length }} 个文件</small>
    <div class="rows">
      <div
        v-for="row in rows"
        :key="row.file ? 'f' + row.file.index : 'd' + row.path"
        :style="{ paddingLeft: Math.min(5, row.depth) * 12 + 'px' }"
      >
        <div v-if="row.file" class="line">
          <NCheckbox
            :disabled="disabled || !eligible(row.file)"
            :aria-disabled="!!disabled || !eligible(row.file)"
            :checked="!!values[row.file.index]"
            :aria-label="row.path"
            @update:checked="(checked) => setOne(row.file!.index, checked ? 1 : 0)"
          />
          <div class="name" :title="row.path">
            <span>{{ row.path.split('/').pop() }}</span>
            <small
              >{{ formatByteSize(row.file.size)
              }}<template v-if="!preview">
                ·
                {{
                  row.file.progress >= 1 && !row.file.available ? '本地缺失' : Math.floor(row.file.progress * 100) + '%'
                }}</template
              ></small
            >
          </div>
          <NSelect
            v-if="!preview && !removing"
            size="small"
            style="width: 100px"
            :disabled="disabled"
            :value="values[row.file.index]"
            :options="priorities"
            @update:value="(p) => setOne(row.file!.index, p)"
          />
        </div>
        <button v-else type="button" class="folder" :disabled="!!keyword" @click="toggle(row.path)">
          <component :is="collapsed.has(row.path) && !keyword ? ChevronRight : ChevronDown" :size="14" /><Folder
            :size="16"
          />{{ row.path.split('/').pop() }}
        </button>
      </div>
      <small v-if="!rows.length">没有匹配的文件</small>
    </div>
    <strong
      >{{ removing ? '待删除' : '已选择下载' }} {{ selected.length }} / {{ files.length }} ·
      {{ formatByteSize(total) }}</strong
    >
  </div>
</template>
<style scoped>
.file-picker {
  display: grid;
  gap: 12px;
  min-width: 0;
  grid-template-columns: minmax(0, 1fr);
}
.filter {
  display: grid;
  grid-template-columns: minmax(0, 1fr) 110px;
  gap: 8px;
}
.rows {
  max-height: 38vh;
  overflow: auto;
  border-block: 1px solid #e2e8f0;
  padding: 4px;
}
.line,
.folder {
  display: flex;
  gap: 8px;
  align-items: center;
  padding: 8px 0;
}
.folder {
  background: none;
  border: 0;
  color: #2563eb;
  cursor: pointer;
  font: inherit;
  overflow-wrap: anywhere;
}
.line {
  border-bottom: 1px solid #f1f5f9;
}
.name {
  display: grid;
  flex: 1;
  min-width: 0;
}
.name span {
  overflow: hidden;
  white-space: nowrap;
  text-overflow: ellipsis;
}
small {
  color: #667085;
}
</style>
