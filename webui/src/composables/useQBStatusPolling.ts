/** qB 状态轮询模块根据连接状态和页面可见性调度增量同步。 */

import { onBeforeUnmount, onMounted, ref, watch, type Ref } from 'vue';
import { api } from '../api';
import type { QBPollResult, QBittorrentConfig } from '../types';

interface QBStatusPollingOptions {
  config: Ref<QBittorrentConfig>;
  isForeground: () => boolean;
  applyResult: (result: QBPollResult, refreshPage: boolean) => void;
}

/** 创建可暂停、可立即触发并自动退避的 qB 增量轮询器。 */
export function useQBStatusPolling(options: QBStatusPollingOptions) {
  const connected = ref<boolean | null>(null);
  const polling = ref(false);
  const ready = ref(false);
  let rid = 0;
  let timer: ReturnType<typeof setTimeout> | undefined;
  let pendingImmediate = false;
  let pendingRefresh = false;
  let channel: BroadcastChannel | undefined;
  let lastResume = -Infinity;
  let disposed = false;
  let lastURL = '';
  let lastCanPoll = false;
  let generation = 0;

  /** 判断当前配置是否允许发起自动同步。 */
  function canPoll() {
    return !disposed && options.config.value.auto_sync && Boolean(options.config.value.url.trim());
  }

  /** 返回当前连接和页面状态对应的下一次轮询延迟。 */
  function nextDelay() {
    const config = options.config.value;
    if (connected.value === false) return config.disconnected_sync_interval_seconds * 1000;
    if (document.hidden || !options.isForeground()) return config.inactive_sync_interval_seconds * 1000;
    return config.sync_interval_seconds * 1000;
  }

  /** 清理已有定时器。 */
  function clearTimer() {
    if (timer !== undefined) clearTimeout(timer);
    timer = undefined;
  }

  /** 安排下一次增量同步。 */
  function schedule() {
    clearTimer();
    if (!canPoll()) return;
    timer = setTimeout(() => void poll(), nextDelay());
  }

  /** 调用后端 qB 增量接口并应用匹配到的媒体状态。 */
  async function poll() {
    clearTimer();
    if (!canPoll()) return;
    if (polling.value) {
      pendingImmediate = true;
      return;
    }
    const pollGeneration = generation;
    const refreshPage = pendingRefresh;
    pendingRefresh = false;
    polling.value = true;
    try {
      const result = await api.pollQB(refreshPage ? 0 : rid);
      if (pollGeneration !== generation || pendingRefresh) return;
      rid = result.rid;
      connected.value = result.connected;
      options.applyResult(result, refreshPage);
      ready.value = true;
    } catch {
      if (pollGeneration !== generation) return;
      connected.value = false;
      rid = 0;
      pendingRefresh ||= refreshPage;
    } finally {
      polling.value = false;
      if (pendingImmediate) {
        pendingImmediate = false;
        void poll();
      } else {
        schedule();
      }
    }
  }

  /** 立即请求一次增量状态，可选择从完整响应重新开始。 */
  function trigger(reset = false) {
    if (reset) pendingRefresh = true;
    void poll();
  }

  /** 合并切换标签时连续触发的可见性和焦点事件。 */
  function resume() {
    if (document.hidden || !options.isForeground() || !canPoll()) return;
    const now = performance.now();
    if (now - lastResume < 250) return;
    lastResume = now;
    trigger(true);
  }

  function visibilityChanged() {
    if (document.hidden) schedule();
    else resume();
  }

  function taskChanged() {
    channel?.postMessage('changed');
    if (canPoll()) trigger(true);
  }

  /** 重置运行态就绪标记，并在允许自动同步时立即重新建立完整快照。 */
  function reset() {
    generation += 1;
    rid = 0;
    ready.value = false;
    lastURL = options.config.value.url.trim();
    lastCanPoll = canPoll();
    connected.value = lastURL ? null : false;
    clearTimer();
    if (canPoll()) trigger(true);
  }

  /** 显式全量同步成功后标记当前运行态可用于 progress 筛选。 */
  function markReady() {
    ready.value = true;
    connected.value = true;
  }

  /** 配置、页面或可见性变化后重新安排轮询。 */
  function restart() {
    const currentURL = options.config.value.url.trim();
    const urlChanged = currentURL !== lastURL;
    if (urlChanged) {
      generation += 1;
      rid = 0;
      connected.value = null;
      ready.value = false;
      lastURL = currentURL;
    }
    const allowed = canPoll();
    if (!allowed) {
      clearTimer();
      connected.value = options.config.value.url.trim() ? null : false;
      lastCanPoll = false;
      return;
    }
    if (urlChanged || !lastCanPoll) {
      lastCanPoll = true;
      trigger(true);
      return;
    }
    lastCanPoll = true;
    schedule();
  }

  watch(
    () => [
      options.config.value.url,
      options.config.value.auto_sync,
      options.config.value.sync_interval_seconds,
      options.config.value.inactive_sync_interval_seconds,
      options.config.value.disconnected_sync_interval_seconds,
    ],
    restart,
  );
  watch(options.isForeground, (foreground) => {
    if (foreground && !document.hidden) resume();
    else schedule();
  });

  onMounted(() => {
    document.addEventListener('visibilitychange', visibilityChanged);
    window.addEventListener('focus', resume);
    window.addEventListener('pageshow', resume);
    window.addEventListener('nexusbridge:qb-changed', taskChanged);
    if (typeof BroadcastChannel !== 'undefined') {
      channel = new BroadcastChannel('nexusbridge:qb');
      channel.onmessage = () => {
        if (canPoll() && !document.hidden && options.isForeground()) trigger(true);
      };
    }
    restart();
  });
  onBeforeUnmount(() => {
    disposed = true;
    generation++;
    clearTimer();
    channel?.close();
    document.removeEventListener('visibilitychange', visibilityChanged);
    window.removeEventListener('focus', resume);
    window.removeEventListener('pageshow', resume);
    window.removeEventListener('nexusbridge:qb-changed', taskChanged);
  });

  return { connected, polling, ready, trigger, reset, markReady };
}
