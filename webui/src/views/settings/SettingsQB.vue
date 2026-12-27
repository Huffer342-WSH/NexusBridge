<script setup lang="ts">
import { RefreshCw, Save } from '@lucide/vue';
import {
  NButton,
  NCard,
  NForm,
  NFormItem,
  NGi,
  NGrid,
  NIcon,
  NInput,
  NInputNumber,
  NSelect,
  NSpace,
  NSwitch,
  NTag,
} from 'naive-ui';
import { QB_POLLING_LIMITS } from '../../config/qbittorrent';
import type { QBittorrentConfig } from '../../types';

defineProps<{
  config: QBittorrentConfig;
  tagsText: string;
  connected: boolean | null;
  polling: boolean;
  syncing?: boolean;
  saving?: boolean;
}>();

const emit = defineEmits<{
  update: [patch: Partial<QBittorrentConfig>];
  updateTags: [value: string];
  save: [];
  sync: [];
}>();

const authModeOptions = [
  { label: '账号密码 / User ID', value: 'uid' },
  { label: 'API Key', value: 'api_key' },
];
</script>

<template>
  <section class="view-stack">
    <NCard title="连接与认证" :bordered="false">
      <template #header-extra>
        <NTag :type="polling ? 'info' : connected === true ? 'success' : connected === false ? 'error' : 'default'">
          {{ polling ? '同步中' : connected === true ? '已连接' : connected === false ? '未连接' : '未检测' }}
        </NTag>
      </template>
      <NForm :disabled="saving" class="settings-form" :show-feedback="false" @submit.prevent="emit('save')">
        <NFormItem label="认证方式">
          <NSelect
            :value="config.auth_mode"
            :options="authModeOptions"
            @update:value="(value) => emit('update', { auth_mode: value })"
          />
        </NFormItem>
        <NFormItem label="WebUI 地址">
          <NInput
            :value="config.url"
            placeholder="http://127.0.0.1:8080"
            @update:value="(value) => emit('update', { url: value })"
          />
        </NFormItem>
        <NFormItem v-if="config.auth_mode === 'api_key'" label="API Key">
          <NInput
            :value="config.api_key"
            type="password"
            show-password-on="click"
            autocomplete="off"
            placeholder="留空则保持原值"
            @update:value="(value) => emit('update', { api_key: value })"
          />
        </NFormItem>
        <NGrid v-if="config.auth_mode === 'uid'" cols="1 640:2" :x-gap="12" :y-gap="12">
          <NGi>
            <NFormItem label="User ID">
              <NInput
                :value="config.user_id"
                placeholder="部分面板或 NAS 网关需要，按需填写"
                autocomplete="off"
                @update:value="(value) => emit('update', { user_id: value })"
              />
            </NFormItem>
          </NGi>
          <NGi>
            <NFormItem label="用户名">
              <NInput
                :value="config.username"
                placeholder="标准 qBittorrent 登录用户名"
                autocomplete="username"
                @update:value="(value) => emit('update', { username: value })"
              />
            </NFormItem>
          </NGi>
        </NGrid>
        <NFormItem v-if="config.auth_mode === 'uid'" label="密码">
          <NInput
            :value="config.password"
            type="password"
            show-password-on="click"
            autocomplete="new-password"
            placeholder="留空则保持原值"
            @update:value="(value) => emit('update', { password: value })"
          />
        </NFormItem>
        <NGrid cols="1 640:2" :x-gap="12" :y-gap="12">
          <NGi>
            <NFormItem label="默认分类">
              <NInput :value="config.category" @update:value="(value) => emit('update', { category: value })" />
            </NFormItem>
          </NGi>
          <NGi>
            <NFormItem label="默认标签">
              <NInput
                :value="tagsText"
                placeholder="多个标签用英文逗号分隔"
                @update:value="emit('updateTags', $event)"
              />
            </NFormItem>
          </NGi>
        </NGrid>
        <NCard size="small" title="状态自动刷新" class="qb-poll-settings">
          <div class="settings-form">
            <NFormItem label="启用 qB 增量刷新">
              <NSwitch :value="config.auto_sync" @update:value="emit('update', { auto_sync: $event })" />
            </NFormItem>
            <NGrid cols="1 640:3" :x-gap="12" :y-gap="12">
              <NGi>
                <NFormItem label="前台间隔（秒）">
                  <NInputNumber
                    :value="config.sync_interval_seconds"
                    :disabled="saving || !config.auto_sync"
                    :min="QB_POLLING_LIMITS.syncIntervalSeconds.min"
                    :max="QB_POLLING_LIMITS.syncIntervalSeconds.max"
                    @update:value="
                      emit('update', { sync_interval_seconds: $event ?? QB_POLLING_LIMITS.syncIntervalSeconds.default })
                    "
                  />
                </NFormItem>
              </NGi>
              <NGi>
                <NFormItem label="后台间隔（秒）">
                  <NInputNumber
                    :value="config.inactive_sync_interval_seconds"
                    :disabled="saving || !config.auto_sync"
                    :min="QB_POLLING_LIMITS.inactiveSyncIntervalSeconds.min"
                    :max="QB_POLLING_LIMITS.inactiveSyncIntervalSeconds.max"
                    @update:value="
                      emit('update', {
                        inactive_sync_interval_seconds: $event ?? QB_POLLING_LIMITS.inactiveSyncIntervalSeconds.default,
                      })
                    "
                  />
                </NFormItem>
              </NGi>
              <NGi>
                <NFormItem label="断连重试（秒）">
                  <NInputNumber
                    :value="config.disconnected_sync_interval_seconds"
                    :disabled="saving || !config.auto_sync"
                    :min="QB_POLLING_LIMITS.disconnectedSyncIntervalSeconds.min"
                    :max="QB_POLLING_LIMITS.disconnectedSyncIntervalSeconds.max"
                    @update:value="
                      emit('update', {
                        disconnected_sync_interval_seconds:
                          $event ?? QB_POLLING_LIMITS.disconnectedSyncIntervalSeconds.default,
                      })
                    "
                  />
                </NFormItem>
              </NGi>
            </NGrid>
          </div>
        </NCard>
        <NSpace>
          <NButton type="primary" attr-type="submit" :loading="saving">
            <template #icon>
              <NIcon :component="Save" />
            </template>
            保存设置
          </NButton>
          <NButton secondary :loading="syncing" @click="emit('sync')">
            <template #icon>
              <NIcon :component="RefreshCw" />
            </template>
            立即同步
          </NButton>
        </NSpace>
      </NForm>
    </NCard>
  </section>
</template>
