<script setup lang="ts">
import { computed, ref } from 'vue';
import { NButton, NCheckbox, NEmpty, NInput, NSelect, NSpace } from 'naive-ui';
import { ChevronDown, ChevronRight, Folder } from '@lucide/vue';
import type { QBFile } from '../types';
import { formatByteSize } from '../utils/format';

const props = defineProps<{ files: QBFile[]; preview?: boolean; removing?: boolean; disabled?: boolean }>();
const values = defineModel<Record<number, number>>({ required: true });
const keyword = ref('');
const sort = ref('name');
const collapsed = ref(new Set<string>());
const priorities = [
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
const search = computed(() => keyword.value.trim().toLowerCase());
const matching = computed(() => props.files.filter((f) => f.name.toLowerCase().includes(search.value)));
const hasSelectedMatch = computed(() => matching.value.some((f) => values.value[f.index] > 0));
const collator = new Intl.Collator('zh-CN', { numeric: true, sensitivity: 'base' });
type Group = { path: string; children: Map<string, Group>; files: QBFile[]; indices: number[] };
type Row = { path: string; depth: number } & ({ file: QBFile } | { indices: number[] });
const rows = computed(() => {
  const root: Group = { path: '', children: new Map(), files: [], indices: [] };
  for (const f of matching.value) {
    let group = root;
    for (const part of f.name.split('/').slice(0, -1)) {
      if (!group.children.has(part))
        group.children.set(part, {
          path: group.path ? group.path + '/' + part : part,
          children: new Map(),
          files: [],
          indices: [],
        });
      group = group.children.get(part)!;
      if (eligible(f)) group.indices.push(f.index);
    }
    group.files.push(f);
  }
  const out: Row[] = [];
  function flatten(group: Group, depth: number) {
    for (const folder of [...group.children.values()].sort((a, b) => collator.compare(a.path, b.path))) {
      out.push({ path: folder.path, depth, indices: folder.indices });
      if (search.value || !collapsed.value.has(folder.path)) flatten(folder, depth + 1);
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
function folderState(indices: number[]) {
  const disabled = !!props.disabled || !!search.value || !indices.length;
  const count = indices.reduce((sum, index) => sum + (values.value[index] ? 1 : 0), 0);
  return {
    checked: count > 0 && count === indices.length,
    indeterminate: count > 0 && count < indices.length,
    disabled,
    'aria-disabled': disabled,
  };
}
function setFolder(indices: number[], checked: boolean) {
  if (props.disabled || search.value) return;
  const next = { ...values.value };
  for (const index of indices) next[index] = checked ? next[index] || 1 : 0;
  values.value = next;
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
      <NButton size="small" :disabled="disabled" @click="setMatching((f) => values[f.index] || 1)">全选</NButton>
      <NButton size="small" :disabled="disabled || !hasSelectedMatch" @click="setMatching(() => 0)">清空</NButton>
      <NButton size="small" :disabled="disabled" @click="setMatching((f) => (values[f.index] ? 0 : 1))">反选</NButton>
      <NButton size="small" :disabled="disabled" @click="setMatching((f) => (f.video ? 1 : 0))">仅视频</NButton>
      <NButton
        v-if="!preview && !removing"
        size="small"
        :disabled="disabled"
        @click="setMatching((f) => (f.progress < 1 ? 1 : 0))"
        >仅未完成</NButton
      >
      <NSelect
        v-if="!preview && !removing"
        size="small"
        style="width: 152px"
        :disabled="disabled || !hasSelectedMatch"
        aria-label="已选文件优先级"
        placeholder="已选文件优先级"
        :value="null"
        :options="priorities"
        @update:value="(p) => setMatching((f) => (values[f.index] ? p : 0))"
      />
    </NSpace>
    <small v-if="search">批量操作仅影响匹配的 {{ matching.length }} 个文件</small>
    <div class="rows">
      <div
        v-for="row in rows"
        :key="'file' in row ? 'f' + row.file.index : 'd' + row.path"
        :style="{ paddingLeft: Math.min(5, row.depth) * 12 + 'px' }"
      >
        <div v-if="'file' in row" class="line">
          <NCheckbox
            class="file-check"
            :disabled="disabled || !eligible(row.file)"
            :aria-disabled="!!disabled || !eligible(row.file)"
            :checked="!!values[row.file.index]"
            :aria-label="row.path"
            @update:checked="(checked) => setOne(row.file.index, checked ? 1 : 0)"
          >
            <span class="name" :title="row.path">
              <span>{{ row.path.split('/').pop() }}</span>
              <small
                >{{ formatByteSize(row.file.size)
                }}<template v-if="!preview">
                  ·
                  {{
                    row.file.progress >= 1 && !row.file.available
                      ? '本地缺失'
                      : Math.floor(row.file.progress * 100) + '%'
                  }}</template
                ></small
              >
            </span>
          </NCheckbox>
          <NSelect
            v-if="!preview && !removing"
            size="small"
            style="width: 100px"
            :disabled="disabled || !values[row.file.index]"
            :aria-label="'下载优先级 ' + row.path"
            placeholder="未勾选"
            :value="values[row.file.index] || null"
            :options="priorities"
            @update:value="(p) => setOne(row.file.index, p)"
          />
        </div>
        <div v-else class="line">
          <NCheckbox
            v-bind="folderState(row.indices)"
            :aria-label="'选择整个目录 ' + row.path"
            :title="search ? '清除搜索后可选择整个目录' : row.path"
            @update:checked="(checked) => setFolder(row.indices, checked)"
          />
          <button
            type="button"
            class="folder"
            :disabled="!!search"
            :aria-expanded="!!search || !collapsed.has(row.path)"
            @click="toggle(row.path)"
          >
            <component :is="collapsed.has(row.path) && !search ? ChevronRight : ChevronDown" :size="14" />
            <Folder :size="16" />{{ row.path.split('/').pop() }}
          </button>
        </div>
      </div>
      <NEmpty v-if="!rows.length" size="small" description="没有匹配的文件" />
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
  min-width: 0;
  padding: 0;
  text-align: left;
  background: none;
  border: 0;
  color: #2563eb;
  cursor: pointer;
  font: inherit;
  overflow-wrap: anywhere;
}
.folder:disabled {
  color: #667085;
  cursor: not-allowed;
}
.folder svg,
.line > .n-select {
  flex: none;
}
.line {
  border-bottom: 1px solid #f1f5f9;
}
.file-check {
  flex: 1;
  min-width: 0;
  align-items: center;
}
.file-check :deep(.n-checkbox__label) {
  min-width: 0;
  flex: 1;
}
.name {
  display: grid;
  grid-template-columns: minmax(0, 1fr);
}
.rows .n-empty {
  padding-block: 16px;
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
