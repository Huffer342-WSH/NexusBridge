<script setup lang="ts">
import { File, FolderOpen, RotateCcw } from '@lucide/vue';
import { computed, ref } from 'vue';
import { NAlert, NButton, NEmpty, NIcon, NInputNumber, NModal, NSpace, NSpin, NSwitch, NTag } from 'naive-ui';
import { api } from '../../api';
import type {
  RecoveryBatchItemResult,
  RecoveryBatchResult,
  RecoveryPreview,
  RecoveryScanItem,
  RecoveryScanResult,
} from '../../types';

const props = defineProps<{ path: string; sizeIndexReady: boolean; refresh: () => Promise<boolean> }>();
const emit = defineEmits<{ message: [value: string]; recover: [path: string, preview: RecoveryPreview] }>();

const scanOpen = ref(false);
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

const scanCandidates = computed(() => scanResult.value?.items.filter((item) => item.status !== 'none') ?? []);
const matchedScanItems = computed(
  () => scanResult.value?.items.filter((item) => item.status === 'matched' && item.preview.matches.length === 1) ?? [],
);

async function scanCurrentDirectory() {
  if (!props.path) return;
  if (!props.sizeIndexReady) {
    scanOpen.value = true;
    scanError.value = '数据库大小索引尚未就绪，请先手动重建一次。';
    return;
  }
  scanOpen.value = true;
  scanning.value = true;
  scanError.value = '';
  batchRecoveryError.value = '';
  batchRecoveryResult.value = null;
  scanResult.value = null;
  try {
    scanResult.value = await api.scanRecoveryCandidates({
      path: props.path,
      search_mode: scanWebSearch.value ? 'database_then_site' : 'database',
      max_depth: scanDepth.value,
      limit: 200,
    });
    scanUsedWebSearch.value = scanWebSearch.value;
  } catch (error) {
    scanError.value = error instanceof Error ? error.message : '目录扫描失败';
  } finally {
    scanning.value = false;
  }
}

async function recoverMatchedScanItems() {
  if (!matchedScanItems.value.length || batchRecovering.value) return;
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
  if (!hash || batchRecoveryActioning.value) return;
  batchRecoveryActioning.value = `${hash}:${action}`;
  try {
    await api.controlRecoveryTorrent(hash, action);
    if (item.result) {
      item.result.can_start = false;
      item.result.can_delete = false;
    }
    item.error = action === 'start' ? '已按用户选择启动任务' : '已删除 qB 任务，磁盘文件保持不变';
    emit('message', item.error);
    await props.refresh();
  } catch (error) {
    batchRecoveryError.value = error instanceof Error ? error.message : '处理批量恢复任务失败';
  } finally {
    batchRecoveryActioning.value = '';
  }
}

function recoverScanItem(item: RecoveryScanItem) {
  scanOpen.value = false;
  emit('recover', item.path, item.preview);
}

defineExpose({ open: scanCurrentDirectory });
</script>

<template>
  <NModal
    v-model:show="scanOpen"
    preset="card"
    title="扫描可能丢失的任务"
    class="scan-modal"
    style="width: min(860px, calc(100vw - 32px))"
  >
    <div class="scan-toolbar">
      <span>递归深度</span>
      <NInputNumber v-model:value="scanDepth" :min="1" :max="5" />
      <span class="scan-web-option">
        <NSwitch v-model:value="scanWebSearch" :disabled="scanning || batchRecovering" data-testid="scan-web-search" />
        启用网页搜索
      </span>
      <NButton :loading="scanning" @click="scanCurrentDirectory">重新扫描</NButton>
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
          :disabled="!matchedScanItems.length"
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
              :loading="batchRecoveryActioning === `${item.result.qb_status.hash}:delete`"
              @click="controlBatchRecovery(item, 'delete')"
              >删除任务</NButton
            >
            <NButton
              v-if="item.result.can_start"
              size="tiny"
              type="warning"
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
          @click="recoverScanItem(item)"
        >
          <NIcon :component="item.is_dir ? FolderOpen : File" />
          <span
            ><strong>{{ item.name }}</strong
            ><small>{{ item.path }}</small></span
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
.scan-item:hover {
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
