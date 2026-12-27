<script setup lang="ts">
import { computed, onBeforeUnmount, onMounted, ref } from 'vue';
import { NAlert, NButton, NCheckbox, NInput, NModal, NRadio, NRadioGroup, NSelect, NSpace, NSpin } from 'naive-ui';
import { api } from '../../api';
import type { MihomoAction, MihomoInstance, MihomoKind, MihomoPlan, MihomoPreview } from '../../types';

const props = defineProps<{ instance: MihomoInstance; action: MihomoAction; name?: string; blocked: boolean }>();
const emit = defineEmits<{ close: []; applied: [error: string] }>();
const titles = {
  initialize: '初始化配置',
  takeover: '使用模板接管',
  template: '更新模板',
  delete: '删除订阅',
  restore: '恢复接管前原文件',
  rollback: '回滚上一版',
  exit: '退出管理',
};
const reasons = {
  static_proxies: '已有静态节点',
  needs_kind: '缺少计费类型',
  header: '定制请求头',
  override: '定制覆盖选项',
  custom_options: '定制选项',
  shared_path: '共用缓存路径',
  sample_subscription: '模板样例',
  unsupported_provider: '不支持迁移的来源或地址',
};
const usesTemplate = ['initialize', 'takeover', 'template'].includes(props.action);
const confirmations: Partial<Record<MihomoAction, string>> = {
  delete: '确认删除',
  restore: '确认恢复原文件',
  rollback: '确认回滚',
  exit: '确认退出管理',
};
const source = ref<MihomoPlan['source']>('builtin');
const custom = ref('');
const fileInput = ref<HTMLInputElement>();
const preview = ref<MihomoPreview>();
const error = ref('');
const busy = ref(false);
const keepStatic = ref(false);
const kinds = ref(new Map<string, MihomoKind>());
const decisions = ref(new Map<string, 'reset' | 'discard'>());
const issues = computed(() => preview.value?.issues ?? []);
const migrations = computed(() => {
  const grouped = new Map<string, (keyof typeof reasons)[]>();
  for (const issue of issues.value) {
    if (issue.reason === 'static_proxies') continue;
    const keys = grouped.get(issue.name) ?? [];
    keys.push(issue.reason);
    grouped.set(issue.name, keys);
  }
  return [...grouped].map(([name, keys]) => ({
    name,
    label: keys.map((k) => reasons[k]).join('、'),
    needsKind: keys.includes('needs_kind'),
    discardOnly: keys.includes('unsupported_provider') || keys.includes('sample_subscription'),
    needsReset: keys.some((k) => k !== 'needs_kind'),
    type: preview.value?.providers?.find((p) => p.name === name)?.type,
  }));
});
const needsStatic = computed(() => issues.value.some((issue) => issue.reason === 'static_proxies'));
const canPreview = computed(() => {
  if (source.value === 'custom' && !custom.value.trim()) return false;
  if (needsStatic.value && !keepStatic.value) return false;
  return migrations.value.every((item) => {
    const decision = decisions.value.get(item.name);
    if (decision === 'discard') return true;
    if (item.discardOnly || (item.needsReset && decision !== 'reset')) return false;
    return !item.needsKind || kinds.value.has(item.name);
  });
});
const choiceOptions = [
  { label: '按月', value: 'monthly' },
  { label: '定量', value: 'quota' },
];
const migrationOptions = [
  { label: '保留地址并按模板重置定制项', value: 'reset' },
  { label: '舍弃该订阅', value: 'discard' },
];
let disposed = false;

async function invalidate() {
  const token = preview.value?.token;
  if (token) await api.cancelMihomo(props.instance.id, token);
  preview.value = undefined;
}

async function prepare() {
  if (busy.value || !canPreview.value) return;
  busy.value = true;
  error.value = '';
  try {
    await invalidate();
    const plan: MihomoPlan = { action: props.action, name: props.name };
    if (usesTemplate) {
      plan.source = source.value;
      if (source.value === 'custom') plan.custom = custom.value;
    }
    if (props.action === 'takeover') {
      plan.keep_static = keepStatic.value;
      plan.kinds = Object.fromEntries(kinds.value);
      plan.reset = [];
      plan.discard = [];
      for (const [name, decision] of decisions.value) {
        if (decision === 'reset') plan.reset.push(name);
        else plan.discard.push(name);
      }
    }
    preview.value = await api.previewMihomo(props.instance.id, plan);
    if (disposed) await invalidate();
  } catch (cause) {
    error.value = cause instanceof Error ? cause.message : '预览失败';
  } finally {
    busy.value = false;
  }
}

async function back(close: boolean) {
  if (busy.value) return;
  busy.value = true;
  try {
    await invalidate();
    if (close) emit('close');
    else {
      keepStatic.value = false;
      kinds.value.clear();
      decisions.value.clear();
      error.value = '';
    }
  } catch {
    error.value = '未能作废预览，请重试取消。';
  } finally {
    busy.value = false;
  }
}

async function confirm() {
  const token = preview.value?.token;
  if (!token || busy.value || (props.blocked && props.action !== 'exit')) return;
  busy.value = true;
  try {
    await api.confirmMihomo(props.instance.id, props.action, token);
    preview.value = undefined;
    emit('applied', '');
  } catch (cause) {
    emit('applied', cause instanceof Error ? cause.message : '确认失败，请重新预览');
  } finally {
    busy.value = false;
  }
}

async function importFile(event: Event) {
  const input = event.target as HTMLInputElement;
  const file = input.files?.[0];
  input.value = '';
  if (!file) return;
  error.value = custom.value = '';
  if (!/\.ya?ml$/i.test(file.name) || file.size > 512 * 1024) {
    error.value = '请选择不超过 512 KiB 的 YAML 文件。';
    return;
  }
  busy.value = true;
  try {
    custom.value = await file.text();
  } catch {
    error.value = '无法读取模板文件';
  } finally {
    busy.value = false;
  }
}

onMounted(() => {
  if (!usesTemplate) void prepare();
});
onBeforeUnmount(() => {
  disposed = true;
  if (preview.value?.token) void invalidate().catch(() => {});
});
</script>

<template>
  <NModal
    show
    preset="card"
    class="download-modal"
    :title="titles[action] + '预览'"
    :closable="!busy"
    :mask-closable="false"
    :close-on-esc="!busy"
    @update:show="back(true)"
  >
    <NSpace vertical :size="14" class="text-break">
      <strong>{{ instance.name }} · {{ instance.config_path }}</strong>
      <NAlert v-if="blocked && action !== 'exit'" type="warning">
        当前仅可预览。请先连接控制器并填写对端重载路径，或清空控制器地址后按本地文件模式管理。
      </NAlert>
      <NAlert v-if="action === 'exit'" type="warning"
        >保留当前启动文件及外部修改，解除管理绑定。退出后无法通过此实例恢复原文件。</NAlert
      >
      <NAlert v-else-if="action === 'delete'" type="warning">将删除订阅「{{ name }}」，并重新生成分组。</NAlert>
      <NAlert v-else-if="action === 'restore' || action === 'rollback'" type="warning">
        {{
          action === 'restore'
            ? '用接管前的原文件覆盖当前配置并退出管理。'
            : '用上一版备份覆盖当前配置和订阅，恢复该版本的管理状态。'
        }}
      </NAlert>
      <template v-if="usesTemplate && !preview">
        <NRadioGroup v-model:value="source" :disabled="busy">
          <NSpace>
            <NRadio value="builtin">内置模板</NRadio>
            <NRadio value="github">GitHub 发布版</NRadio>
            <NRadio value="custom">自定义模板</NRadio>
          </NSpace>
        </NRadioGroup>
        <template v-if="source === 'custom'">
          <input
            ref="fileInput"
            hidden
            type="file"
            accept=".yaml,.yml"
            aria-label="导入 YAML 文件"
            :disabled="busy"
            @change="importFile"
          />
          <NButton secondary :disabled="busy" @click="fileInput?.click()">导入 YAML 文件</NButton>
          <NInput
            v-model:value="custom"
            type="textarea"
            :rows="7"
            :disabled="busy"
            placeholder="粘贴 YAML 模板，需含按月和定量两个 HTTP 样例"
          />
        </template>
        <p class="muted">模板将生成代理组、分流规则和 DNS。</p>
      </template>
      <NSpin v-if="busy && !preview" size="small" />
      <template v-if="preview">
        <div v-if="usesTemplate" class="muted">
          模板摘要 · {{ preview.template_sha256.slice(0, 12) }}
          <template v-if="!issues.length"> · {{ preview.groups }} 个分组 · {{ preview.rules }} 条规则</template>
        </div>
        <div v-if="preview.preserved?.length"><strong>保留项</strong> {{ preview.preserved.join('、') }}</div>
        <div v-if="preview.replaced?.length"><strong>替换项</strong> {{ preview.replaced.join('、') }}</div>
        <div v-if="preview.changed?.length"><strong>变化字段</strong> {{ preview.changed.join('、') }}</div>
        <div v-if="preview.providers">
          <strong>{{ issues.length ? '当前订阅' : '应用后订阅' }}</strong>
          {{ preview.providers.map((p) => p.name).join('、') || '无' }}
        </div>
        <div v-if="preview.reset?.length">按模板重置 {{ preview.reset.join('、') }}</div>
        <NAlert v-if="preview.discarded?.length" type="warning">将舍弃 {{ preview.discarded.join('、') }}</NAlert>
        <NAlert v-if="preview.last_provider" type="warning"
          >这是最后一条订阅。失去全部节点来源的代理组将补入 REJECT，相关连接会被拒绝。</NAlert
        >
        <div v-if="preview.affected_groups?.length">
          <strong>受影响分组</strong> {{ preview.affected_groups.join('、') }}
        </div>
        <template v-if="issues.length">
          <NAlert type="warning">请处理不兼容项后重新预览。取消将保留原文件。</NAlert>
          <NCheckbox v-if="needsStatic" v-model:checked="keepStatic" :disabled="busy">保留现有静态节点</NCheckbox>
          <NSpace v-for="item in migrations" :key="item.name" vertical>
            <strong>{{ item.name }} · {{ item.type }} · {{ item.label }}</strong>
            <NSelect
              v-if="item.needsKind && !item.discardOnly && decisions.get(item.name) !== 'discard'"
              :aria-label="item.name + ' 计费类型'"
              :disabled="busy"
              :options="choiceOptions"
              placeholder="补选计费类型"
              :value="kinds.get(item.name) ?? null"
              @update:value="(value) => kinds.set(item.name, value)"
            />
            <NCheckbox
              v-if="item.discardOnly"
              :disabled="busy"
              :checked="decisions.get(item.name) === 'discard'"
              @update:checked="
                (checked) => (checked ? decisions.set(item.name, 'discard') : decisions.delete(item.name))
              "
              >舍弃订阅「{{ item.name }}」</NCheckbox
            >
            <NSelect
              v-else-if="item.needsReset"
              :aria-label="item.name + ' 处理方式'"
              :disabled="busy"
              :value="decisions.get(item.name) ?? null"
              placeholder="选择处理方式"
              :options="migrationOptions"
              @update:value="(value) => decisions.set(item.name, value)"
            />
          </NSpace>
        </template>
      </template>
      <NAlert v-if="error" type="error">{{ error }}</NAlert>
      <NSpace justify="end">
        <NButton :disabled="busy" @click="back(true)">取消</NButton>
        <NButton v-if="usesTemplate && preview" :disabled="busy" @click="back(false)">重选模板</NButton>
        <NButton v-if="!preview?.token" type="primary" :loading="busy" :disabled="!canPreview" @click="prepare">{{
          preview ? '重新预览' : '生成预览'
        }}</NButton>
        <NButton
          v-else
          :type="confirmations[action] ? 'error' : 'primary'"
          :loading="busy"
          :disabled="blocked && action !== 'exit'"
          @click="confirm"
          >{{ confirmations[action] ?? '确认应用' }}</NButton
        >
      </NSpace>
    </NSpace>
  </NModal>
</template>
