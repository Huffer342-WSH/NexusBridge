<script setup lang="ts">
import { FolderOpen, Plus, RefreshCw } from '@lucide/vue';
import { computed, onMounted, ref } from 'vue';
import {
  NAlert,
  NButton,
  NCard,
  NCheckbox,
  NForm,
  NFormItem,
  NIcon,
  NInput,
  NList,
  NListItem,
  NModal,
  NRadio,
  NRadioGroup,
  NSpace,
  NTag,
} from 'naive-ui';
import { api } from '../../api';
import type { MihomoProviderCreateRequest, MihomoSettings } from '../../types';

const emit = defineEmits<{
  message: [value: string];
}>();

const settings = ref<MihomoSettings | null>(null);
const configDir = ref('');
const providerName = ref('');
const providerURL = ref('');
const kind = ref<MihomoProviderCreateRequest['kind']>('monthly');
const source = ref<MihomoProviderCreateRequest['template_source']>('builtin');
const applyTemplate = ref(false);
const confirmTemplate = ref(false);
const loading = ref(false);
const adding = ref(false);
const error = ref('');
const importError = ref('');
const directoryReady = computed(() => !!settings.value && configDir.value.trim() === settings.value.config_dir);
const ready = computed(
  () =>
    directoryReady.value &&
    !loading.value &&
    !adding.value &&
    !!providerName.value.trim() &&
    !!providerURL.value.trim(),
);

/** 应用后端返回的 Mihomo 设置快照。 */
function applySettings(value: MihomoSettings) {
  settings.value = value;
  configDir.value = value.config_dir;
  applyTemplate.value = !value.config_exists;
  importError.value = '';
}

/** 读取已保存或指定目录的 Mihomo 配置。 */
async function loadSettings(directory?: string) {
  loading.value = true;
  error.value = '';
  try {
    applySettings(await api.getMihomo(directory));
  } catch (cause) {
    error.value = cause instanceof Error ? cause.message : '无法读取 Mihomo 配置';
  } finally {
    loading.value = false;
  }
}

/** 验证并保存当前 Mihomo 配置目录。 */
async function selectDirectory(directory = configDir.value) {
  loading.value = true;
  error.value = '';
  try {
    applySettings(await api.saveMihomoDirectory(directory));
    emit('message', 'Mihomo 配置目录已保存');
  } catch (cause) {
    error.value = cause instanceof Error ? cause.message : '无法选择 Mihomo 配置目录';
  } finally {
    loading.value = false;
  }
}

/** 恢复并保存 Mihomo 默认配置目录。 */
async function useDefaultDirectory() {
  const defaultDirectory = settings.value?.default_config_dir;
  if (!defaultDirectory) {
    await loadSettings();
    return;
  }
  configDir.value = defaultDirectory;
  await selectDirectory(defaultDirectory);
}

function submitProvider() {
  if (!ready.value) return;
  if (applyTemplate.value && settings.value?.config_exists) {
    confirmTemplate.value = true;
    return;
  }
  void addProvider();
}

/** 仅向当前 NexusBridge 提交地址，导入完成后立即清空输入。 */
async function addProvider() {
  if (!ready.value || !settings.value) return;
  confirmTemplate.value = false;
  adding.value = true;
  importError.value = '';
  try {
    applySettings(
      await api.addMihomoProvider({
        config_dir: settings.value.config_dir,
        name: providerName.value.trim(),
        url: providerURL.value.trim(),
        kind: kind.value,
        template_source: source.value,
        apply_template: applyTemplate.value,
      }),
    );
    const addedName = providerName.value.trim();
    providerName.value = '';
    providerURL.value = '';
    emit('message', `已导入 ${addedName}，请重载 Mihomo 配置使其生效`);
  } catch (cause) {
    importError.value = cause instanceof Error ? cause.message : '无法导入订阅';
  } finally {
    adding.value = false;
  }
}

onMounted(() => loadSettings());
</script>

<template>
  <section class="view-stack">
    <NCard :bordered="false">
      <div>
        <h2>Mihomo Provider</h2>
        <p class="muted">按月或定量导入代理订阅。保存后需在 Mihomo 中重载配置。</p>
      </div>
    </NCard>

    <NAlert v-if="error" type="error" :show-icon="true">{{ error }}</NAlert>

    <NCard title="配置目录" :bordered="false">
      <NForm :disabled="loading || adding" @submit.prevent="selectDirectory()">
        <NFormItem label="Mihomo 配置目录">
          <NInput v-model:value="configDir" placeholder="~/.config/mihomo" clearable />
        </NFormItem>
        <p v-if="settings" class="muted text-break">配置文件：{{ settings.config_path }}</p>
        <NSpace>
          <NButton type="primary" attr-type="submit" :loading="loading" :disabled="adding">
            <template #icon><NIcon :component="FolderOpen" /></template>
            选择并载入
          </NButton>
          <NButton secondary :disabled="loading || adding" @click="useDefaultDirectory">
            <template #icon><NIcon :component="RefreshCw" /></template>
            使用默认目录
          </NButton>
        </NSpace>
      </NForm>
    </NCard>

    <NAlert v-if="settings && !directoryReady" type="info" :bordered="false">请先载入新目录，再导入订阅。</NAlert>
    <NAlert v-if="directoryReady && settings?.backup_path" type="success" :bordered="false" class="text-break">
      原配置已备份至 {{ settings.backup_path }}。如需恢复，将备份还原为 config.yaml 并重载 Mihomo。
    </NAlert>
    <NCard v-if="directoryReady && settings?.config_exists" title="已有 Provider" :bordered="false">
      <NList v-if="settings?.providers.length" bordered>
        <NListItem v-for="provider in settings.providers" :key="provider.name">
          <NSpace align="center" justify="space-between">
            <strong class="text-break">{{ provider.name }}</strong>
            <NTag :type="provider.has_url ? 'success' : 'warning'">
              {{ provider.has_url ? '已配置 URL' : '未配置 URL' }}
            </NTag>
          </NSpace>
        </NListItem>
      </NList>
      <p v-else class="muted">当前配置中没有 Proxy Provider。</p>
    </NCard>

    <NCard v-if="directoryReady && settings" title="导入订阅" :bordered="false">
      <NForm :disabled="adding || loading" class="settings-form" @submit.prevent="submitProvider">
        <NFormItem label="名称" required>
          <NInput v-model:value="providerName" placeholder="订阅名称" autocomplete="off" />
        </NFormItem>
        <NFormItem label="订阅 URL" required>
          <NInput
            v-model:value="providerURL"
            type="password"
            show-password-on="click"
            autocomplete="new-password"
            placeholder="https://example.com/subscription"
          />
        </NFormItem>
        <NFormItem label="订阅类型">
          <NRadioGroup v-model:value="kind">
            <NRadio value="monthly">按月</NRadio>
            <NRadio value="quota">定量</NRadio>
          </NRadioGroup>
        </NFormItem>
        <NFormItem label="Provider 模板">
          <NRadioGroup v-model:value="source">
            <NRadio value="builtin">内置模板</NRadio>
            <NRadio value="github">GitHub 发布版</NRadio>
          </NRadioGroup>
        </NFormItem>
        <NSpace vertical :size="12">
          <p v-if="source === 'github'" class="muted text-break">
            导入时从 routing-rules 的 configs 分支读取模板。不会向 GitHub 发送订阅地址。
          </p>
          <NCheckbox v-if="settings.config_exists" v-model:checked="applyTemplate">
            同时应用模板的代理组、分流规则和 DNS
          </NCheckbox>
          <p v-else class="muted">目录中没有 config.yaml，将按所选模板新建配置，默认仅供本机访问。</p>
          <p v-if="settings.config_exists && !applyTemplate" class="muted">仅追加 Provider，沿用当前分流配置。</p>
          <NAlert v-if="importError" type="error" :bordered="false" class="text-break">{{ importError }}</NAlert>
          <NButton type="primary" attr-type="submit" :loading="adding" :disabled="!ready">
            <template #icon><NIcon :component="Plus" /></template>
            导入订阅
          </NButton>
        </NSpace>
      </NForm>
    </NCard>
    <NModal
      v-model:show="confirmTemplate"
      preset="dialog"
      type="warning"
      title="应用分流模板并导入订阅？"
      positive-text="备份并应用"
      negative-text="取消"
      @positive-click="addProvider"
    >
      <p class="text-break">
        将备份 {{ settings?.config_path }}，再替换代理组、分流规则、规则集和 DNS。已有
        Provider、端口和控制器设置会保留。
      </p>
    </NModal>
  </section>
</template>
