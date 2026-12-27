<script setup lang="ts">
import { computed, onMounted, ref } from 'vue';
import { NAlert, NButton, NForm, NFormItem, NInputNumber, NSpace, NSwitch, NTag } from 'naive-ui';
import { api } from '../../api';
import type { SiteSchedule } from '../../types';

const props = defineProps<{ siteId: string }>();
const schedule = ref<SiteSchedule>();
const original = ref<SiteSchedule>();
const dirty = computed(
  () =>
    schedule.value?.enabled !== original.value?.enabled ||
    schedule.value?.interval_seconds !== original.value?.interval_seconds,
);
const busy = ref(false);
const error = ref('');
const saved = ref(false);

function clearFeedback() {
  saved.value = false;
  error.value = '';
}

async function load() {
  busy.value = true;
  error.value = '';
  try {
    schedule.value = await api.getSiteSchedule(props.siteId);
    original.value = { ...schedule.value };
  } catch (cause) {
    error.value = cause instanceof Error ? cause.message : '无法读取定时扫描设置';
  } finally {
    busy.value = false;
  }
}

async function save() {
  if (!schedule.value || busy.value) return;
  busy.value = true;
  clearFeedback();
  try {
    const { enabled, interval_seconds } = schedule.value;
    schedule.value = await api.saveSiteSchedule(props.siteId, { enabled, interval_seconds });
    original.value = { ...schedule.value };
    saved.value = true;
  } catch (cause) {
    error.value = cause instanceof Error ? cause.message : '无法保存定时扫描设置';
  } finally {
    busy.value = false;
  }
}

onMounted(load);
</script>

<template>
  <section class="attendance-settings">
    <div class="attendance-heading">
      <div>
        <NSpace align="center">
          <strong>定时扫描</strong>
          <NTag v-if="dirty" role="status" size="small" type="warning">有未保存修改</NTag>
          <NTag v-else-if="saved" role="status" size="small" type="success">扫描设置已保存</NTag>
        </NSpace>
        <p class="muted">按设定间隔增量扫描，扫描页数受全局上限限制。</p>
      </div>
      <NSwitch
        v-if="schedule"
        v-model:value="schedule.enabled"
        aria-label="定时扫描"
        :disabled="busy"
        @update:value="clearFeedback"
      />
    </div>
    <NForm v-if="schedule" class="settings-form attendance-form" :show-feedback="false" @submit.prevent="save">
      <NFormItem label="间隔（分钟）">
        <NInputNumber
          :value="schedule.interval_seconds / 60"
          :min="1"
          :max="1440"
          :precision="0"
          :disabled="busy || !schedule.enabled"
          @update:value="
            (value) => {
              if (schedule && value !== null) schedule.interval_seconds = value * 60;
              clearFeedback();
            }
          "
        />
      </NFormItem>
      <div v-if="schedule.last_run_at || (schedule.enabled && schedule.next_run_at)" class="attendance-status muted">
        <span v-if="schedule.last_run_at">上次扫描 {{ new Date(schedule.last_run_at).toLocaleString() }}</span>
        <span v-if="schedule.enabled && schedule.next_run_at"
          >下次扫描 {{ new Date(schedule.next_run_at).toLocaleString() }}</span
        >
      </div>
      <NAlert v-if="schedule.last_error" type="warning" :bordered="false" class="text-break">{{
        schedule.last_error
      }}</NAlert>
      <NButton secondary type="primary" attr-type="submit" :loading="busy">保存扫描设置</NButton>
    </NForm>
    <p v-else-if="busy" class="muted">正在读取扫描设置…</p>
    <NAlert v-if="error" type="error" :bordered="false" class="text-break">
      <NSpace align="center" :size="12">
        <span>{{ error }}</span>
        <NButton v-if="!schedule" size="small" @click="load">重试</NButton>
      </NSpace>
    </NAlert>
  </section>
</template>

<style scoped>
.attendance-settings {
  gap: 12px;
}
.attendance-status {
  margin-bottom: 0;
}
</style>
