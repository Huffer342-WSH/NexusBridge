<script setup lang="ts">
import SiteScanSchedule from './SiteScanSchedule.vue';
import { Clock3, KeyRound, RefreshCw, Save } from '@lucide/vue';
import { computed, ref, watch } from 'vue';
import {
  NAlert,
  NButton,
  NCard,
  NDivider,
  NEmpty,
  NForm,
  NFormItem,
  NIcon,
  NInput,
  NInputNumber,
  NSelect,
  NSpace,
  NSwitch,
  NTag,
  NThing,
  NTimePicker,
  NTooltip,
} from 'naive-ui';
import type { FetchSettings, Site, SiteAttendance, SiteFetchJob, SiteFetchRequest } from '../../types';
import { formatFetchJobStatusLabel, formatFetchStopReasonLabel } from '../../utils/labels';

type CredentialDraft = { user_agent: string; cookie: string };

const props = defineProps<{
  sites: Site[];
  credentials: Record<string, CredentialDraft>;
  attendances: Record<string, SiteAttendance>;
  actions: Record<string, 'fetch' | 'save' | 'attendance' | ''>;
  fetchSettings: FetchSettings;
  savingFetchSettings?: boolean;
  fetchJobs: SiteFetchJob[];
}>();

const emit = defineEmits<{
  updateCredential: [siteID: string, patch: Partial<CredentialDraft>];
  updateAttendance: [siteID: string, patch: Partial<SiteAttendance>];
  save: [site: Site];
  saveAttendance: [siteID: string];
  fetch: [siteID: string, request: SiteFetchRequest];
  saveFetchSettings: [settings: FetchSettings];
}>();

const maxPagesDraft = ref<number | null>(props.fetchSettings.max_pages);
const scanModes = ref<Record<string, 'incremental' | 'pages'>>({});
const scanPages = ref<Record<string, number>>({});
const modeOptions = [
  { label: '增量扫描', value: 'incremental' },
  { label: '固定页数', value: 'pages' },
];

watch(
  () => props.fetchSettings.max_pages,
  (value) => {
    maxPagesDraft.value = value;
  },
);

const jobsBySite = computed(() => {
  const result = new Map<string, SiteFetchJob>();
  for (const job of props.fetchJobs) {
    if (!result.has(job.site_id)) result.set(job.site_id, job);
  }
  return result;
});

function modeFor(siteID: string) {
  return scanModes.value[siteID] ?? 'incremental';
}

function pagesFor(siteID: string) {
  return Math.min(scanPages.value[siteID] ?? props.fetchSettings.max_pages, props.fetchSettings.max_pages);
}

function fetchRequest(siteID: string): SiteFetchRequest {
  const mode = modeFor(siteID);
  return mode === 'pages' ? { mode, pages: pagesFor(siteID) } : { mode };
}

function statusType(status: string) {
  if (status === 'completed') return 'success';
  if (status === 'failed') return 'error';
  if (status === 'completed_with_errors') return 'warning';
  return 'info';
}

function browserTimeZone() {
  try {
    return Intl.DateTimeFormat().resolvedOptions().timeZone || 'UTC';
  } catch {
    return 'UTC';
  }
}

function formatTime(value?: string) {
  if (!value) return '—';
  const date = new Date(value);
  return Number.isNaN(date.getTime()) ? value : date.toLocaleString();
}
</script>

<template>
  <section class="view-stack">
    <NCard title="全局抓取设置" :bordered="false">
      <NForm
        class="scan-controls"
        :show-feedback="false"
        @submit.prevent="maxPagesDraft !== null && emit('saveFetchSettings', { max_pages: maxPagesDraft })"
      >
        <NFormItem label="最大扫描页数">
          <NInputNumber
            v-model:value="maxPagesDraft"
            :min="1"
            :max="100"
            :precision="0"
            :disabled="savingFetchSettings"
          />
        </NFormItem>
        <NButton type="primary" attr-type="submit" :loading="savingFetchSettings" :disabled="maxPagesDraft === null"
          >保存</NButton
        >
      </NForm>
      <p class="muted scan-note">扫描只更新媒体目录和种子文件，下载需手动确认。</p>
    </NCard>

    <NSpace v-if="sites.length" vertical :size="12">
      <NCard v-for="site in sites" :key="site.id" :bordered="false" class="settings-site-card">
        <NThing :title="site.name">
          <template #avatar>
            <NIcon :component="KeyRound" size="20" />
          </template>
          <template #header-extra>
            <NTag :type="site.has_cookie ? 'success' : 'warning'" size="small" round>
              {{ site.has_cookie ? '已保存 Cookie' : '未配置 Cookie' }}
            </NTag>
          </template>
          <p class="muted text-break">{{ site.base_url }}</p>
        </NThing>

        <NForm class="settings-form" :show-feedback="false" @submit.prevent="emit('save', site)">
          <NFormItem label="用户代理（User-Agent）">
            <NInput
              :value="credentials[site.id]?.user_agent ?? ''"
              @update:value="(value) => emit('updateCredential', site.id, { user_agent: value })"
            />
          </NFormItem>
          <NFormItem label="Cookie">
            <NInput
              :value="credentials[site.id]?.cookie ?? ''"
              type="textarea"
              :autosize="{ minRows: 3, maxRows: 5 }"
              :placeholder="site.has_cookie ? '已保存 Cookie，留空保留原值' : 'name=value; name2=value2'"
              @update:value="(value) => emit('updateCredential', site.id, { cookie: value })"
            />
          </NFormItem>
          <NButton
            secondary
            type="primary"
            attr-type="submit"
            :loading="actions[site.id] === 'save'"
            :disabled="!!actions[site.id]"
          >
            <template #icon>
              <NIcon :component="Save" />
            </template>
            保存凭据
          </NButton>
        </NForm>
        <NDivider />
        <section class="settings-form">
          <strong>手动扫描</strong>
          <NForm
            class="scan-controls"
            :show-feedback="false"
            @submit.prevent="site.has_cookie && !actions[site.id] && emit('fetch', site.id, fetchRequest(site.id))"
          >
            <NFormItem label="扫描模式">
              <NSelect
                :value="modeFor(site.id)"
                :options="modeOptions"
                style="width: 140px"
                @update:value="(value) => (scanModes[site.id] = value)"
              />
            </NFormItem>
            <NFormItem v-if="modeFor(site.id) === 'pages'" label="页数">
              <NInputNumber
                :value="pagesFor(site.id)"
                :min="1"
                :precision="0"
                :max="fetchSettings.max_pages"
                @update:value="(value) => (scanPages[site.id] = value ?? 1)"
              />
            </NFormItem>
            <NTooltip :disabled="site.has_cookie">
              <template #trigger>
                <span
                  :tabindex="site.has_cookie ? undefined : 0"
                  :aria-label="site.has_cookie ? undefined : '请先保存 Cookie'"
                >
                  <NButton
                    secondary
                    type="primary"
                    attr-type="submit"
                    :disabled="!site.has_cookie || !!actions[site.id]"
                    :loading="actions[site.id] === 'fetch'"
                  >
                    <template #icon><NIcon :component="RefreshCw" /></template>
                    开始扫描
                  </NButton>
                </span>
              </template>
              请先保存 Cookie
            </NTooltip>
          </NForm>
          <NAlert v-if="jobsBySite.get(site.id)" :type="statusType(jobsBySite.get(site.id)!.status)" :bordered="false">
            <NSpace vertical size="small">
              <span
                ><NTag size="small" :type="statusType(jobsBySite.get(site.id)!.status)">{{
                  formatFetchJobStatusLabel(jobsBySite.get(site.id)!.status)
                }}</NTag>
                第 {{ jobsBySite.get(site.id)!.current_page || 0 }} 页 / 已完成
                {{ jobsBySite.get(site.id)!.pages_fetched }} 页</span
              >
              <span
                >抓取 {{ jobsBySite.get(site.id)!.fetched }} · 新增 {{ jobsBySite.get(site.id)!.inserted }} · 更新
                {{ jobsBySite.get(site.id)!.changed }}</span
              >
              <span v-if="jobsBySite.get(site.id)!.stop_reason"
                >停止原因：{{ formatFetchStopReasonLabel(jobsBySite.get(site.id)!.stop_reason) }}</span
              >
              <span v-if="jobsBySite.get(site.id)!.error" class="text-break">{{ jobsBySite.get(site.id)!.error }}</span>
            </NSpace>
          </NAlert>
        </section>

        <NDivider />
        <SiteScanSchedule :site-id="site.id" />
        <NDivider v-if="attendances[site.id]" />
        <NForm
          v-if="attendances[site.id]"
          class="settings-form"
          :show-feedback="false"
          @submit.prevent="emit('saveAttendance', site.id)"
        >
          <div class="attendance-heading">
            <div>
              <strong>自动签到</strong>
              <p class="muted">开关和时间保存后生效，每天使用已保存的 Cookie 签到。</p>
            </div>
            <NSwitch
              aria-label="自动签到"
              :disabled="!!actions[site.id]"
              :value="attendances[site.id].enabled"
              @update:value="(value) => emit('updateAttendance', site.id, { enabled: value })"
            />
          </div>
          <NFormItem label="每日签到时间">
            <NTimePicker
              :disabled="!attendances[site.id].enabled || !!actions[site.id]"
              :formatted-value="attendances[site.id].time_of_day"
              format="HH:mm"
              value-format="HH:mm"
              :clearable="false"
              @update:formatted-value="(value) => emit('updateAttendance', site.id, { time_of_day: value ?? '09:00' })"
            />
          </NFormItem>
          <NFormItem label="时区">
            <NSpace align="center">
              <NTag size="small">{{ attendances[site.id].timezone }}</NTag>
              <NButton
                size="tiny"
                secondary
                :disabled="!attendances[site.id].enabled || !!actions[site.id]"
                attr-type="button"
                @click="emit('updateAttendance', site.id, { timezone: browserTimeZone() })"
              >
                使用当前浏览器时区
              </NButton>
            </NSpace>
          </NFormItem>
          <div class="attendance-status muted">
            <span>上次：{{ formatTime(attendances[site.id].last_run_at) }}</span>
            <span>下次：{{ formatTime(attendances[site.id].next_run_at) }}</span>
          </div>
          <NAlert v-if="attendances[site.id].last_error" type="warning" :bordered="false" class="text-break">
            {{ attendances[site.id].last_error }}
          </NAlert>
          <NButton
            type="primary"
            secondary
            attr-type="submit"
            :loading="actions[site.id] === 'attendance'"
            :disabled="!!actions[site.id]"
          >
            <template #icon>
              <NIcon :component="Clock3" />
            </template>
            保存签到设置
          </NButton>
        </NForm>
      </NCard>
    </NSpace>
    <NCard v-else :bordered="false">
      <NEmpty description="暂无配置的站点" />
    </NCard>
  </section>
</template>

<style scoped>
.view-stack {
  grid-template-columns: minmax(0, 1fr);
}
.scan-controls {
  display: flex;
  flex-wrap: wrap;
  align-items: flex-end;
  gap: 12px;
}
.scan-controls > span {
  display: inline-flex;
}
.scan-note {
  margin-top: 12px;
}
.attendance-status {
  margin-bottom: 0;
}
</style>
