<script setup lang="ts">
import { RotateCcw, Search } from '@lucide/vue';
import { computed, ref, watch } from 'vue';
import {
  NAlert,
  NButton,
  NEmpty,
  NForm,
  NFormItem,
  NIcon,
  NInput,
  NModal,
  NRadio,
  NRadioButton,
  NRadioGroup,
  NSelect,
  NSpace,
  NTag,
} from 'naive-ui';
import { api } from '../../api';
import { formatQBStateLabel, formatRecoverySourceLabel, resolveSiteName } from '../../utils/labels';
import type { QBCategory, RecoveryMatch, RecoveryPreview, RecoveryResult, RecoverySearchMode, Site } from '../../types';

const props = defineProps<{ sites: Site[]; sizeIndexReady: boolean; refresh: () => Promise<boolean> }>();
const emit = defineEmits<{ message: [value: string]; processed: [path: string, result: RecoveryResult | null] }>();

const recoveryOpen = ref(false);
const recoveryPath = ref('');
const recoveryMode = ref<RecoverySearchMode>('database_then_site');
const recoverySiteID = ref<string | null>(null);
const torrentURL = ref('');
const recoveryCategory = ref<string | null>(null);
const categories = ref<QBCategory[]>([]);
const recoveryPreview = ref<RecoveryPreview | null>(null);
const selectedMatchKey = ref('');
const previewing = ref(false);
const recovering = ref(false);
const recoveryActioning = ref(false);
const recoveryError = ref('');
const recoveryResult = ref<RecoveryResult | null>(null);

let previewSeq = 0;
const busy = computed(() => recovering.value || recoveryActioning.value);

function clearPreview() {
  previewSeq++;
  previewing.value = false;
  recoveryPreview.value = null;
  selectedMatchKey.value = '';
  recoveryResult.value = null;
  recoveryError.value = '';
}

// 同步失效，避免打开扫描候选时下一轮更新又清掉传入的预览。
watch([recoveryMode, recoverySiteID, torrentURL], clearPreview, { flush: 'sync' });

const siteOptions = computed(() => props.sites.map((site) => ({ label: site.name, value: site.id })));
const categoryOptions = computed(() => [
  { label: '自动判断 / qB 默认分类', value: '' },
  ...categories.value.map((category) => ({
    label: category.save_path ? `${category.name} · ${category.save_path}` : category.name,
    value: category.name,
  })),
]);
const searchWarnings = computed(() =>
  (recoveryPreview.value?.search_attempts ?? [])
    .filter((attempt) => attempt.status === 'failed' || attempt.error || attempt.files_failed > 0)
    .map((attempt) => {
      const site = resolveSiteName(attempt.site_id, props.sites);
      const reason =
        attempt.error || (attempt.files_failed > 0 ? `${attempt.files_failed} 个种子文件获取失败` : '站点搜索失败');
      return `${site}：${reason}`;
    }),
);
const matchOptions = computed(() => recoveryPreview.value?.matches ?? []);
const selectedMatch = computed<RecoveryMatch | null>(() => {
  if (!recoveryPreview.value) return null;
  if (selectedMatchKey.value) {
    return recoveryPreview.value.matches.find((match) => matchKey(match) === selectedMatchKey.value) ?? null;
  }
  return recoveryPreview.value.matches.length === 1 ? recoveryPreview.value.matches[0] : null;
});

const recoveryNeedsIndex = computed(
  () => recoveryMode.value === 'database' || recoveryMode.value === 'database_then_site',
);

const recoveryModeOptions = [
  { label: '先数据库，再搜索站点', value: 'database_then_site' },
  { label: '仅本地数据库', value: 'database' },
  { label: '仅站点网页', value: 'site' },
];

function matchKey(match: RecoveryMatch) {
  return `${match.torrent.site_id}:${match.torrent.id}`;
}

async function loadCategories() {
  if (categories.value.length) return;
  try {
    categories.value = (await api.getQBCategories()).items;
  } catch {
    categories.value = [];
  }
}

async function openRecovery(path: string, existingPreview?: RecoveryPreview, result?: RecoveryResult) {
  clearPreview();
  recoveryPath.value = path;
  recoveryMode.value = existingPreview?.search_mode === 'database' ? 'database' : 'database_then_site';
  recoverySiteID.value = null;
  torrentURL.value = '';
  recoveryCategory.value = existingPreview?.category ?? null;
  recoveryPreview.value = existingPreview ?? null;
  recoveryResult.value = result ?? null;
  recoveryError.value = result?.verification_error || '';
  selectedMatchKey.value = existingPreview?.matches.length === 1 ? matchKey(existingPreview.matches[0]) : '';
  recoveryOpen.value = true;
  await loadCategories();
}

async function previewRecovery() {
  if (!recoveryPath.value || (recoveryNeedsIndex.value && !props.sizeIndexReady)) return;
  clearPreview();
  const seq = previewSeq;
  const requestedCategory = recoveryCategory.value;
  previewing.value = true;
  try {
    const siteIDs = recoverySiteID.value ? [recoverySiteID.value] : undefined;
    const preview = await api.previewRecovery({
      path: recoveryPath.value,
      site_ids: siteIDs,
      search_mode: recoveryMode.value === 'url' ? undefined : recoveryMode.value,
      torrent_url: recoveryMode.value === 'url' ? torrentURL.value.trim() : undefined,
      category: requestedCategory || undefined,
    });
    if (seq !== previewSeq) return;
    recoveryPreview.value = preview;
    if (recoveryCategory.value === requestedCategory) recoveryCategory.value = preview.category ?? requestedCategory;
    if (preview.matches.length === 1) selectedMatchKey.value = matchKey(preview.matches[0]);
  } catch (error) {
    if (seq === previewSeq) recoveryError.value = error instanceof Error ? error.message : '恢复预览失败';
  } finally {
    if (seq === previewSeq) previewing.value = false;
  }
}

async function recover() {
  if (!recoveryPath.value || !selectedMatch.value) return;
  recovering.value = true;
  recoveryError.value = '';
  try {
    const match = selectedMatch.value;
    const result = await api.recoverFolder({
      path: recoveryPath.value,
      site_id: recoveryMode.value === 'url' ? (recoverySiteID.value ?? undefined) : match.torrent.site_id,
      expected_info_hash: match.info_hash_v1 || undefined,
      torrent_id: recoveryMode.value === 'url' ? undefined : match.torrent.id,
      search_mode: recoveryMode.value === 'url' ? undefined : recoveryMode.value,
      torrent_url: recoveryMode.value === 'url' ? torrentURL.value.trim() : undefined,
      category: recoveryCategory.value || undefined,
    });
    recoveryResult.value = result;
    emit('processed', recoveryPath.value, result);
    if (result.started) {
      emit('message', `校验通过并已开始做种：${result.match.original_name}，分类 ${result.category || '默认'}`);
      recoveryOpen.value = false;
    } else {
      recoveryError.value = result.verification_error || '强制校验未确认完成，任务已保持暂停';
    }
    await props.refresh();
  } catch (error) {
    recoveryError.value = error instanceof Error ? error.message : '恢复失败';
  } finally {
    recovering.value = false;
  }
}

async function controlFailedRecovery(action: 'start' | 'delete') {
  const result = recoveryResult.value;
  if (!result?.qb_status.hash || recoveryActioning.value) return;
  const hash = result.qb_status.hash;
  recoveryActioning.value = true;
  try {
    await api.controlRecoveryTorrent(hash, action);
    emit('processed', recoveryPath.value, action === 'start' ? { ...result, started: true } : null);
    emit('message', action === 'start' ? `已按用户选择启动任务 ${hash}` : `已删除任务 ${hash}，文件保持不变`);
    recoveryOpen.value = false;
    await props.refresh();
  } catch (error) {
    recoveryError.value = error instanceof Error ? error.message : '处理校验失败任务失败';
  } finally {
    recoveryActioning.value = false;
  }
}

defineExpose({ open: openRecovery });
</script>

<template>
  <NModal
    v-model:show="recoveryOpen"
    preset="card"
    title="尝试恢复 qB 任务"
    class="recovery-modal"
    :mask-closable="!busy"
    :closable="!busy"
    :close-on-esc="!busy"
    :content-style="{ maxHeight: 'max(160px, calc(100dvh - 200px))', overflowY: 'auto' }"
    style="width: min(720px, calc(100vw - 32px))"
  >
    <p class="recovery-path">目标：{{ recoveryPath }}</p>
    <NAlert v-if="recoveryError" type="error" :bordered="false" class="modal-alert">{{ recoveryError }}</NAlert>
    <NAlert v-if="recoveryResult && !recoveryResult.started" type="warning" :bordered="false" class="modal-alert">
      {{ recoveryResult.match.original_name }} 已添加并暂停。强制校验尝试
      {{ recoveryResult.recheck_attempts }} 次，当前状态为
      {{ formatQBStateLabel(recoveryResult.qb_status.state) }}。可选择仍然启动，或仅删除 qB 任务并保留文件。
    </NAlert>
    <template v-if="!recoveryResult">
      <NForm label-placement="top" :disabled="busy">
        <NFormItem label="候选来源">
          <NRadioGroup v-model:value="recoveryMode" class="source-options">
            <NRadioButton v-for="option in recoveryModeOptions" :key="option.value" :value="option.value">{{
              option.label
            }}</NRadioButton>
            <NRadioButton value="url">直接 torrent URL</NRadioButton>
          </NRadioGroup>
        </NFormItem>
        <NAlert v-if="recoveryNeedsIndex && !sizeIndexReady" type="warning" class="modal-alert">
          大小索引尚未就绪。请先在文件页重建 Torrent 大小索引，或切换到「仅站点网页」或「直接 torrent URL」。
        </NAlert>
        <NFormItem label="站点（可选）">
          <NSelect v-model:value="recoverySiteID" clearable filterable :options="siteOptions" />
        </NFormItem>
        <NFormItem v-if="recoveryMode === 'url'" label="Torrent 下载 URL">
          <NInput v-model:value="torrentURL" placeholder="https://tracker.example/download.php?id=..." />
        </NFormItem>
        <NFormItem label="qB 分类">
          <NSelect v-model:value="recoveryCategory" clearable filterable :options="categoryOptions" />
        </NFormItem>
      </NForm>

      <NSpace>
        <NButton
          :type="selectedMatch ? 'default' : 'primary'"
          :loading="previewing"
          :disabled="busy || (recoveryMode === 'url' && !torrentURL.trim()) || (recoveryNeedsIndex && !sizeIndexReady)"
          data-testid="preview-recovery"
          @click="previewRecovery"
        >
          <template #icon><NIcon :component="Search" /></template>
          预览匹配
        </NButton>
        <NTag
          v-if="recoveryPreview"
          :type="
            recoveryPreview.matches.length === 1 ? 'success' : recoveryPreview.matches.length ? 'warning' : 'default'
          "
        >
          可恢复候选 {{ recoveryPreview.matches.length }} 个
        </NTag>
      </NSpace>

      <NAlert v-if="searchWarnings.length" type="warning" :bordered="false" class="modal-alert">
        {{ searchWarnings.join('；') }}
      </NAlert>
      <NRadioGroup
        v-if="matchOptions.length"
        v-model:value="selectedMatchKey"
        name="recovery-match"
        aria-label="可恢复候选"
        class="match-list"
        :disabled="busy"
      >
        <NRadio
          v-for="match in matchOptions"
          :key="matchKey(match)"
          :value="matchKey(match)"
          class="match-option"
          :class="{ selected: selectedMatchKey === matchKey(match) }"
        >
          <strong>{{ match.original_name }}</strong>
          <small>
            {{ resolveSiteName(match.torrent.site_id, sites) }}/{{ match.torrent.id }} · {{ match.file_count }} 个文件 ·
            {{ formatRecoverySourceLabel(match.source) }}
          </small>
        </NRadio>
      </NRadioGroup>
      <NEmpty
        v-else-if="recoveryPreview"
        class="match-empty"
        description="没有匹配的种子。请检查目标文件，或尝试「仅站点网页」和直接输入种子 URL。"
      />
    </template>

    <template #footer>
      <NSpace justify="end">
        <NButton
          v-if="recoveryResult?.can_delete"
          type="error"
          secondary
          :loading="recoveryActioning"
          @click="controlFailedRecovery('delete')"
          >删除任务，保留文件</NButton
        >
        <NButton
          v-if="recoveryResult?.can_start"
          type="warning"
          :loading="recoveryActioning"
          @click="controlFailedRecovery('start')"
          >仍然开始任务</NButton
        >
        <NButton :disabled="busy" @click="recoveryOpen = false">取消</NButton>
        <NButton
          v-if="!recoveryResult"
          :type="selectedMatch ? 'primary' : 'default'"
          :loading="recovering"
          :disabled="!selectedMatch"
          data-testid="confirm-recovery"
          @click="recover"
        >
          <template #icon><NIcon :component="RotateCcw" /></template>
          确认恢复
        </NButton>
      </NSpace>
    </template>
  </NModal>
</template>

<style scoped>
.recovery-path {
  color: #667085;
  overflow-wrap: anywhere;
  margin-bottom: 12px;
}
.match-option strong,
.modal-alert {
  overflow-wrap: anywhere;
}
.modal-alert {
  margin-bottom: 14px;
}
.match-empty {
  margin-top: 16px;
}
.match-list.n-radio-group {
  display: grid;
  grid-template-columns: minmax(0, 1fr);
  gap: 8px;
  margin-top: 16px;
}
.match-option.n-radio {
  display: flex;
  align-items: flex-start;
  padding: 12px;
  box-sizing: border-box;
  border: 1px solid #e2e8f0;
  border-radius: 8px;
}
.match-option:hover,
.match-option.selected {
  border-color: #2563eb;
}
.match-option.selected {
  background: #eff6ff;
}
.match-option :deep(.n-radio__label) {
  display: grid;
  min-width: 0;
  flex: 1;
  text-align: left;
}
.match-option small {
  color: #64748b;
  overflow-wrap: anywhere;
}
@media (max-width: 720px) {
  .source-options.n-radio-group {
    display: flex;
    flex-wrap: wrap;
    gap: 4px;
  }
}
</style>
