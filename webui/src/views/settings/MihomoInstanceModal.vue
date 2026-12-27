<script setup lang="ts">
import { computed, ref } from 'vue';
import { NAlert, NButton, NDivider, NForm, NFormItem, NInput, NModal, NPopconfirm, NSpace } from 'naive-ui';
import { api } from '../../api';
import FilePickerDialog from '../../components/FilePickerDialog.vue';
import type { MihomoAction, MihomoConnection, MihomoInstance } from '../../types';

const props = defineProps<{ instance?: MihomoInstance; defaultPath: string; writable: boolean }>();
const emit = defineEmits<{
  close: [refresh: boolean, previewAction?: MihomoAction];
  saved: [id: string, message: string];
}>();
const editing = ref(props.instance);
const form = ref<MihomoConnection>(connection(props.instance));
const secret = ref('');
const picking = ref(false);
const directory = computed(() => {
  const path = form.value.config_path.trim();
  return path.slice(0, Math.max(path.lastIndexOf('/'), path.lastIndexOf('\\')) + 1);
});
const error = ref('');
const result = ref<{ type: 'success' | 'info'; text: string }>();
const changed = ref(false);
type Operation = 'probe' | 'authorize' | 'save' | 'remove';
const operation = ref<Operation>();
const busy = computed(() => !!operation.value);
const bound = computed(() => !!editing.value?.controller && editing.value.controller === form.value.controller.trim());
const locked = computed(() => !!(editing.value?.managed || editing.value?.frozen));

function connection(v?: MihomoInstance): MihomoConnection {
  return {
    name: v?.name ?? '本地 Mihomo',
    controller: v?.controller ?? '',
    panel: v?.panel ?? '',
    config_path: v?.config_path ?? props.defaultPath,
    reload_path: v?.reload_path ?? '',
  };
}

async function run(name: Operation, action: () => Promise<void>) {
  if (busy.value) return;
  operation.value = name;
  result.value = undefined;
  error.value = '';
  try {
    await action();
  } catch (cause) {
    error.value = cause instanceof Error ? cause.message : '实例操作失败';
  } finally {
    operation.value = undefined;
  }
}

function probe() {
  void run('probe', async () => {
    const v = await api.probeMihomo(editing.value?.id ?? '', form.value.controller.trim());
    if (v.status === 'configure_controller') throw new Error('7890 是代理端口，请使用控制端口（通常为 9090）。');
    form.value.controller = v.address;
    result.value =
      v.status === 'connected'
        ? { type: 'success', text: `已连接 · ${v.version}` }
        : {
            type: 'info',
            text: bound.value ? '控制器需要认证，请确认地址后授权。' : '控制器需要认证，请先保存实例，再授权密钥。',
          };
  });
}

function authorize() {
  const v = editing.value;
  if (!v || !bound.value || !secret.value) return;
  void run('authorize', async () => {
    try {
      await api.authorizeMihomo(v.id, v.controller, secret.value);
      editing.value = { ...v, has_secret: true };
      result.value = { type: 'success', text: '控制器授权成功，其他修改请点击「保存实例」。' };
      changed.value = true;
    } finally {
      secret.value = '';
    }
  });
}

function save() {
  void run('save', async () => {
    const v = await api.saveMihomoInstance(editing.value?.id ?? '', {
      name: form.value.name.trim(),
      controller: form.value.controller.trim(),
      panel: form.value.panel.trim(),
      config_path: form.value.config_path.trim(),
      reload_path: form.value.reload_path.trim(),
    });
    if (secret.value) {
      editing.value = v;
      form.value = connection(v);
      result.value = { type: 'info', text: '实例已保存，输入的密钥仍需单独授权。' };
      changed.value = true;
      return;
    }
    emit('saved', v.id, '实例已保存');
  });
}

function remove() {
  void run('remove', async () => {
    await api.deleteMihomoInstance(editing.value!.id);
    emit('saved', '', '实例连接已删除，文件和备份已保留');
  });
}
</script>

<template>
  <NModal
    show
    preset="card"
    class="download-modal"
    :title="editing ? '管理实例' : '新建实例'"
    :closable="!busy"
    :mask-closable="false"
    :close-on-esc="!busy && !picking"
    @update:show="emit('close', changed)"
  >
    <NForm class="settings-form" :show-feedback="false" :disabled="busy" label-placement="top" @submit.prevent="save">
      <NFormItem label="实例名称" required>
        <NInput v-model:value="form.name" placeholder="实例名称" />
      </NFormItem>
      <NFormItem label="控制器主机和端口">
        <NInput
          v-model:value="form.controller"
          placeholder="主机:控制端口，例如 127.0.0.1:9090"
          clearable
          @update:value="
            result = undefined;
            secret = error = '';
          "
        />
        <NButton class="field-action" :loading="operation === 'probe'" :disabled="busy" @click="probe"
          >测试连接</NButton
        >
      </NFormItem>
      <p class="muted">留空测试可自动探测控制器，留空保存则仅管理本地文件。</p>
      <NAlert v-if="result" :type="result.type">{{ result.text }}</NAlert>
      <NAlert v-if="editing?.controller && !bound" type="warning">保存新的控制器地址会清除旧授权。</NAlert>
      <template v-if="bound && editing">
        <NFormItem :label="editing.has_secret ? '更换控制器密钥' : '控制器密钥'">
          <NInput
            v-model:value="secret"
            type="password"
            autocomplete="new-password"
            placeholder="仅提交至已确认的控制器"
            @update:value="result = undefined"
          />
          <NPopconfirm :positive-button-props="{ type: 'primary' }" @positive-click="authorize">
            <template #trigger
              ><NButton class="field-action" :loading="operation === 'authorize'" :disabled="!secret || busy"
                >授权密钥</NButton
              ></template
            >
            <span class="text-break">确认向 {{ editing.controller }} 验证密钥？</span>
          </NPopconfirm>
        </NFormItem>
        <p class="muted">密钥需单独授权，保存实例不会提交密钥。</p>
      </template>
      <NFormItem label="浏览器面板地址">
        <NInput v-model:value="form.panel" placeholder="https://panel.example.com/ui/" clearable />
      </NFormItem>
      <NFormItem label="本地启动文件路径">
        <NInput
          v-model:value="form.config_path"
          :input-props="{ 'aria-label': '本地启动文件路径' }"
          :disabled="locked || busy"
          :placeholder="defaultPath"
          clearable
        />
        <NButton class="field-action" :disabled="locked || busy" @click="picking = true">选择文件</NButton>
      </NFormItem>
      <p class="muted text-break">
        {{ locked ? '退出管理后才可更换启动文件。' : '仅连接远端控制器时请留空，否则需确保启动文件所在目录可写。' }}
      </p>
      <NFormItem label="对端重载路径">
        <NInput v-model:value="form.reload_path" placeholder="例如 /config/mihomo/config.yaml" clearable />
      </NFormItem>
      <p class="muted">通过控制器重载时，填写 Mihomo 实际读取的启动文件路径。</p>
      <NAlert v-if="error" type="error" class="text-break">{{ error }}</NAlert>
      <NSpace justify="end">
        <NButton :disabled="busy" @click="emit('close', changed)">{{ changed ? '关闭' : '取消' }}</NButton>
        <NButton type="primary" attr-type="submit" :loading="operation === 'save'" :disabled="busy">保存实例</NButton>
      </NSpace>
    </NForm>
    <template v-if="editing">
      <template v-if="editing.managed">
        <NDivider title-placement="left">模板管理</NDivider>
        <NButton :disabled="busy || !writable" @click="emit('close', changed, 'template')"
          >更新模板 / 导入自定义模板</NButton
        >
      </template>
      <NDivider title-placement="left">危险操作</NDivider>
      <NSpace v-if="locked">
        <NButton
          v-if="editing.backup_path && writable"
          type="error"
          secondary
          :disabled="busy"
          @click="emit('close', changed, 'rollback')"
          >回滚上一版</NButton
        >
        <NButton
          v-if="editing.original_path"
          type="error"
          secondary
          :disabled="busy || !writable"
          @click="emit('close', changed, 'restore')"
          >恢复接管前原文件</NButton
        >
        <NButton type="error" secondary :disabled="busy" @click="emit('close', changed, 'exit')">退出管理</NButton>
      </NSpace>
      <NPopconfirm v-else :positive-button-props="{ type: 'error' }" @positive-click="remove">
        <template #trigger
          ><NButton type="error" secondary :loading="operation === 'remove'" :disabled="busy"
            >删除实例</NButton
          ></template
        >
        <span class="text-break">仅移除「{{ editing.name }}」的连接，保留配置文件和备份。确认删除？</span>
      </NPopconfirm>
    </template>
  </NModal>
  <FilePickerDialog
    v-model:show="picking"
    mode="file"
    title="选择本地启动文件"
    :initial-path="directory"
    @select="form.config_path = $event"
  />
</template>

<style scoped>
.field-action {
  margin-left: 8px;
}
</style>
