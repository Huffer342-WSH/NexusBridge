<script setup lang="ts">
import { computed, ref } from 'vue';
import { NAlert, NButton, NCheckbox, NForm, NFormItem, NInput, NModal, NSpace, NSpin } from 'naive-ui';
import { api } from '../../api';
import QBFilePicker from '../../components/QBFilePicker.vue';
import type { DownloadPreview, Torrent } from '../../types';

const props = defineProps<{ active: boolean; defaultCategory?: string; refresh: () => Promise<void> }>();
const emit = defineEmits<{ message: [value: string] }>();
const downloadPreview = ref<DownloadPreview | null>(null);
const downloadFiles = ref<Record<number, number>>({});
const downloadOptions = ref({ paused: false, category: '', save_path: '' });
const selectedDownloadFiles = computed(() =>
  (downloadPreview.value?.files ?? [])
    .filter((f) => downloadFiles.value[f.index])
    .map(({ index, name, size }) => ({ index, name, size })),
);
const downloadDialogOpen = ref(false);
const downloadDialogLoading = ref(false);
const downloadDialogSending = ref(false);
const downloadDialogError = ref('');
let previewVersion = 0;

/** 预览站点种子并确认下载文件。 */
async function openDownloadDialog(torrent: Torrent) {
  if (downloadDialogSending.value) return;
  const version = ++previewVersion;
  downloadOptions.value = { paused: false, category: props.defaultCategory ?? '', save_path: '' };
  downloadDialogOpen.value = true;
  downloadDialogLoading.value = true;
  downloadDialogError.value = '';
  downloadPreview.value = null;
  try {
    const preview = await api.previewTorrentDownload(torrent.site_id, torrent.id);
    if (version !== previewVersion) return;
    downloadPreview.value = preview;
    downloadFiles.value = Object.fromEntries(preview.files.map((f) => [f.index, 1]));
  } catch (error) {
    if (version === previewVersion)
      downloadDialogError.value = error instanceof Error ? error.message : '读取下载预览失败';
  } finally {
    if (version === previewVersion) downloadDialogLoading.value = false;
  }
}

function updateDialogShow(show: boolean) {
  if (show || downloadDialogSending.value) return;
  previewVersion++;
  downloadDialogOpen.value = false;
  downloadDialogLoading.value = false;
  downloadPreview.value = null;
  downloadFiles.value = {};
  downloadDialogError.value = '';
}

/** 发送当前确认的 torrent 到 qB。 */
async function sendDownload() {
  if (!downloadPreview.value?.info_hash || !selectedDownloadFiles.value.length || downloadDialogSending.value) {
    return;
  }
  downloadDialogSending.value = true;
  downloadDialogError.value = '';
  try {
    const result = await api.sendTorrentDownload(downloadPreview.value.site_id, downloadPreview.value.torrent_id, {
      ...downloadOptions.value,
      info_hash: downloadPreview.value.info_hash,
      files: selectedDownloadFiles.value,
    });
    emit('message', result.status === 'exists' ? '任务已存在，未修改其文件选择。' : '已发送到 qBittorrent');
  } catch (error) {
    downloadDialogError.value = error instanceof Error ? error.message : '发送下载任务失败';
    return;
  } finally {
    downloadDialogSending.value = false;
  }
  updateDialogShow(false);
  await props.refresh();
}

defineExpose({ open: openDownloadDialog });
</script>

<template>
  <NModal
    v-if="active"
    :show="downloadDialogOpen"
    preset="card"
    title="添加到 qBittorrent"
    class="download-modal"
    :mask-closable="!downloadDialogSending"
    :closable="!downloadDialogSending"
    :close-on-esc="!downloadDialogSending"
    @update:show="updateDialogShow"
  >
    <div v-if="downloadDialogLoading" class="download-loading"><NSpin size="small" /> 正在读取标题和文件清单…</div>
    <NAlert v-if="downloadDialogError" type="warning" :bordered="false" class="dialog-alert">
      {{ downloadDialogError }}
    </NAlert>
    <NForm v-if="downloadPreview" class="dialog-form" :disabled="downloadDialogSending" :show-feedback="false">
      <strong class="text-break">{{ downloadPreview.original_title }}</strong>
      <div class="download-fields">
        <NFormItem label="保存路径"
          ><NInput v-model:value="downloadOptions.save_path" placeholder="使用 qB 默认路径"
        /></NFormItem>
        <NFormItem label="分类"><NInput v-model:value="downloadOptions.category" placeholder="默认分类" /></NFormItem>
      </div>
      <QBFilePicker v-model="downloadFiles" :files="downloadPreview.files" preview :disabled="downloadDialogSending" />
      <NCheckbox v-model:checked="downloadOptions.paused">添加后保持暂停</NCheckbox>
    </NForm>

    <template #footer>
      <NSpace justify="end" align="center">
        <small v-if="downloadPreview && !selectedDownloadFiles.length" class="muted" role="status"
          >请至少选择一个文件</small
        >
        <NButton :disabled="downloadDialogSending" @click="updateDialogShow(false)">取消</NButton>
        <NButton
          type="primary"
          :loading="downloadDialogSending"
          :disabled="downloadDialogLoading || !downloadPreview?.info_hash || !selectedDownloadFiles.length"
          @click="sendDownload"
        >
          发送到 qBittorrent
        </NButton>
      </NSpace>
    </template>
  </NModal>
</template>

<style scoped>
.download-loading {
  display: flex;
  align-items: center;
  justify-content: center;
  gap: 8px;
  padding: 24px 0;
}
.download-fields {
  display: grid;
  gap: 12px;
  margin-top: 12px;
}
@media (min-width: 721px) {
  .download-fields {
    grid-template-columns: minmax(0, 2fr) minmax(0, 1fr);
  }
}
</style>
