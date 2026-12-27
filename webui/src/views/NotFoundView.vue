<!-- 未知前端地址的轻量回退页面。 -->
<script setup lang="ts">
import { NButton, NCard, NResult, NSpace } from 'naive-ui';
import { RouterLink, useRoute, useRouter } from 'vue-router';

const route = useRoute();
const router = useRouter();
</script>

<template>
  <div class="not-found">
    <NCard :bordered="false" class="not-found-card">
      <NResult status="404" title="页面不存在" :description="'无法识别的路径：' + route.fullPath">
        <template #footer>
          <NSpace justify="center">
            <NButton secondary @click="router.back()">返回上一页</NButton>
            <RouterLink v-slot="{ href, navigate }" to="/media" custom>
              <NButton tag="a" type="primary" :href="href" @click="navigate">返回站点</NButton>
            </RouterLink>
          </NSpace>
        </template>
      </NResult>
    </NCard>
  </div>
</template>

<style scoped>
.not-found {
  display: grid;
  place-items: center;
  min-height: 70vh;
}

.not-found-card {
  width: min(560px, 100%);
  overflow-wrap: anywhere;
}
</style>
