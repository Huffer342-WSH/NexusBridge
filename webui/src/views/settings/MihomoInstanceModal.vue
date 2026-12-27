<script setup lang="ts">
import { computed, ref } from 'vue';
import { NAlert, NButton, NDivider, NForm, NFormItem, NInput, NModal, NPopconfirm, NSpace } from 'naive-ui';
import { api } from '../../api';
import type { MihomoAction, MihomoConnection, MihomoInstance } from '../../types';

const props = defineProps<{ instance?: MihomoInstance; defaultPath: string; writable: boolean }>();
const emit = defineEmits<{
  close: [];
  saved: [id: string, message: string];
  preview: [action: MihomoAction];
}>();
const editing = ref(props.instance);
const form = ref<MihomoConnection>(connection(props.instance));
const secret = ref('');
const error = ref('');
const result = ref('');
const busy = ref(false);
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

function switchForm(v?: MihomoInstance) {
  editing.value = v;
  form.value = connection(v);
  secret.value = error.value = result.value = '';
}

async function run(action: () => Promise<void>) {
  if (busy.value) return;
  busy.value = true;
  result.value = error.value = '';
  try {
    await action();
  } catch (cause) {
    error.value = cause instanceof Error ? cause.message : '实例操作失败';
  } finally {
    busy.value = false;
  }
}

function probe() {
  void run(async () => {
    const v = await api.probeMihomo(editing.value?.id ?? '', form.value.controller.trim());
    if (v.status === 'configure_controller') throw new Error('7890 是代理端口，请使用控制端口（通常为 9090）。');
    form.value.controller = v.address;
    result.value =
      v.status === 'connected'
        ? `已连接 · ${v.version}`
        : bound.value
          ? '控制器需要认证，请确认地址后授权。'
          : '控制器需要认证，请先保存实例，再授权密钥。';
  });
}

function authorize() {
  const v = editing.value;
  if (!v || !bound.value || !secret.value) return;
  void run(async () => {
    try {
      await api.authorizeMihomo(v.id, v.controller, secret.value);
      emit('saved', v.id, '控制器授权成功');
    } finally {
      secret.value = '';
    }
  });
}

function save() {
  void run(async () => {
    const v = await api.saveMihomoInstance(editing.value?.id ?? '', {
      name: form.value.name.trim(),
      controller: form.value.controller.trim(),
      panel: form.value.panel.trim(),
      config_path: form.value.config_path.trim(),
      reload_path: form.value.reload_path.trim(),
    });
    emit('saved', v.id, '实例已保存');
  });
}

function remove() {
  void run(async () => {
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
    :close-on-esc="!busy"
    @update:show="emit('close')"
  >
    <NSpace v-if="instance" justify="end">
      <NButton size="small" :disabled="busy" @click="switchForm(editing ? undefined : instance)">
        {{ editing ? '新建实例' : '返回当前实例' }}
      </NButton>
    </NSpace>
    <NForm :disabled="busy" label-placement="top" @submit.prevent="save">
      <NFormItem label="实例名称" required>
        <NInput v-model:value="form.name" placeholder="实例名称" />
      </NFormItem>
      <NFormItem label="控制器主机和端口" :show-feedback="false">
        <NInput
          v-model:value="form.controller"
          placeholder="主机:控制端口，例如 127.0.0.1:9090"
          clearable
          @update:value="result = secret = ''"
        />
        <NButton class="probe" :disabled="busy" @click="probe">测试连接</NButton>
      </NFormItem>
      <p class="muted">
        支持 HTTP(S)。留空测试时优先识别已保存的地址或启动文件，再尝试本机 9090。只管理文件时请留空保存。
      </p>
      <NAlert v-if="result" type="info">{{ result }}</NAlert>
      <NAlert v-if="editing?.controller && !bound" type="warning">保存新的控制器地址会清除旧授权。</NAlert>
      <template v-if="bound && editing">
        <NFormItem :label="editing.has_secret ? '更换控制器密钥' : '控制器密钥'" :show-feedback="false">
          <NInput
            v-model:value="secret"
            type="password"
            autocomplete="new-password"
            placeholder="仅提交至已确认的控制器"
          />
          <NPopconfirm :positive-button-props="{ type: 'primary' }" @positive-click="authorize">
            <template #trigger><NButton class="probe" :disabled="!secret || busy">授权密钥</NButton></template>
            <span class="text-break">确认向 {{ editing.controller }} 验证密钥？</span>
          </NPopconfirm>
        </NFormItem>
        <p class="muted">授权仅更新密钥，其他设置请单独保存。</p>
      </template>
      <NFormItem label="浏览器面板地址">
        <NInput v-model:value="form.panel" placeholder="https://panel.example.com/ui/" clearable />
      </NFormItem>
      <NFormItem label="本地启动文件路径" :show-feedback="false">
        <NInput
          v-model:value="form.config_path"
          :input-props="{ 'aria-label': '本地启动文件路径' }"
          :disabled="locked || busy"
          :placeholder="defaultPath"
          clearable
        />
      </NFormItem>
      <p class="muted text-break">
        {{
          locked
            ? '退出管理后才可更换启动文件。'
            : '仅连接远端控制器时，请清空本地路径。共享配置时需挂载启动文件的父目录并允许写入。'
        }}
      </p>
      <NFormItem label="对端重载路径" :show-feedback="false">
        <NInput v-model:value="form.reload_path" placeholder="例如 /config/mihomo/config.yaml" clearable />
      </NFormItem>
      <p class="muted">连接控制器后，写入前需填写 Mihomo 实际读取的启动路径。</p>
      <NAlert v-if="error" type="error" class="text-break">{{ error }}</NAlert>
      <NSpace justify="end" class="actions">
        <NButton :disabled="busy" @click="emit('close')">取消</NButton>
        <NButton type="primary" attr-type="submit" :loading="busy" :disabled="!!secret">保存实例</NButton>
      </NSpace>
    </NForm>
    <template v-if="editing">
      <NDivider />
      <NSpace v-if="locked">
        <NButton v-if="editing.managed" :disabled="busy || !writable" @click="emit('preview', 'template')"
          >更新模板 / 导入自定义模板</NButton
        >
        <NButton
          v-if="editing.backup_path && writable"
          type="error"
          secondary
          :disabled="busy"
          @click="emit('preview', 'rollback')"
          >回滚上一版</NButton
        >
        <NButton
          v-if="editing.original_path"
          type="error"
          secondary
          :disabled="busy || !writable"
          @click="emit('preview', 'restore')"
          >恢复接管前原文件</NButton
        >
        <NButton type="error" secondary :disabled="busy" @click="emit('preview', 'exit')">退出管理</NButton>
      </NSpace>
      <NPopconfirm v-else :positive-button-props="{ type: 'error' }" @positive-click="remove">
        <template #trigger><NButton type="error" secondary :disabled="busy">删除实例</NButton></template>
        <span class="text-break">仅移除「{{ editing.name }}」的连接，保留配置文件和备份。确认删除？</span>
      </NPopconfirm>
    </template>
  </NModal>
</template>

<style scoped>
.probe {
  margin-left: 8px;
}
.actions {
  margin-top: 16px;
}
</style>
