<script setup lang="ts">
import { SlidersHorizontal } from '@lucide/vue';
import { NButton, NIcon, NPopover, NRadioButton, NRadioGroup, NSelect, NSlider, NTooltip } from 'naive-ui';
import { MEDIA_DISPLAY_LIMITS } from '../../composables/useMediaDisplaySettings';
import type { MediaDisplaySettings, MediaTitleMode } from '../../composables/useMediaDisplaySettings';

const props = defineProps<{ modelValue: MediaDisplaySettings; mobile: boolean }>();
const emit = defineEmits<{ 'update:modelValue': [value: MediaDisplaySettings] }>();

const titleModeOptions = [
  { label: '完整展示', value: 'full' },
  { label: '截断', value: 'truncate' },
  { label: '滚动', value: 'scroll' },
];

/** 更新单个展示设置并生成新对象。 */
function updateSetting<K extends keyof MediaDisplaySettings>(key: K, value: MediaDisplaySettings[K]) {
  emit('update:modelValue', { ...props.modelValue, [key]: value });
}

/** 更新媒体布局模式。 */
function updateLayout(value: unknown) {
  if (value === 'card' || value === 'list') updateSetting('layout', value);
}

function updateColumns(value: unknown) {
  if (value === 1 || value === 2) updateSetting('mobileColumns', value);
}

/** 更新卡片标题展示模式。 */
function updateTitleMode(value: MediaTitleMode) {
  updateSetting('titleMode', value);
}
</script>

<template>
  <div class="media-quick-settings">
    <NPopover trigger="click" placement="bottom-end" style="width: min(320px, calc(100vw - 40px))">
      <template #trigger>
        <NTooltip>
          <template #trigger>
            <NButton secondary aria-label="展示设置" class="media-settings-trigger">
              <template #icon><NIcon :component="SlidersHorizontal" /></template>
            </NButton>
          </template>
          展示设置
        </NTooltip>
      </template>
      <div class="media-settings-panel">
        <div>
          <strong>展示形式</strong>
          <NRadioGroup
            class="media-layout-buttons"
            :value="modelValue.layout"
            aria-label="展示形式"
            @update:value="updateLayout"
          >
            <NRadioButton value="list">列表</NRadioButton>
            <NRadioButton value="card">卡片</NRadioButton>
          </NRadioGroup>
        </div>
        <template v-if="modelValue.layout === 'card'">
          <div v-if="mobile">
            <strong>卡片大小</strong>
            <NRadioGroup
              class="media-layout-buttons"
              :value="modelValue.mobileColumns"
              aria-label="卡片大小"
              @update:value="updateColumns"
            >
              <NRadioButton :value="1">大卡片 · 单列</NRadioButton>
              <NRadioButton :value="2">小卡片 · 双列</NRadioButton>
            </NRadioGroup>
          </div>
          <div v-else>
            <strong>卡片最小宽度 {{ modelValue.cardMinWidth }}px</strong>
            <NSlider
              aria-label="卡片最小宽度"
              :value="modelValue.cardMinWidth"
              :min="MEDIA_DISPLAY_LIMITS.cardMinWidth.min"
              :max="MEDIA_DISPLAY_LIMITS.cardMinWidth.max"
              :step="MEDIA_DISPLAY_LIMITS.cardMinWidth.step"
              @update:value="updateSetting('cardMinWidth', $event)"
            />
          </div>
          <div>
            <strong>标题展示</strong>
            <NSelect
              aria-label="标题展示"
              :value="modelValue.titleMode"
              :options="titleModeOptions"
              @update:value="updateTitleMode"
            />
          </div>
          <div v-if="modelValue.titleMode !== 'full'">
            <strong
              >{{ modelValue.titleMode === 'truncate' ? '截断行数' : '滚动区域行数' }}：{{
                modelValue.titleLines
              }}</strong
            >
            <NSlider
              :aria-label="modelValue.titleMode === 'truncate' ? '截断行数' : '滚动区域行数'"
              :value="modelValue.titleLines"
              :min="MEDIA_DISPLAY_LIMITS.titleLines.min"
              :max="MEDIA_DISPLAY_LIMITS.titleLines.max"
              :step="MEDIA_DISPLAY_LIMITS.titleLines.step"
              @update:value="updateSetting('titleLines', $event)"
            />
          </div>
        </template>
      </div>
    </NPopover>
  </div>
</template>
