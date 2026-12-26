<script lang="ts">
export type QBFilterValue = 'all' | 'absent' | 'present' | 'incomplete' | 'complete';
</script>

<script setup lang="ts">
import { ChevronDown, RotateCcw } from '@lucide/vue';
import { computed, ref } from 'vue';
import { NButton, NCheckbox, NIcon, NPopover } from 'naive-ui';

const qbFilterValue = defineModel<QBFilterValue>({ required: true });
const qbFilterOpen = ref(false);
const qbFilterLabel = computed(() => {
  switch (qbFilterValue.value) {
    case 'absent':
      return '未添加';
    case 'present':
      return '已添加';
    case 'complete':
      return '已完成';
    case 'incomplete':
      return '未完成';
    default:
      return '全部';
  }
});
const qbAbsentChecked = computed(() => qbFilterValue.value === 'absent');
const qbPresentChecked = computed(() => qbFilterValue.value === 'present');
const qbPresentIndeterminate = computed(
  () => qbFilterValue.value === 'complete' || qbFilterValue.value === 'incomplete',
);
const qbCompleteChecked = computed(() => qbFilterValue.value === 'present' || qbFilterValue.value === 'complete');
const qbIncompleteChecked = computed(() => qbFilterValue.value === 'present' || qbFilterValue.value === 'incomplete');

/** 切换未添加分类，并保持筛选结果可由后端准确分页。 */
function toggleQBAbsent() {
  qbFilterValue.value = qbFilterValue.value === 'absent' ? 'all' : 'absent';
}

/** 切换已添加分类；半选时补全两个进度子项。 */
function toggleQBPresent() {
  qbFilterValue.value = qbFilterValue.value === 'present' ? 'all' : 'present';
}

/** 切换一个进度叶节点。 */
function toggleQBProgress(value: 'complete' | 'incomplete') {
  const current = qbFilterValue.value;
  const sibling = value === 'complete' ? 'incomplete' : 'complete';
  if (current === 'present') {
    qbFilterValue.value = sibling;
    return;
  }
  if (current === value) {
    qbFilterValue.value = 'all';
    return;
  }
  qbFilterValue.value = current === sibling ? 'present' : value;
}
</script>

<template>
  <NPopover
    v-model:show="qbFilterOpen"
    trigger="click"
    placement="bottom-start"
    :show-arrow="false"
    content-class="qb-filter-popover"
  >
    <template #trigger>
      <NButton secondary class="qb-filter-trigger" :aria-expanded="qbFilterOpen" aria-haspopup="menu">
        <span class="qb-filter-trigger-label">
          <span class="qb-filter-badge">qB</span>
          <span>{{ qbFilterLabel }}</span>
        </span>
        <NIcon :component="ChevronDown" class="qb-filter-chevron" />
      </NButton>
    </template>
    <div class="qb-filter-menu" role="menu" aria-label="qB 状态筛选">
      <NCheckbox :checked="qbAbsentChecked" class="qb-filter-check" @update:checked="toggleQBAbsent">
        未添加
      </NCheckbox>
      <NCheckbox
        :checked="qbPresentChecked"
        :indeterminate="qbPresentIndeterminate"
        class="qb-filter-check"
        @update:checked="toggleQBPresent"
      >
        已添加
      </NCheckbox>
      <NCheckbox
        :checked="qbCompleteChecked"
        class="qb-filter-check qb-filter-check--grandchild"
        @update:checked="toggleQBProgress('complete')"
      >
        已完成
      </NCheckbox>
      <NCheckbox
        :checked="qbIncompleteChecked"
        class="qb-filter-check qb-filter-check--grandchild"
        @update:checked="toggleQBProgress('incomplete')"
      >
        未完成
      </NCheckbox>
      <div class="qb-filter-footer">
        <span>未选择时显示全部</span>
        <NButton
          text
          size="tiny"
          :disabled="qbFilterValue === 'all'"
          class="qb-filter-reset"
          @click="qbFilterValue = 'all'"
        >
          <template #icon><NIcon :component="RotateCcw" /></template>
          重置筛选
        </NButton>
      </div>
    </div>
  </NPopover>
</template>
