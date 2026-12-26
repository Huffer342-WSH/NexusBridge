<script setup lang="ts">
import { computed, ref } from 'vue';
import { NAlert, NButton, NCheckbox, NForm, NFormItem, NInput, NModal, NSpace } from 'naive-ui';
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

/** 预览站点种子并确认下载文件。 */
async function openDownloadDialog(torrent: Torrent) {
  downloadFiles.value = {};
  downloadOptions.value = { paused: false, category: props.defaultCategory ?? '', save_path: '' };
  downloadDialogOpen.value = true;
  downloadDialogLoading.value = true;
  downloadDialogSending.value = false;
  downloadDialogError.value = '';
  downloadPreview.value = null;
  try {
    downloadPreview.value = await api.previewTorrentDownload(torrent.site_id, torrent.id);
    downloadFiles.value = Object.fromEntries(downloadPreview.value.files.map((f) => [f.index, 1]));
  } catch (error) {
    downloadDialogError.value = error instanceof Error ? error.message : 'Failed to preview download';
    downloadPreview.value = null;
  } finally {
    downloadDialogLoading.value = false;
  }
}

/** 在未发送时关闭下载确认弹窗。 */
function closeDownloadDialog() {
  if (downloadDialogSending.value) {
    return;
  }
  downloadDialogOpen.value = false;
  downloadPreview.value = null;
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
    downloadDialogOpen.value = false;
    await props.refresh();
  } catch (error) {
    downloadDialogError.value = error instanceof Error ? error.message : 'Failed to send download';
  } finally {
    downloadDialogSending.value = false;
  }
}

defineExpose({ open: openDownloadDialog });
</script>

<template>
  <NModal
    v-if="active"
    v-model:show="downloadDialogOpen"
    preset="card"
    title="添加到 qBittorrent"
    class="download-modal"
    :mask-closable="!downloadDialogSending"
    :closable="!downloadDialogSending"
    @close="closeDownloadDialog"
  >
    <NAlert v-if="downloadDialogLoading" type="info" :bordered="false"> 正在读取标题和文件清单… </NAlert>
    <NAlert v-if="downloadDialogError" type="warning" :bordered="false" class="dialog-alert">
      {{ downloadDialogError }}
    </NAlert>
    <NForm v-if="downloadPreview" class="dialog-form">
      <strong class="text-break">{{ downloadPreview.original_title }}</strong>
      <NFormItem label="保存路径"
        ><NInput v-model:value="downloadOptions.save_path" placeholder="使用 qB 默认路径"
      /></NFormItem>
      <NFormItem label="分类"><NInput v-model:value="downloadOptions.category" placeholder="默认分类" /></NFormItem>
      <QBFilePicker v-model="downloadFiles" :files="downloadPreview.files" preview :disabled="downloadDialogSending" />
      <NCheckbox v-model:checked="downloadOptions.paused">添加后保持暂停</NCheckbox>
    </NForm>

    <template #footer>
      <NSpace justify="end">
        <NButton :disabled="downloadDialogSending" @click="closeDownloadDialog">取消</NButton>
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
