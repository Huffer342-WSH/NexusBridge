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

const emit = defineEmits<{ message: [value: string] }>();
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
const managing = ref(false);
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

function saved(id: string, message: string) {
  managing.value = false;
  emit('message', message);
  void load(id);
}

function preview(action: MihomoAction, name?: string) {
  managing.value = false;
  plan.value = { action, name };
}

async function applied(failure: string) {
  plan.value = undefined;
  await load();
  if (failure) error.value = failure;
  else emit('message', '配置操作已完成');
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
    emit('message', message);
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
  if (editing.value)
    void change(() => api.updateMihomoProvider(selected.value, input.name, input.url.trim()), '订阅地址已保存');
  else void change(() => api.createMihomoProvider(selected.value, input), '订阅已添加');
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
          <a
            v-if="instance?.panel"
            class="panel-link"
            :href="instance.panel"
            target="_blank"
            rel="noopener noreferrer"
            @click="openPanel"
          >
            <NIcon :component="ExternalLink" :size="18" />
            <span>打开面板</span>
          </a>
          <NTooltip v-else>
            <template #trigger>
              <span>
                <NButton disabled>
                  <template #icon><NIcon :component="ExternalLink" /></template>打开面板
                </NButton>
              </span>
            </template>
            请先在管理实例中配置浏览器面板地址
          </NTooltip>
          <NButton :disabled="disabled || !registry" @click="managing = true">
            <template #icon><NIcon :component="Settings2" /></template>管理实例
          </NButton>
          <NButton aria-label="刷新实例状态" :loading="loading" :disabled="busy" @click="load()">
            <template #icon><NIcon :component="RefreshCw" /></template>
          </NButton>
        </NSpace>
      </div>
    </NCard>
    <NAlert v-if="error" type="error" class="text-break">{{ error }}</NAlert>
    <NSpin v-if="loading && !detail" />
    <NCard v-else-if="registry && !selected" :bordered="false">
      <NEmpty description="尚未连接 Mihomo。输入主机和控制端口测试连接，或绑定本地启动文件。">
        <template #extra><NButton type="primary" @click="managing = true">新建实例</NButton></template>
      </NEmpty>
    </NCard>
    <template v-if="instance && detail">
      <NAlert v-if="detail.config_error" type="error">{{ detail.config_error }}</NAlert>
      <NAlert v-if="external" type="warning" title="配置已被外部修改" class="text-break">
        已暂停写入。变化字段　{{ instance.external_changes?.join('、') }}
        <NSpace class="actions">
          <NButton
            v-if="!instance.frozen && detail.config_exists && !detail.config_error"
            :disabled="disabled"
            @click="preview('takeover')"
            >重新预览并接管</NButton
          >
          <NButton secondary type="error" :disabled="disabled" @click="preview('exit')">保留外部配置并退出管理</NButton>
        </NSpace>
      </NAlert>
      <NAlert v-if="!connected || blocked" :type="instance.controller ? 'warning' : 'info'">
        <template v-if="detail.controller_error">{{ detail.controller_error }}。运行统计暂不可用。 </template>
        <template v-else-if="detail.controller.status === 'auth_required'"
          >请在管理实例中确认控制器地址并授权密钥。</template
        >
        <template v-else-if="detail.controller.status === 'configure_controller'"
          >7890 是代理端口，请指定控制端口。</template
        >
        <template v-else-if="!instance.controller">仅管理本地文件。可在管理实例中输入主机和控制端口测试连接。</template>
        <template v-else>请先在管理实例中填写对端重载路径。</template>
        <NButton
          v-if="instance.controller && !connected"
          size="small"
          text
          type="primary"
          :disabled="disabled"
          @click="load()"
          >重试连接</NButton
        >
      </NAlert>
      <NAlert v-if="instance.hint" type="info"
        >{{ instance.hint }}，再绑定 NexusBridge 可写的本地路径和对端重载路径。</NAlert
      >
      <NAlert
        v-if="(instance.managed || instance.frozen) && !external"
        :type="instance.frozen ? 'error' : instance.state === 'source_error' ? 'warning' : 'info'"
      >
        {{ statuses[instance.state] }}{{ !connected && instance.state === 'running' ? '（上次核实）' : '' }}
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
        <p v-if="instance.config_path" class="muted text-break">
          {{ instance.config_path }}{{ !detail.config_exists && !detail.config_error ? ' · 启动文件不存在' : '' }}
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
                更新时间　{{ provider.updated_at ? new Date(provider.updated_at).toLocaleString() : '—' }}
              </div>
              <NTag size="small" :type="provider.live && !provider.nodes ? 'warning' : 'default'">{{
                providerStatus(provider)
              }}</NTag>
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
      :instance="instance"
      :default-path="registry.default_config_path"
      :writable="writable"
      @close="managing = false"
      @saved="saved"
      @preview="preview"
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
      <NForm :disabled="busy" @submit.prevent="submit">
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
            type="password"
            autocomplete="new-password"
            show-password-on="click"
            :placeholder="editing ? '原地址已隐藏，留空保留' : 'https://example.com/subscription'"
          />
        </NFormItem>
        <NAlert v-if="formError" type="error">{{ formError }}</NAlert>
        <NSpace class="actions" justify="end">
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
.panel-link {
  display: inline-flex;
  align-items: center;
  gap: 6px;
  height: 34px;
  padding: 0 14px;
  border: 1px solid #e0e0e6;
  border-radius: 6px;
  color: rgb(51 54 57);
  font-size: 14px;
  text-decoration: none;
  box-sizing: border-box;
  transition:
    color 0.2s ease,
    border-color 0.2s ease;
}
.panel-link:hover,
.panel-link:focus-visible {
  color: #1d4ed8;
  border-color: #1d4ed8;
  outline: none;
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
