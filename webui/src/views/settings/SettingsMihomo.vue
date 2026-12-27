<script setup lang="ts">
import { ExternalLink, Plus, RefreshCw, Settings2 } from '@lucide/vue';
import { computed, onMounted, ref } from 'vue';
import {
  NAlert,
  NButton,
  NCard,
  NEmpty,
  NForm,
  NFormItem,
  NIcon,
  NInput,
  NList,
  NListItem,
  NModal,
  NRadio,
  NRadioGroup,
  NSelect,
  NSpace,
  NSpin,
  NTag,
  NTooltip,
} from 'naive-ui';
import { api } from '../../api';
import type { MihomoAction, MihomoDetail, MihomoInstances, MihomoSubscription } from '../../types';
import { isWailsDesktop, openExternalURL } from '../../utils/runtime';
import MihomoInstanceModal from './MihomoInstanceModal.vue';
import MihomoPreviewModal from './MihomoPreviewModal.vue';

const emit = defineEmits<{ message: [value: string, type?: 'success' | 'info'] }>();
const registry = ref<MihomoInstances>();
const selected = ref('');
const detail = ref<MihomoDetail>();
const instance = computed(
  () => detail.value?.instance ?? registry.value?.instances.find((v) => v.id === selected.value),
);
const loading = ref(false);
const busy = ref(false);
const disabled = computed(() => loading.value || busy.value);
const error = ref('');
const managing = ref<'create' | 'edit'>();
const plan = ref<{ action: MihomoAction; name?: string }>();
const subscription = ref<MihomoSubscription>();
const editing = ref(false);
const formError = ref('');
const statuses = {
  unverified: '未验证',
  pending_reload: '已保存，待手动重载',
  running: '运行中',
  source_error: '订阅源异常',
  uncertain: '重载结果不确定',
  rollback_failed: '回滚失败',
  external_change: '配置已被外部修改',
  unreadable: '文件不可读',
};
const connections = {
  disconnected: '未连接',
  connected: '已连接',
  auth_required: '待授权',
  configure_controller: '需要控制端口',
  unavailable: '控制器不可用',
};
const connected = computed(() => detail.value?.controller.status === 'connected' && !detail.value.controller_error);
const external = computed(() => instance.value?.state === 'external_change');
const blocked = computed(
  () =>
    !!instance.value?.controller &&
    !!instance.value.config_path &&
    (!connected.value || !instance.value.reload_path.trim()),
);
const writable = computed(
  () =>
    !!detail.value &&
    !!instance.value?.managed &&
    !instance.value.frozen &&
    !external.value &&
    !detail.value.config_error &&
    !blocked.value,
);
const recoverable = computed(
  () =>
    instance.value?.frozen || ['unverified', 'source_error', 'pending_reload'].includes(instance.value?.state ?? ''),
);
const connectionNotice = computed(() => {
  const current = detail.value;
  if (!current || !current.instance.controller) return '';
  if (current.controller_error) return current.controller_error;
  if (current.controller.status === 'auth_required') return '请在管理实例中确认控制器地址并授权密钥。';
  if (current.controller.status === 'configure_controller') return '7890 是代理端口，请指定控制端口。';
  if (!connected.value) return '无法连接控制器，请检查主机和控制端口。';
  return blocked.value ? '请在管理实例中填写对端重载路径。' : '';
});
const showState = computed(() => {
  const v = instance.value;
  return v && !external.value && (v.frozen || (v.managed && v.state !== 'running' && !detail.value?.config_error));
});
const noticeType = computed(() => {
  if (error.value || detail.value?.config_error || instance.value?.frozen) return 'error';
  if (external.value || connectionNotice.value || instance.value?.state === 'source_error') return 'warning';
  return 'info';
});

async function load(id = selected.value) {
  loading.value = true;
  error.value = '';
  if (id !== selected.value) detail.value = undefined;
  try {
    const list = await api.listMihomoInstances();
    registry.value = list;
    selected.value = list.instances.find((v) => v.id === id)?.id ?? list.instances[0]?.id ?? '';
    detail.value = selected.value ? await api.getMihomoInstance(selected.value) : undefined;
  } catch (cause) {
    detail.value = undefined;
    error.value = cause instanceof Error ? cause.message : '读取实例失败';
  } finally {
    loading.value = false;
  }
}

async function closeManagement(refresh: boolean, action?: MihomoAction) {
  const id = selected.value;
  managing.value = undefined;
  if (refresh) await load(id);
  if (action && selected.value === id && instance.value) preview(action);
}

function saved(id: string, message: string) {
  managing.value = undefined;
  emit('message', message, 'success');
  void load(id);
}

function preview(action: MihomoAction, name?: string) {
  plan.value = { action, name };
}

async function applied(failure: string) {
  plan.value = undefined;
  await load();
  if (failure) error.value = failure;
  else emit('message', '配置操作已完成', 'success');
}

function openSubscription(name?: string) {
  formError.value = '';
  editing.value = !!name;
  subscription.value = { name: name ?? '', kind: 'monthly', url: '' };
}

async function change(action: () => Promise<unknown>, message: string) {
  if (disabled.value) return;
  busy.value = true;
  formError.value = error.value = '';
  let failure = '';
  try {
    await action();
    subscription.value = undefined;
    emit('message', message, 'success');
  } catch (cause) {
    failure = cause instanceof Error ? cause.message : '操作失败';
  } finally {
    // 重载失败也可能已写入或进入冻结，必须重新读取状态后才能继续。
    await load();
    busy.value = false;
  }
  if (!failure) return;
  if (subscription.value && writable.value && instance.value?.state !== 'source_error') formError.value = failure;
  else {
    subscription.value = undefined;
    error.value = failure;
  }
}

function submit() {
  const input = subscription.value;
  if (!input || !writable.value) return;
  const url = input.url.trim();
  if (editing.value) {
    if (!url) {
      subscription.value = undefined;
      emit('message', '已保留原订阅地址', 'info');
      return;
    }
    void change(() => api.updateMihomoProvider(selected.value, input.name, url), '订阅地址已保存');
  } else if (url && input.name.trim()) {
    void change(() => api.createMihomoProvider(selected.value, { ...input, url }), '订阅已添加');
  }
}

function providerStatus(p: MihomoDetail['providers'][number]) {
  if (p.live) return p.nodes ? '有可用节点' : '零节点';
  if (connected.value) return '未加载';
  return p.has_url ? '已配置地址' : '无运行数据';
}

/** 桌面端通过系统默认浏览器打开外部面板，网页端保留原生新标签跳转。 */
function openPanel(event: MouseEvent) {
  const url = instance.value?.panel;
  if (!url || !isWailsDesktop()) return;
  event.preventDefault();
  void openExternalURL(url).catch((cause) => {
    error.value = cause instanceof Error ? cause.message : '无法打开面板';
  });
}

onMounted(() => load());
</script>

<template>
  <section class="view-stack mihomo">
    <NCard :bordered="false">
      <div class="media-title-row">
        <NSpace align="center">
          <NSelect
            class="instance-select"
            aria-label="切换实例"
            placeholder="暂无实例"
            :value="selected || null"
            :disabled="disabled || !registry?.instances.length"
            :options="registry?.instances.map((v) => ({ value: v.id, label: v.name }))"
            @update:value="load"
          />
          <template v-if="instance && detail">
            <NTag :type="connected ? 'success' : 'default'"
              >{{ connections[detail.controller.status] }} {{ detail.controller.version }}</NTag
            >
            <NTag :type="external || instance.frozen ? 'warning' : instance.managed ? 'info' : 'default'">{{
              instance.frozen ? '写入已冻结' : external ? '外部修改' : instance.managed ? '已接管' : '只读'
            }}</NTag>
          </template>
        </NSpace>
        <NSpace align="center">
          <NButton
            v-if="instance?.panel"
            tag="a"
            secondary
            :href="instance.panel"
            target="_blank"
            rel="noopener noreferrer"
            @click="openPanel"
          >
            <template #icon><NIcon :component="ExternalLink" /></template>打开面板
          </NButton>
          <NTooltip v-else>
            <template #trigger>
              <span>
                <NButton secondary disabled>
                  <template #icon><NIcon :component="ExternalLink" /></template>打开面板
                </NButton>
              </span>
            </template>
            请先在管理实例中配置浏览器面板地址
          </NTooltip>
          <NButton :disabled="disabled || !instance" @click="managing = 'edit'">
            <template #icon><NIcon :component="Settings2" /></template>管理实例
          </NButton>
          <NButton
            :type="selected ? 'default' : 'primary'"
            :disabled="disabled || !registry"
            @click="managing = 'create'"
          >
            <template #icon><NIcon :component="Plus" /></template>新建实例
          </NButton>
          <NButton aria-label="刷新实例状态" :loading="loading" :disabled="busy" @click="load()">
            <template #icon><NIcon :component="RefreshCw" /></template>
          </NButton>
        </NSpace>
      </div>
    </NCard>
    <NAlert v-if="error && !detail" type="error" class="text-break">{{ error }}</NAlert>
    <NSpin v-if="loading && !detail" />
    <NCard v-else-if="registry && !selected" :bordered="false">
      <NEmpty description="暂无实例。新建实例后可连接控制器或绑定本地启动文件。" />
    </NCard>
    <template v-if="instance && detail">
      <NAlert
        v-if="error || detail.config_error || external || connectionNotice || showState"
        :type="noticeType"
        class="text-break"
      >
        <div class="notices">
          <p v-if="error">{{ error }}</p>
          <p v-if="detail.config_error && detail.config_error !== error">{{ detail.config_error }}</p>
          <div v-if="external">
            配置已被外部修改，已暂停写入。<span v-if="instance.external_changes?.length"
              >变化字段：{{ instance.external_changes.join('、') }}</span
            >
            <NSpace class="actions">
              <NButton
                v-if="!instance.frozen && detail.config_exists && !detail.config_error"
                :disabled="disabled"
                @click="preview('takeover')"
                >重新预览并接管</NButton
              >
              <NButton secondary type="error" :disabled="disabled" @click="preview('exit')"
                >保留外部配置并退出管理</NButton
              >
            </NSpace>
          </div>
          <NSpace v-if="connectionNotice" align="center">
            <span v-if="connectionNotice !== error && connectionNotice !== detail.config_error">{{
              connectionNotice
            }}</span>
            <NButton
              v-if="instance.controller && !connected"
              size="small"
              text
              type="primary"
              :disabled="disabled"
              @click="load()"
              >重试连接</NButton
            >
          </NSpace>
          <div v-if="showState">
            {{ statuses[instance.state] }}
            <template v-if="instance.frozen">。请核实运行状态或回滚，普通写入已暂停。</template>
            <template v-else-if="instance.state === 'source_error'"
              >。配置已保存，请检查订阅源，重试更新节点或回滚。</template
            >
            <NSpace v-if="recoverable && (instance.controller || instance.backup_path)" class="actions">
              <NButton
                v-if="instance.controller"
                size="small"
                :disabled="disabled || blocked || !!detail.config_error"
                @click="change(() => api.recoverMihomo(selected), '已核实运行状态')"
                >{{ instance.frozen ? '重新核实并解冻' : '重载并核实' }}</NButton
              >
              <NButton
                v-if="instance.backup_path"
                size="small"
                type="error"
                secondary
                :disabled="disabled || blocked || !!detail.config_error"
                @click="preview('rollback')"
                >回滚上一版</NButton
              >
              <NButton
                v-if="instance.original_path && !instance.frozen"
                size="small"
                type="error"
                secondary
                :disabled="disabled || !writable"
                @click="preview('restore')"
                >恢复原文件</NButton
              >
            </NSpace>
          </div>
        </div>
      </NAlert>
      <NCard :bordered="false">
        <div class="media-title-row">
          <h2>订阅列表 · {{ detail.providers.length }}</h2>
          <NButton
            v-if="instance.managed && !external"
            type="primary"
            :disabled="disabled || !writable"
            @click="openSubscription()"
          >
            <template #icon><NIcon :component="Plus" /></template>添加订阅
          </NButton>
          <NButton
            v-else-if="!instance.managed && !instance.frozen && instance.config_path && !detail.config_error"
            type="primary"
            :disabled="disabled"
            @click="preview(detail.config_exists ? 'takeover' : 'initialize')"
            >{{ detail.config_exists ? '使用模板接管' : '初始化配置' }}</NButton
          >
        </div>
        <p v-if="instance.config_path" class="muted text-break actions">
          {{ instance.config_path }}{{ !detail.config_exists && !detail.config_error ? ' · 启动文件不存在' : '' }}
        </p>
        <p v-else-if="instance.hint" class="muted text-break actions">
          {{ instance.hint }}，再绑定本地路径和对端重载路径。
        </p>
        <NList v-if="detail.providers.length">
          <NListItem v-for="provider in detail.providers" :key="provider.name">
            <div class="provider">
              <div class="text-break">
                <strong>{{ provider.name }}</strong>
                <div class="muted">
                  {{
                    provider.kind === 'quota'
                      ? '定量'
                      : provider.kind === 'monthly'
                        ? '按月'
                        : provider.type || '待识别'
                  }}
                  · {{ provider.live ? provider.nodes : '—' }} 个节点
                </div>
              </div>
              <div class="muted">
                更新时间 {{ provider.updated_at ? new Date(provider.updated_at).toLocaleString() : '—' }}
              </div>
              <NTag
                size="small"
                :bordered="false"
                :type="provider.live ? (provider.nodes ? 'success' : 'warning') : connected ? 'warning' : 'default'"
                >{{ providerStatus(provider) }}</NTag
              >
              <NSpace v-if="instance.managed" size="small">
                <NButton
                  size="small"
                  :disabled="disabled || !writable || !connected"
                  @click="change(() => api.refreshMihomoProvider(selected, provider.name), '节点已更新')"
                  >更新节点</NButton
                >
                <NButton size="small" :disabled="disabled || !writable" @click="openSubscription(provider.name)"
                  >改地址</NButton
                >
                <NButton
                  size="small"
                  type="error"
                  secondary
                  :disabled="disabled || !writable"
                  @click="preview('delete', provider.name)"
                  >删除</NButton
                >
              </NSpace>
            </div>
          </NListItem>
        </NList>
        <NEmpty
          v-else
          class="empty"
          :description="
            detail.config_error || (!detail.config_exists && !connected && instance.controller)
              ? '暂时无法读取订阅'
              : '暂无订阅'
          "
        />
      </NCard>
    </template>
    <MihomoInstanceModal
      v-if="managing && registry"
      :instance="managing === 'edit' ? instance : undefined"
      :default-path="registry.default_config_path"
      :writable="writable && !disabled"
      @close="closeManagement"
      @saved="saved"
    />
    <MihomoPreviewModal
      v-if="plan && instance"
      :instance="instance"
      :action="plan.action"
      :blocked="blocked"
      :name="plan.name"
      @close="plan = undefined"
      @applied="applied"
    />
    <NModal
      v-if="subscription"
      show
      preset="card"
      class="download-modal"
      :title="editing ? '修改订阅地址' : '添加订阅'"
      :mask-closable="false"
      :closable="!busy"
      :close-on-esc="!busy"
      @update:show="subscription = undefined"
    >
      <NForm class="settings-form" :show-feedback="false" :disabled="busy" @submit.prevent="submit">
        <NFormItem label="名称" required
          ><NInput v-model:value="subscription.name" :disabled="busy || editing" placeholder="订阅名称"
        /></NFormItem>
        <NFormItem v-if="!editing" label="计费类型">
          <NRadioGroup v-model:value="subscription.kind"
            ><NRadio value="monthly">按月</NRadio><NRadio value="quota">定量</NRadio></NRadioGroup
          >
        </NFormItem>
        <NFormItem label="订阅 URL" :required="!editing">
          <NInput
            v-model:value="subscription.url"
            :type="editing ? 'password' : 'text'"
            autocomplete="off"
            show-password-on="click"
            @update:value="formError = ''"
            :placeholder="editing ? '原地址已隐藏，留空保留' : 'https://example.com/subscription'"
          />
        </NFormItem>
        <NAlert v-if="formError" type="error">{{ formError }}</NAlert>
        <NSpace justify="end">
          <NButton :disabled="busy" @click="subscription = undefined">取消</NButton>
          <NButton
            type="primary"
            attr-type="submit"
            :loading="busy"
            :disabled="!editing && (!subscription.url.trim() || !subscription.name.trim())"
            >保存订阅</NButton
          >
        </NSpace>
      </NForm>
    </NModal>
  </section>
</template>

<style scoped>
.mihomo {
  grid-template-columns: minmax(0, 1fr);
}
.instance-select {
  width: min(240px, calc(100vw - 112px));
}
.notices {
  display: grid;
  gap: 8px;
}
.provider {
  display: grid;
  grid-template-columns: minmax(0, 1fr) auto auto auto;
  gap: 16px;
  align-items: center;
}
.actions,
.empty {
  margin-top: 12px;
}
@media (max-width: 900px) {
  .provider {
    grid-template-columns: minmax(0, 1fr) auto;
  }
}
@media (max-width: 720px) {
  .provider {
    grid-template-columns: minmax(0, 1fr);
    justify-items: start;
    gap: 8px;
  }
}
</style>
