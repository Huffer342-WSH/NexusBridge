<script setup lang="ts">
import { onMounted, ref } from 'vue';
import { NAlert, NButton, NForm, NFormItem, NInputNumber, NSpace, NSwitch } from 'naive-ui';
import { api } from '../../api';
import type { SiteSchedule } from '../../types';

const props = defineProps<{ siteId: string }>();
const schedule = ref<SiteSchedule>();
const busy = ref(false);
const error = ref('');
const saved = ref(false);

async function load() {
  busy.value = true;
  error.value = '';
  try {
    schedule.value = await api.getSiteSchedule(props.siteId);
  } catch (cause) {
    error.value = cause instanceof Error ? cause.message : '无法读取定时扫描设置';
  } finally {
    busy.value = false;
  }
}

async function save() {
  if (!schedule.value || busy.value) return;
  busy.value = true;
  error.value = '';
  saved.value = false;
  try {
    const { enabled, interval_seconds } = schedule.value;
    schedule.value = await api.saveSiteSchedule(props.siteId, { enabled, interval_seconds });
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
        <strong>定时扫描</strong>
        <p class="muted">按设定间隔增量扫描，扫描页数受全局上限限制。</p>
      </div>
      <NSwitch
        v-if="schedule"
        v-model:value="schedule.enabled"
        aria-label="定时扫描"
        :disabled="busy"
        @update:value="saved = false"
      />
    </div>
    <NForm v-if="schedule" class="compact-form attendance-form" @submit.prevent="save">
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
              saved = false;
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
      <NSpace align="center">
        <NButton secondary type="primary" attr-type="submit" :loading="busy">保存扫描设置</NButton>
        <span v-if="saved" role="status">扫描设置已保存</span>
      </NSpace>
    </NForm>
    <p v-else-if="busy" class="muted">正在读取扫描设置…</p>
    <NAlert v-if="error" type="error" :bordered="false" class="text-break">
      {{ error }}
      <NButton v-if="!schedule" size="small" @click="load">重试</NButton>
    </NAlert>
  </section>
</template>
