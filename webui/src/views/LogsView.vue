<!-- 日志页读取进程内最近日志，并提供卡片与纯文本两种只读视图。 -->
<script setup lang="ts">
import { Copy, Pause, Play, RefreshCw, Search } from '@lucide/vue';
import { NButton, NCard, NEmpty, NIcon, NInput, NRadioButton, NRadioGroup, NSelect, NTag } from 'naive-ui';
import { computed, nextTick, onBeforeUnmount, onMounted, ref, shallowRef, useTemplateRef, watch } from 'vue';
import type { LogEntry, LogSnapshot } from '../types';

type LogViewMode = 'cards' | 'text';
type LogLevelKind = 'debug' | 'info' | 'warn' | 'error';
type ConnectionState = 'connecting' | 'live' | 'reconnecting';
type DisplayEntry = LogEntry & { id: number };
type LogBuffer = Omit<LogSnapshot, 'items'> & { items: DisplayEntry[] };

const viewModeStorageKey = 'nexusbridge.logs.view-mode';
const limitOptions = [200, 500, 1000, 2000].map((value) => ({ label: `最近 ${value} 条`, value }));

const levelOptions = [
  { label: '全部', value: 'all' },
  ...['ERROR', 'WARN', 'INFO', 'DEBUG'].map((label) => ({ label, value: label.toLowerCase() })),
];
const level = ref<LogLevelKind | 'all'>('all');
const keyword = ref('');
const snapshot = shallowRef<LogBuffer>({ items: [], total: 0, capacity: 2000 });
const frozen = shallowRef<LogBuffer | null>(null);
const visible = computed(() => frozen.value ?? snapshot.value);
const pendingCount = ref(0);
const panel = useTemplateRef('panel');
const copyFeedback = ref('');
let copyTimer: number | undefined;
let nextID = 0;
const viewMode = ref<LogViewMode>(storedViewMode());
const limit = ref(500);
const ready = ref(false);
const connectionState = ref<ConnectionState>('connecting');
let logSource: EventSource | undefined;

const entries = computed(() => {
  const query = keyword.value.trim().toLowerCase();
  return visible.value.items.filter(
    (entry) =>
      (level.value === 'all' || levelKind(entry.level) === level.value) &&
      (!query || entry.text.toLowerCase().includes(query)),
  );
});
const connectionLabel = computed(() => {
  if (connectionState.value === 'live') return '实时连接';
  if (connectionState.value === 'reconnecting') return '正在重连';
  return '正在连接';
});

function storedViewMode(): LogViewMode {
  try {
    return window.localStorage.getItem(viewModeStorageKey) === 'text' ? 'text' : 'cards';
  } catch {
    return 'cards';
  }
}

function persistViewMode(mode: LogViewMode) {
  try {
    window.localStorage.setItem(viewModeStorageKey, mode);
  } catch {
    // 浏览器禁用本地存储时仍允许本次会话切换视图。
  }
}

function levelKind(level: string): LogLevelKind {
  const normalized = level.toUpperCase();
  if (normalized.startsWith('ERROR')) return 'error';
  if (normalized.startsWith('WARN')) return 'warn';
  if (normalized.startsWith('DEBUG')) return 'debug';
  return 'info';
}

function tagType(level: string): 'default' | 'info' | 'warning' | 'error' {
  switch (levelKind(level)) {
    case 'error':
      return 'error';
    case 'warn':
      return 'warning';
    case 'debug':
      return 'default';
    default:
      return 'info';
  }
}

function parseEvent<T>(event: Event): T | undefined {
  try {
    return JSON.parse((event as MessageEvent<string>).data) as T;
  } catch {
    return undefined;
  }
}

function identify(entry: LogEntry): DisplayEntry {
  return { ...entry, id: ++nextID };
}

// SSE 重连先重发最近日志。复用连续重叠的行，避免重建选区或把旧日志计入暂停后的新增数。
function receiveSnapshot(next: LogSnapshot) {
  const previous = snapshot.value.items;
  const added = Math.max(0, next.total - snapshot.value.total);
  let overlap = Math.min(previous.length, Math.max(0, next.items.length - added));
  while (overlap > 0) {
    const start = previous.length - overlap;
    if (
      previous[start].text === next.items[0].text &&
      previous.slice(start).every((entry, index) => entry.text === next.items[index].text)
    )
      break;
    overlap--;
  }
  const incoming = next.items.slice(overlap).map(identify);
  if (frozen.value) pendingCount.value += incoming.length;
  snapshot.value = { ...next, items: previous.slice(previous.length - overlap).concat(incoming) };
}

function togglePause() {
  frozen.value = frozen.value ? null : snapshot.value;
  pendingCount.value = 0;
}

async function copyLogs() {
  const text = entries.value.map((entry) => entry.text).join('\n');
  try {
    if (navigator.clipboard) {
      await navigator.clipboard.writeText(text);
    } else {
      // 局域网 HTTP 页面可能没有 Clipboard API。
      const input = document.createElement('textarea');
      input.value = text;
      input.style.position = 'fixed';
      document.body.append(input);
      try {
        input.select();
        if (!document.execCommand('copy')) throw new Error();
      } finally {
        input.remove();
      }
    }
    copyFeedback.value = '已复制';
  } catch {
    copyFeedback.value = '复制失败，请手动选择日志复制';
  }
  window.clearTimeout(copyTimer);
  copyTimer = window.setTimeout(() => (copyFeedback.value = ''), 3000);
}

function connectLogStream() {
  logSource?.close();
  connectionState.value = 'connecting';
  const source = new EventSource(`/api/logs/stream?limit=${limit.value}`);
  logSource = source;
  source.onopen = () => {
    if (logSource !== source) return;
    connectionState.value = 'live';
  };
  source.onerror = () => {
    if (logSource !== source) return;
    connectionState.value = 'reconnecting';
  };
  source.addEventListener('snapshot', (event) => {
    if (logSource !== source) return;
    const next = parseEvent<LogSnapshot>(event);
    if (!next) return;
    receiveSnapshot(next);
    ready.value = true;
  });
  source.addEventListener('log', (event) => {
    if (logSource !== source) return;
    const entry = parseEvent<LogEntry>(event);
    if (!entry) return;
    const items = [...snapshot.value.items, identify(entry)].slice(-limit.value);
    if (frozen.value) pendingCount.value++;
    snapshot.value = {
      items,
      total: Math.min(snapshot.value.capacity, snapshot.value.total + 1),
      capacity: snapshot.value.capacity,
    };
    ready.value = true;
  });
}

function closeLogStream() {
  if (logSource) {
    logSource.close();
    logSource = undefined;
  }
}

watch(viewMode, persistViewMode);
watch(limit, connectLogStream);
// 更新 DOM 前判断是否贴底，向上翻阅时保留当前位置。
watch([entries, viewMode, level, keyword], async ([, mode, kind, query], [, oldMode, oldKind, oldQuery]) => {
  const el = panel.value;
  const reset = mode !== oldMode || kind !== oldKind || query !== oldQuery;
  if (!reset && el && el.scrollHeight - el.scrollTop - el.clientHeight > 4) return;
  await nextTick();
  if (panel.value) panel.value.scrollTop = panel.value.scrollHeight;
});

onMounted(connectLogStream);
onBeforeUnmount(() => {
  closeLogStream();
  window.clearTimeout(copyTimer);
});
</script>

<template>
  <section class="view-stack logs-view">
    <NCard :bordered="false" size="small" class="logs-toolbar-card">
      <div class="logs-controls">
        <NRadioGroup v-model:value="viewMode" size="small" aria-label="日志视图">
          <NRadioButton value="cards">卡片消息</NRadioButton>
          <NRadioButton value="text">纯文本</NRadioButton>
        </NRadioGroup>
        <NSelect
          v-model:value="limit"
          class="log-limit"
          :options="limitOptions"
          :disabled="!!frozen"
          size="small"
          aria-label="日志条数"
        />
        <NSelect v-model:value="level" class="log-level" :options="levelOptions" size="small" aria-label="日志级别" />
        <NInput
          v-model:value="keyword"
          class="log-search"
          size="small"
          placeholder="筛选日志关键词"
          :input-props="{ 'aria-label': '日志关键词' }"
          clearable
        >
          <template #prefix><NIcon :component="Search" /></template>
        </NInput>
        <NButton size="small" :disabled="!ready" @click="togglePause">
          <template #icon><NIcon :component="frozen ? Play : Pause" /></template>
          {{ frozen ? '继续推送' : '暂停推送' }}
        </NButton>
        <NButton v-if="viewMode === 'text'" size="small" :disabled="!entries.length" @click="copyLogs">
          <template #icon><NIcon :component="Copy" /></template>
          复制日志
        </NButton>
      </div>
      <div class="logs-status muted">
        <NTag :type="connectionState === 'live' ? 'success' : 'warning'" size="small">{{ connectionLabel }}</NTag>
        <NButton v-if="connectionState === 'reconnecting'" size="small" @click="connectLogStream">
          <template #icon><NIcon :component="RefreshCw" /></template>
          重新连接
        </NButton>
        <span v-if="frozen">已暂停 · 新增 {{ pendingCount }} 条</span>
        <span v-if="copyFeedback" role="status">{{ copyFeedback }}</span>
        <span class="logs-summary"
          >显示 {{ entries.length }} 条，缓冲区 {{ visible.total }}/{{ visible.capacity }} 条 · 最新在下</span
        >
      </div>
    </NCard>

    <NEmpty
      v-if="!entries.length"
      :description="!ready ? connectionLabel : visible.items.length ? '没有符合筛选条件的日志' : '当前还没有运行日志'"
    />
    <div
      v-else
      ref="panel"
      v-memo="[entries, viewMode]"
      :key="viewMode"
      class="log-panel"
      :class="viewMode === 'cards' ? 'log-card-list' : 'log-text-panel'"
      role="log"
      :aria-label="viewMode === 'cards' ? '运行日志卡片' : '运行日志纯文本'"
      tabindex="0"
    >
      <template v-if="viewMode === 'cards'">
        <article v-for="entry in entries" :key="entry.id" class="log-message-card">
          <header>
            <time>{{ entry.timestamp }}</time>
            <NTag :type="tagType(entry.level)" size="small">{{ entry.level }}</NTag>
            <strong>{{ entry.module }}</strong>
          </header>
          <p>{{ entry.message }}</p>
          <div v-if="entry.fields.length" class="log-fields">
            <code v-for="field in entry.fields" :key="field">{{ field }}</code>
          </div>
        </article>
      </template>
      <template v-else>
        <div
          v-for="entry in entries"
          :key="entry.id"
          class="log-text-line"
          :class="`log-level-${levelKind(entry.level)}`"
        >
          {{ entry.text }}
        </div>
      </template>
    </div>
  </section>
</template>

<style scoped>
.logs-view {
  min-width: 0;
  grid-template-columns: minmax(0, 1fr);
}

.logs-controls,
.logs-status,
.log-message-card header,
.log-fields {
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  gap: 8px 12px;
}

.logs-status {
  margin-top: 12px;
}

.logs-summary {
  margin-left: auto;
}

.log-limit {
  width: 128px;
}

.log-level {
  width: 104px;
}

.log-search {
  flex: 1 1 180px;
  min-width: 0;
}

.log-panel {
  min-width: 0;
  max-height: max(240px, calc(100dvh - 240px));
  overflow: auto;
  border: 1px solid #e4e7ec;
  border-radius: 8px;
  background: #fff;
}

.log-message-card {
  padding: 8px 14px;
  overflow-wrap: anywhere;
}

.log-message-card + .log-message-card {
  border-top: 1px solid #eef2f7;
}

.log-message-card header {
  color: #667085;
  font-size: 12px;
}

.log-message-card header strong {
  color: #344054;
}

.log-message-card p {
  margin: 4px 0 0;
  color: #101828;
}

.log-fields {
  margin-top: 4px;
  color: #475569;
  font-size: 12px;
}

.log-text-panel {
  padding: 12px 14px;
  color: #1e293b;
  background: #f8fafc;
  font-family: ui-monospace, SFMono-Regular, Menlo, Monaco, Consolas, 'Liberation Mono', monospace;
  font-size: 12px;
  line-height: 1.65;
}

.log-text-line {
  white-space: pre;
}

.log-level-debug {
  color: #667085;
}

.log-level-warn {
  color: #92400e;
}

.log-level-error {
  color: #b42318;
}

@media (max-width: 720px) {
  .logs-controls,
  .logs-status {
    gap: 8px;
  }

  .logs-summary {
    width: 100%;
    margin-left: 0;
  }

  .log-panel {
    max-height: max(240px, calc(100dvh - 340px));
  }
}
</style>
