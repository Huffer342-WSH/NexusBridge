<script setup lang="ts">
import { File, FolderOpen, RotateCcw } from '@lucide/vue';
import { computed, ref, watch } from 'vue';
import { NAlert, NButton, NEmpty, NIcon, NInputNumber, NModal, NSpace, NSpin, NSwitch, NTag } from 'naive-ui';
import { api } from '../../api';
import type {
  RecoveryBatchItemResult,
  RecoveryBatchResult,
  RecoveryPreview,
  RecoveryScanItem,
  RecoveryScanResult,
  TorrentSizeIndexStatus,
} from '../../types';

const props = defineProps<{
  path: string;
  sizeIndexReady: boolean;
  sizeIndex: TorrentSizeIndexStatus | null;
  sizeIndexLoading: boolean;
  sizeIndexError: string;
  refresh: () => Promise<boolean>;
}>();
const emit = defineEmits<{
  rebuild: [];
  message: [value: string];
  recover: [path: string, preview?: RecoveryPreview];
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
const scanResult = ref<RecoveryScanResult | null>(null);
const scanError = ref('');
const batchRecovering = ref(false);
const batchRecoveryResult = ref<RecoveryBatchResult | null>(null);
const batchRecoveryError = ref('');
const batchRecoveryActioning = ref('');
const batchBusy = computed(() => batchRecovering.value || !!batchRecoveryActioning.value);

const scanCandidates = computed(() => scanResult.value?.items.filter((item) => item.status !== 'none') ?? []);
const matchedScanItems = computed(
  () => scanResult.value?.items.filter((item) => item.status === 'matched' && item.preview.matches.length === 1) ?? [],
);

async function scanCurrentDirectory() {
  if (!props.path || batchBusy.value) return;
  const seq = ++scanSeq;
  scanOpen.value = true;
  scanError.value = '';
  batchRecoveryError.value = '';
  batchRecoveryResult.value = null;
  scanResult.value = null;
  if (!props.sizeIndexReady) return;
  scanning.value = true;
  const webSearch = scanWebSearch.value;
  try {
    const result = await api.scanRecoveryCandidates({
      path: props.path,
      search_mode: webSearch ? 'database_then_site' : 'database',
      max_depth: scanDepth.value,
      limit: 200,
    });
    if (seq !== scanSeq) return;
    scanResult.value = result;
    scanUsedWebSearch.value = webSearch;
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
  if (batchBusy.value) return;
  scanOpen.value = false;
  emit('recover', item.path, item.status === 'error' ? undefined : item.preview);
}

defineExpose({ open: scanCurrentDirectory });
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
    <div class="scan-index">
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
      <NInputNumber v-model:value="scanDepth" :disabled="scanning || batchBusy" :clearable="false" :min="1" :max="5" />
      <span class="scan-web-option">
        <NSwitch
          v-model:value="scanWebSearch"
          :disabled="scanning || batchBusy"
          :aria-disabled="scanning || batchBusy"
          data-testid="scan-web-search"
        />
        启用网页搜索
      </span>
      <NButton
        :disabled="batchBusy || !sizeIndexReady || sizeIndexLoading"
        :loading="scanning"
        @click="scanCurrentDirectory"
        >重新扫描</NButton
      >
    </div>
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
      <NSpace v-if="scanResult && !batchRecoveryResult" align="center" class="scan-batch-actions">
        <NButton
          type="primary"
          :loading="batchRecovering"
          :disabled="batchBusy || !matchedScanItems.length"
          data-testid="recover-scan-batch"
          @click="recoverMatchedScanItems"
        >
          <template #icon><NIcon :component="RotateCcw" /></template>
          自动恢复 {{ matchedScanItems.length }} 项
        </NButton>
        <span>点击后串行执行全部唯一候选，不再逐项确认。</span>
      </NSpace>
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
            ><small>{{ item.error || `${item.site_id}/${item.torrent_id}` }}</small></span
          >
          <NTag
            :type="item.status === 'recovered' ? 'success' : item.status === 'needs_attention' ? 'warning' : 'error'"
            >{{ item.status }}</NTag
          >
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
      <NEmpty v-if="scanResult && !scanCandidates.length" description="未发现可恢复候选" />
      <div class="scan-list">
        <button
          v-for="item in scanCandidates"
          :key="item.path"
          type="button"
          class="scan-item"
          :disabled="batchBusy"
          @click="recoverScanItem(item)"
        >
          <NIcon :component="item.is_dir ? FolderOpen : File" />
          <span
            ><strong>{{ item.name }}</strong
            ><small>{{ item.path }}</small
            ><small v-if="item.status === 'error'" class="scan-error">{{ item.reason || '扫描失败' }}</small></span
          >
          <NTag :type="item.status === 'matched' ? 'success' : item.status === 'ambiguous' ? 'warning' : 'error'">{{
            item.status
          }}</NTag>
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
.scan-item span {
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
