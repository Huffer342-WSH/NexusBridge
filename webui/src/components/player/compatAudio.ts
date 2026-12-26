import { api } from '../../api';
import type { PlaybackMedia } from '../../types';

// 每次只保留当前片段和下一段。所有调度都以原视频的时间轴为准。
export function attachCompatAudio(
  video: HTMLVideoElement,
  source: string,
  codec: PlaybackMedia['compat_audio_codec'],
  fail: (message: string) => void,
) {
  if (!codec) return;
  const native = { ac3: 'ac-3', eac3: 'ec-3', dts: 'dtsc', truehd: 'mlpa' }[codec];
  if (video.canPlayType(`audio/mp4; codecs="${native}"`)) return;
  if (!window.AudioContext) {
    fail('当前浏览器不支持兼容音频');
    return;
  }
  const ctx = new AudioContext({ sampleRate: 48000 });
  let markReady!: () => void;
  const ready = new Promise<void>((resolve) => {
    markReady = resolve;
  });
  const gain = ctx.createGain();
  gain.connect(ctx.destination);
  const events = new AbortController();
  const { signal } = events;
  const seconds = 12;
  const buffers = new Map<number, AudioBuffer>();
  const scheduled = new Map<number, AudioBufferSourceNode>();
  let pending: AbortController | undefined;
  let anchor = 0;
  let running = false;

  function volume() {
    gain.gain.value = video.muted ? 0 : video.volume;
  }
  function stop() {
    for (const node of scheduled.values()) node.stop();
    scheduled.clear();
  }
  function pause() {
    running = false;
    stop();
  }
  function seek() {
    pause();
    pending?.abort();
    pending = undefined;
  }
  function dispose() {
    markReady();
    events.abort();
    seek();
    void ctx.close();
  }
  async function load(start: number) {
    const request = new AbortController();
    pending = request;
    try {
      const bytes = await api.playbackAudio(source, start * 1000, request.signal);
      if (request.signal.aborted) return;
      const buffer = await ctx.decodeAudioData(bytes);
      if (!request.signal.aborted) {
        buffers.set(start, buffer);
        markReady();
      }
    } catch (error) {
      if (request.signal.aborted) return;
      dispose();
      fail(error instanceof Error ? error.message : '兼容音频解码失败');
    } finally {
      if (pending === request) pending = undefined;
    }
    sync();
  }
  function sync() {
    if (signal.aborted || video.seeking || video.ended) return;
    const time = video.currentTime;
    const start = Math.floor(time / seconds) * seconds;
    for (const key of buffers.keys()) {
      if (key < start || key > start + seconds) {
        buffers.delete(key);
        scheduled.get(key)?.stop();
        scheduled.delete(key);
      }
    }
    const rate = video.playbackRate;
    if (rate <= 0) return;
    const base = ctx.currentTime - time / rate;
    if (!scheduled.size || Math.abs(base - anchor) > 0.1) {
      stop();
      anchor = base;
    }
    for (const key of [start, start + seconds]) {
      if (key >= video.duration || (key > start && key - time > 5 * rate)) break;
      const buffer = buffers.get(key);
      if (!buffer) {
        if (!pending) void load(key);
        break;
      }
      if (!running || video.paused || ctx.state !== 'running' || scheduled.has(key)) continue;
      const when = anchor + key / rate;
      const offset = Math.max(0, (ctx.currentTime - when) * rate);
      if (offset >= buffer.duration) continue;
      const node = ctx.createBufferSource();
      node.buffer = buffer;
      node.playbackRate.value = rate;
      node.connect(gain);
      node.start(Math.max(ctx.currentTime, when), offset);
      scheduled.set(key, node);
    }
  }
  function resume() {
    if (ctx.state === 'suspended')
      void ctx
        .resume()
        .then(sync)
        .catch(() => {});
  }
  volume();
  video.addEventListener('volumechange', volume, { signal });
  video.addEventListener('seeking', seek, { signal });
  video.addEventListener('seeked', sync, { signal });
  video.addEventListener('timeupdate', sync, { signal });
  video.addEventListener(
    'ratechange',
    () => {
      stop();
      sync();
    },
    { signal },
  );
  video.addEventListener(
    'playing',
    () => {
      running = true;
      resume();
      sync();
    },
    { signal },
  );
  for (const event of ['pause', 'waiting', 'ended']) video.addEventListener(event, pause, { signal });
  for (const event of ['click', 'keydown']) document.addEventListener(event, resume, { signal });
  sync();
  return { dispose, ready, blocked: () => ctx.state === 'suspended' };
}
