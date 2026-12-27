<script lang="ts">
export type QBFilterValue = 'all' | 'absent' | 'present' | 'incomplete' | 'complete';
</script>

<script setup lang="ts">
import { computed } from 'vue';
import { NSelect } from 'naive-ui';

type Task = 'all' | 'absent' | 'present';
type Progress = 'all' | 'complete' | 'incomplete';

const props = defineProps<{ modelValue?: QBFilterValue; qbTask?: Task; qbProgress?: Progress }>();
const emit = defineEmits<{
  'update:modelValue': [value: QBFilterValue];
  update: [task: Task, progress: Progress];
}>();
const options = [
  { label: 'qB 状态：全部', value: 'all' },
  { label: '未添加', value: 'absent' },
  { label: '已添加（全部）', value: 'present' },
  { label: '已添加 · 已完成', value: 'complete' },
  { label: '已添加 · 未完成', value: 'incomplete' },
];
const value = computed(() => {
  if (props.modelValue) return props.modelValue;
  if (props.qbTask !== 'present') return props.qbTask ?? 'all';
  return props.qbProgress && props.qbProgress !== 'all' ? props.qbProgress : 'present';
});

function update(value: QBFilterValue) {
  emit('update:modelValue', value);
  if (value === 'complete' || value === 'incomplete') emit('update', 'present', value);
  else emit('update', value, 'all');
}
</script>

<template>
  <NSelect class="qb-filter" :value="value" :options="options" aria-label="qB 状态筛选" @update:value="update" />
</template>
