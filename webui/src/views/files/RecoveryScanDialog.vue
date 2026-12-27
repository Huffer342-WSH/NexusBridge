<script setup lang="ts">
import { File, FolderOpen, RotateCcw } from '@lucide/vue';
import { computed, ref, watch } from 'vue';
import {
  NAlert,
  NButton,
  NEmpty,
  NIcon,
  NInputNumber,
  NModal,
  NPopconfirm,
  NSpace,
  NSpin,
  NSwitch,
  NTag,
} from 'naive-ui';
import { api } from '../../api';
import { formatRecoveryStatusLabel, resolveSiteName } from '../../utils/labels';
import type {
  RecoveryBatchItemResult,
  RecoveryBatchResult,
  RecoveryPreview,
  RecoveryResult,
  RecoveryScanItem,
  RecoveryScanResult,
  Site,
  TorrentSizeIndexStatus,
} from '../../types';

const props = defineProps<{
  path: string;
  sites: Site[];
  sizeIndexReady: boolean;
  sizeIndex: TorrentSizeIndexStatus | null;
  sizeIndexLoading: boolean;
  sizeIndexError: string;
  refresh: () => Promise<boolean>;
}>();
const emit = defineEmits<{
  rebuild: [];
  message: [value: string];
  recover: [path: string, preview?: RecoveryPreview, result?: RecoveryResult];
}>();

const scanOpen = ref(false);
let scanSeq = 0;
watch(scanOpen, (open) => {
  if (!open) {
    scanSeq++;
    batchRecoveryActioning.value = '';
    scanning.value = false;
  }
});
const scanning = ref(false);
const scanDepth = ref(1);
const scanWebSearch = ref(false);
const scanUsedWebSearch = ref(false);
const scanUsedDepth = ref(1);
const optionsChanged = computed(
  () => scanWebSearch.value !== scanUsedWebSearch.value || scanDepth.value !== scanUsedDepth.value,
);
const scanResult = ref<RecoveryScanResult | null>(null);
const processed = ref(new Map<string, RecoveryResult>());
const scanError = ref('');
const batchRecovering = ref(false);
const batchRecoveryResult = ref<RecoveryBatchResult | null>(null);
const batchRecoveryError = ref('');
const batchRecoveryActioning = ref('');
const batchBusy = computed(() => batchRecovering.value || !!batchRecoveryActioning.value);

const scanCandidates = computed(() => {
  const submitted = new Set(batchRecoveryResult.value?.items.filter((item) => item.result).map((item) => item.path));
  return scanResult.value?.items.filter((item) => item.status !== 'none' && !submitted.has(item.path)) ?? [];
});
const matchedScanItems = computed(() =>
  scanCandidates.value.filter(
    (item) => !processed.value.has(item.path) && item.status === 'matched' && item.preview.matches.length === 1,
  ),
);

function recordRecovery(path: string, result: RecoveryResult | null) {
  if (!scanOpen.value) return;
  if (result) processed.value.set(path, result);
  else processed.value.delete(path);
}

function candidateStatus(item: RecoveryScanItem) {
  const result = processed.value.get(item.path);
  return result ? (result.started ? 'recovered' : 'needs_attention') : item.status;
}

function statusType(status: string) {
  if (status === 'matched' || status === 'recovered') return 'success';
  if (status === 'ambiguous' || status === 'needs_attention') return 'warning';
  if (status === 'skipped') return 'default';
  return 'error';
}

async function scanCurrentDirectory() {
  if (!props.path || batchBusy.value || (scanning.value && !optionsChanged.value)) return;
  const seq = ++scanSeq;
  scanOpen.value = true;
  scanError.value = '';
  batchRecoveryError.value = '';
  batchRecoveryResult.value = null;
  scanResult.value = null;
  processed.value.clear();
  if (!props.sizeIndexReady) return;
  scanning.value = true;
  scanUsedWebSearch.value = scanWebSearch.value;
  scanUsedDepth.value = scanDepth.value;
  try {
    const result = await api.scanRecoveryCandidates({
      path: props.path,
      search_mode: scanUsedWebSearch.value ? 'database_then_site' : 'database',
      max_depth: scanUsedDepth.value,
      limit: 200,
    });
    if (seq !== scanSeq) return;
    scanResult.value = result;
  } catch (error) {
    if (seq === scanSeq) scanError.value = error instanceof Error ? error.message : '目录扫描失败';
  } finally {
    if (seq === scanSeq) scanning.value = false;
  }
}

async function recoverMatchedScanItems() {
  if (!matchedScanItems.value.length || batchBusy.value) return;
  batchRecovering.value = true;
  batchRecoveryError.value = '';
  batchRecoveryResult.value = null;
  try {
    batchRecoveryResult.value = await api.recoverFolders({
      web_search: scanUsedWebSearch.value,
      items: matchedScanItems.value.map((item) => {
        const match = item.preview.matches[0];
        return {
          path: item.path,
          site_id: match.torrent.site_id,
          torrent_id: match.torrent.id,
          expected_info_hash: match.info_hash_v1 || undefined,
          category: item.preview.category || undefined,
        };
      }),
    });
    const result = batchRecoveryResult.value;
    emit(
      'message',
      `批量恢复完成：成功 ${result.recovered}，需处理 ${result.needs_attention}，失败 ${result.failed}，跳过 ${result.skipped}`,
    );
    await props.refresh();
  } catch (error) {
    batchRecoveryError.value = error instanceof Error ? error.message : '批量恢复失败';
  } finally {
    batchRecovering.value = false;
  }
}

async function controlBatchRecovery(item: RecoveryBatchItemResult, action: 'start' | 'delete') {
  const hash = item.result?.qb_status.hash;
  if (!hash || batchBusy.value) return;
  const seq = scanSeq;
  batchRecoveryError.value = '';
  batchRecoveryActioning.value = `${hash}:${action}`;
  try {
    await api.controlRecoveryTorrent(hash, action);
    if (seq !== scanSeq) return;
    if (item.result) {
      item.result.can_start = false;
      item.result.can_delete = false;
    }
    item.error = action === 'start' ? '已按用户选择启动任务' : '已删除 qB 任务，磁盘文件保持不变';
    emit('message', item.error);
    await props.refresh();
  } catch (error) {
    if (seq === scanSeq) batchRecoveryError.value = error instanceof Error ? error.message : '处理批量恢复任务失败';
  } finally {
    if (seq === scanSeq) batchRecoveryActioning.value = '';
  }
}

function recoverScanItem(item: RecoveryScanItem) {
  const result = processed.value.get(item.path);
  if (batchBusy.value || result?.started) return;
  emit('recover', item.path, item.status === 'error' ? undefined : item.preview, result);
}

defineExpose({ open: scanCurrentDirectory, recordRecovery });
</script>

<template>
  <NModal
    v-model:show="scanOpen"
    preset="card"
    title="扫描可能丢失的任务"
    class="scan-modal"
    :mask-closable="!batchBusy"
    :closable="!batchBusy"
    :close-on-esc="!batchBusy"
    :content-style="{ maxHeight: 'min(75vh, 760px)', overflowY: 'auto' }"
    style="width: min(860px, calc(100vw - 32px))"
  >
    <div
      v-if="sizeIndexError || !sizeIndex || sizeIndex.pending || sizeIndex.failed || sizeIndexLoading"
      class="scan-index"
    >
      <span v-if="sizeIndexError" class="scan-error">{{ sizeIndexError }}</span>
      <span v-else-if="sizeIndex">
        Torrent 大小索引 {{ sizeIndex.indexed }}/{{ sizeIndex.total }}
        <template v-if="sizeIndex.pending">，待处理 {{ sizeIndex.pending }} 项，请先重建</template>
        <template v-if="sizeIndex.failed">，失败 {{ sizeIndex.failed }} 项</template>
      </span>
      <span v-else>正在读取 Torrent 大小索引</span>
      <NButton text :loading="sizeIndexLoading" :disabled="scanning || batchBusy" @click="emit('rebuild')"
        >手动重建</NButton
      >
    </div>
    <div class="scan-toolbar">
      <span>递归深度</span>
      <NInputNumber
        v-model:value="scanDepth"
        :disabled="batchBusy"
        :clearable="false"
        :min="1"
        :max="5"
        :precision="0"
        :input-props="{ 'aria-label': '递归深度' }"
      />
      <span class="scan-web-option">
        <NSwitch
          v-model:value="scanWebSearch"
          :disabled="batchBusy"
          :aria-disabled="batchBusy"
          aria-label="启用网页搜索"
          data-testid="scan-web-search"
        />
        启用网页搜索
      </span>
      <NButton
        :disabled="batchBusy || !sizeIndexReady || sizeIndexLoading || (scanning && !optionsChanged)"
        :loading="scanning && !optionsChanged"
        @click="scanCurrentDirectory"
        >重新扫描</NButton
      >
    </div>
    <p v-if="(scanning || scanResult) && optionsChanged" class="muted">
      当前扫描使用深度 {{ scanUsedDepth }}，{{
        scanUsedWebSearch ? '已启用' : '未启用'
      }}网页搜索。点击「重新扫描」应用新设置。
    </p>
    <NAlert v-if="scanWebSearch" type="warning" :bordered="false" class="modal-alert">
      数据库未匹配的条目会继续搜索已配置站点，目录较大时可能产生较多网页请求。
    </NAlert>
    <NAlert v-if="scanError" type="error" :bordered="false">{{ scanError }}</NAlert>
    <NAlert v-if="batchRecoveryError" type="error" :bordered="false">{{ batchRecoveryError }}</NAlert>
    <NSpin :show="scanning">
      <p v-if="scanResult" class="scan-summary">
        已评估 {{ scanResult.evaluated }} 项，唯一匹配 {{ scanResult.matched }} 项<span v-if="scanResult.truncated"
          >，已达到上限</span
        >。
      </p>
      <div v-if="scanResult && !batchRecoveryResult" class="scan-batch-actions">
        <NPopconfirm
          :disabled="batchBusy || !matchedScanItems.length"
          positive-text="确认恢复"
          negative-text="取消"
          @positive-click="void recoverMatchedScanItems()"
        >
          <template #trigger>
            <NButton
              type="primary"
              :loading="batchRecovering"
              :disabled="batchBusy || !matchedScanItems.length"
              data-testid="recover-scan-batch"
            >
              <template #icon><NIcon :component="RotateCcw" /></template>
              自动恢复 {{ matchedScanItems.length }} 项
            </NButton>
          </template>
          将串行提交 {{ matchedScanItems.length }} 个唯一匹配候选到 qB，确认恢复吗？
        </NPopconfirm>
      </div>
      <NAlert
        v-if="batchRecoveryResult"
        :type="batchRecoveryResult.failed || batchRecoveryResult.needs_attention ? 'warning' : 'success'"
        :bordered="false"
        class="modal-alert"
      >
        批量恢复完成：成功 {{ batchRecoveryResult.recovered }}，需处理 {{ batchRecoveryResult.needs_attention }}，失败
        {{ batchRecoveryResult.failed }}，跳过 {{ batchRecoveryResult.skipped }}。
      </NAlert>
      <div v-if="batchRecoveryResult" class="batch-result-list">
        <div
          v-for="item in batchRecoveryResult.items"
          :key="`${item.path}:${item.site_id}:${item.torrent_id}`"
          class="batch-result-item"
        >
          <span
            ><strong>{{ item.path }}</strong
            ><small>{{ item.error || `${resolveSiteName(item.site_id, sites)}/${item.torrent_id}` }}</small></span
          >
          <NTag :type="statusType(item.status)">{{ formatRecoveryStatusLabel(item.status) }}</NTag>
          <NSpace v-if="item.result?.can_start || item.result?.can_delete" size="small">
            <NButton
              v-if="item.result.can_delete"
              size="tiny"
              type="error"
              secondary
              :disabled="batchBusy"
              :loading="batchRecoveryActioning === `${item.result.qb_status.hash}:delete`"
              @click="controlBatchRecovery(item, 'delete')"
              >删除任务</NButton
            >
            <NButton
              v-if="item.result.can_start"
              size="tiny"
              type="warning"
              :disabled="batchBusy"
              :loading="batchRecoveryActioning === `${item.result.qb_status.hash}:start`"
              @click="controlBatchRecovery(item, 'start')"
              >仍然开始</NButton
            >
          </NSpace>
        </div>
      </div>
      <NEmpty v-if="scanResult && !batchRecoveryResult && !scanCandidates.length" description="未发现可恢复候选" />
      <div class="scan-list">
        <button
          v-for="item in scanCandidates"
          :key="item.path"
          type="button"
          class="scan-item"
          :disabled="batchBusy || !!processed.get(item.path)?.started"
          @click="recoverScanItem(item)"
        >
          <NIcon :component="item.is_dir ? FolderOpen : File" />
          <span
            ><strong>{{ item.name }}</strong
            ><small>{{ item.path }}</small
            ><small v-if="candidateStatus(item) === 'error'" class="scan-error">{{
              item.reason || '扫描失败'
            }}</small></span
          >
          <NTag :type="statusType(candidateStatus(item))">{{ formatRecoveryStatusLabel(candidateStatus(item)) }}</NTag>
        </button>
      </div>
    </NSpin>
  </NModal>
</template>

<style scoped>
.modal-alert {
  margin-bottom: 14px;
}
.scan-list {
  display: grid;
  gap: 8px;
  margin-top: 16px;
}
.scan-item > span {
  display: grid;
  min-width: 0;
  flex: 1;
  text-align: left;
}
.scan-item small {
  color: #64748b;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}
.scan-index,
.scan-toolbar {
  flex-wrap: wrap;
}
.scan-index {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 8px;
  color: #667085;
  font-size: 13px;
  margin-bottom: 12px;
}
.scan-toolbar :deep(.n-input-number) {
  width: 110px;
}
.scan-error,
.scan-item .scan-error {
  color: #b42318;
  white-space: normal;
  overflow-wrap: anywhere;
}
.scan-item strong,
.batch-result-item strong {
  overflow-wrap: anywhere;
}
.scan-list,
.batch-result-list {
  grid-template-columns: minmax(0, 1fr);
}
.scan-toolbar {
  display: flex;
  gap: 10px;
  align-items: center;
  margin-bottom: 12px;
}
.scan-web-option {
  display: inline-flex;
  gap: 8px;
  align-items: center;
}
.scan-summary {
  color: #475569;
}
.scan-batch-actions {
  margin-bottom: 12px;
  color: #64748b;
}
.scan-item {
  display: flex;
  width: 100%;
  gap: 10px;
  align-items: center;
  padding: 12px;
  background: #fff;
  border: 1px solid #e2e8f0;
  border-radius: 8px;
  cursor: pointer;
}
.scan-item:disabled {
  cursor: not-allowed;
  opacity: 0.65;
}
.scan-item:not(:disabled):hover {
  border-color: #2563eb;
  background: #f8fafc;
}
.batch-result-list {
  display: grid;
  gap: 8px;
  margin-bottom: 14px;
}
.batch-result-item {
  display: flex;
  gap: 10px;
  align-items: center;
  padding: 10px 12px;
  border: 1px solid #e2e8f0;
  border-radius: 8px;
}
.batch-result-item > span {
  display: grid;
  min-width: 0;
  flex: 1;
}
.batch-result-item small {
  color: #64748b;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}
</style>
