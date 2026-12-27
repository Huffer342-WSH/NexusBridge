<script setup lang="ts">
import { Network, RotateCcw } from '@lucide/vue';
import { NButton, NCard, NForm, NFormItem, NIcon, NInput, NPopconfirm, NRadio, NRadioGroup } from 'naive-ui';
import type { NetworkConfig } from '../../types';

defineProps<{
  config: NetworkConfig;
  saving?: boolean;
}>();

const emit = defineEmits<{
  update: [patch: Partial<NetworkConfig>];
  save: [];
}>();

const defaultNoProxy = `localhost
127.*
192.168.*
10.*
172.16.*
172.17.*
172.18.*
172.19.*
172.20.*
172.21.*
172.22.*
172.23.*
172.24.*
172.25.*
172.26.*
172.27.*
172.28.*
172.29.*
172.30.*
172.31.*
dl.steam.clngaa.com
st.dl.eccdnx.com
*.bilibili.com
*.bilivideo.com
*yuanshen.com
ug.local`;
</script>

<template>
  <section class="view-stack">
    <NCard :bordered="false">
      <NForm :disabled="saving" class="settings-form" :show-feedback="false" @submit.prevent="emit('save')">
        <NFormItem label="代理模式">
          <NRadioGroup
            :value="config.mode"
            name="network-proxy-mode"
            @update:value="(value) => emit('update', { mode: value as NetworkConfig['mode'] })"
          >
            <NRadio value="system">系统代理</NRadio>
            <NRadio value="manual">手动代理</NRadio>
            <NRadio value="direct">直连</NRadio>
          </NRadioGroup>
        </NFormItem>
        <p class="muted">代理设置适用于站点、封面和模板请求，qBittorrent 地址会自动直连。</p>
        <NFormItem v-if="config.mode === 'manual'" label="代理地址">
          <NInput
            :value="config.proxy_url"
            placeholder="http://127.0.0.1:7890 或 socks5://127.0.0.1:7891"
            autocomplete="off"
            @update:value="(value) => emit('update', { proxy_url: value })"
          />
        </NFormItem>
        <div v-if="config.mode !== 'direct'" class="rules">
          <div class="rules-heading">
            <label for="no-proxy">NO_PROXY</label>
            <NPopconfirm
              positive-text="恢复默认"
              negative-text="取消"
              @positive-click="emit('update', { no_proxy: defaultNoProxy })"
            >
              <template #trigger>
                <NButton size="small" secondary :disabled="saving">
                  <template #icon><NIcon :component="RotateCcw" /></template>
                  恢复默认 NO_PROXY
                </NButton>
              </template>
              将覆盖当前直连规则，点击保存后生效。确定恢复默认规则吗？
            </NPopconfirm>
          </div>
          <NInput
            :value="config.no_proxy"
            :input-props="{ id: 'no-proxy' }"
            type="textarea"
            :autosize="{ minRows: 4, maxRows: 10 }"
            placeholder="一行一项，例如 192.168.*"
            @update:value="(value) => emit('update', { no_proxy: value })"
          />
        </div>
        <NButton type="primary" attr-type="submit" :loading="saving">
          <template #icon>
            <NIcon :component="Network" />
          </template>
          保存网络设置
        </NButton>
      </NForm>
    </NCard>
  </section>
</template>

<style scoped>
.rules {
  display: grid;
  gap: 8px;
}
.rules-heading {
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  justify-content: space-between;
  gap: 8px;
}
</style>
