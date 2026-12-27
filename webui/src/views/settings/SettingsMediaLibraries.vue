<script setup lang="ts">
import { Save } from '@lucide/vue';
import { onMounted, ref } from 'vue';
import { NAlert, NButton, NCard, NForm, NFormItem, NIcon, NInputNumber, NSpin } from 'naive-ui';
import { api } from '../../api';

const emit = defineEmits<{ message: [text: string, type?: 'success'] }>();
const intervalMinutes = ref<number | null>(360);
const loading = ref(true);
const saving = ref(false);
const error = ref('');

async function load() {
  loading.value = true;
  error.value = '';
  try {
    intervalMinutes.value = (await api.getSubtitleScanSettings()).interval_minutes;
  } catch (reason) {
    error.value = reason instanceof Error ? reason.message : '媒体库设置加载失败';
  } finally {
    loading.value = false;
  }
}

async function save() {
  if (loading.value || saving.value) return;
  if (intervalMinutes.value === null) {
    error.value = '请输入扫描周期';
    return;
  }
  saving.value = true;
  error.value = '';
  try {
    const result = await api.saveSubtitleScanSettings({ interval_minutes: intervalMinutes.value });
    intervalMinutes.value = result.interval_minutes;
    emit('message', '媒体库设置已保存并立即生效', 'success');
  } catch (reason) {
    error.value = reason instanceof Error ? reason.message : '媒体库设置保存失败';
  } finally {
    saving.value = false;
  }
}

onMounted(load);
</script>

<template>
  <section class="view-stack">
    <NCard :bordered="false">
      <NSpin :show="loading">
        <NForm class="settings-form" :show-feedback="false" @submit.prevent="save">
          <NFormItem label="MKV 字幕扫描周期（分钟）">
            <NInputNumber
              v-model:value="intervalMinutes"
              :min="0"
              :max="1440"
              :precision="0"
              :disabled="loading || saving"
              @update:value="error = ''"
            />
          </NFormItem>
          <p class="muted">
            设为 0 关闭周期扫描（默认 360 分钟 / 6 小时）；启动时扫描、人工重扫与播放按需提取不受影响。
          </p>
          <NAlert v-if="error" type="error" :bordered="false">{{ error }}</NAlert>
          <NButton type="primary" attr-type="submit" :loading="saving" :disabled="loading">
            <template #icon><NIcon :component="Save" /></template>
            保存媒体库设置
          </NButton>
        </NForm>
      </NSpin>
    </NCard>
  </section>
</template>
