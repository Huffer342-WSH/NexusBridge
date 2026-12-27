<!-- 原生图片查看器提供适应画布、缩放、重置和全屏。 -->
<script setup lang="ts">
import { Maximize, Minimize, Minus, Scan, Plus } from '@lucide/vue';
import { computed, onBeforeUnmount, onMounted, reactive, ref } from 'vue';
import { NButton, NIcon, NSpace, NTooltip } from 'naive-ui';

defineProps<{
  source: string;
  mimeType: string;
  name: string;
  poster?: string;
  title: string;
}>();

const emit = defineEmits<{
  error: [message: string];
  autoplayBlocked: [];
}>();

const host = ref<HTMLElement | null>(null);
const image = ref<HTMLImageElement | null>(null);
const fitWidth = ref(0);
const fitHeight = ref(0);
const viewportWidth = ref(0);
const viewportHeight = ref(0);
const zoomLevel = ref(1);
const pan = reactive({ x: 0, y: 0 });
const dragging = ref(false);
let resizeObserver: ResizeObserver | undefined;
let resizeFrame = 0;
const fullscreen = ref(false);
const fullscreenLabel = computed(() => (fullscreen.value ? '退出全屏' : '全屏'));
const pointers = new Map<number, { x: number; y: number }>();
let pinchDistance = 0;

const canPan = computed(
  () =>
    fitWidth.value * zoomLevel.value > viewportWidth.value + 1 ||
    fitHeight.value * zoomLevel.value > viewportHeight.value + 1,
);

const imageStyle = computed(() => ({
  width: `${fitWidth.value}px`,
  height: `${fitHeight.value}px`,
  left: `calc(50% + ${pan.x}px)`,
  top: `calc(50% + ${pan.y}px)`,
  transform: `translate(-50%, -50%) scale(${zoomLevel.value})`,
}));

function clampPan() {
  const maxX = Math.max(0, (fitWidth.value * zoomLevel.value - viewportWidth.value) / 2);
  const maxY = Math.max(0, (fitHeight.value * zoomLevel.value - viewportHeight.value) / 2);
  pan.x = Math.min(maxX, Math.max(-maxX, pan.x));
  pan.y = Math.min(maxY, Math.max(-maxY, pan.y));
}

function fitImage() {
  const hostElement = host.value;
  const imageElement = image.value;
  if (!hostElement || !imageElement?.naturalWidth || !imageElement.naturalHeight) return;

  viewportWidth.value = hostElement.clientWidth;
  viewportHeight.value = hostElement.clientHeight;
  const fitScale = Math.min(
    viewportWidth.value / imageElement.naturalWidth,
    viewportHeight.value / imageElement.naturalHeight,
    1,
  );
  fitWidth.value = imageElement.naturalWidth * fitScale;
  fitHeight.value = imageElement.naturalHeight * fitScale;
  clampPan();
}

function resetZoom() {
  zoomLevel.value = 1;
  pan.x = 0;
  pan.y = 0;
}

function toggleZoom() {
  const enlarge = zoomLevel.value === 1;
  resetZoom();
  if (enlarge) zoomLevel.value = 2;
}

function scheduleFit() {
  cancelAnimationFrame(resizeFrame);
  resizeFrame = requestAnimationFrame(fitImage);
}

function zoom(delta: number) {
  zoomLevel.value = Math.min(8, Math.max(0.25, Number((zoomLevel.value + delta).toFixed(2))));
  clampPan();
}

function handleWheel(event: WheelEvent) {
  if (!event.deltaY || (!event.ctrlKey && zoomLevel.value <= 1 && !fullscreen.value)) return;
  event.preventDefault();
  zoom(event.deltaY < 0 ? 0.2 : -0.2);
}

function distance() {
  const [a, b] = [...pointers.values()];
  return a && b ? Math.hypot(a.x - b.x, a.y - b.y) : 0;
}

function startPan(event: PointerEvent) {
  if (event.button !== 0 || pointers.size >= 2 || (event.pointerType === 'mouse' && !canPan.value)) return;
  pointers.set(event.pointerId, { x: event.clientX, y: event.clientY });
  pinchDistance = distance();
  dragging.value = canPan.value || pointers.size === 2;
  host.value?.setPointerCapture(event.pointerId);
}

function movePan(event: PointerEvent) {
  const point = pointers.get(event.pointerId);
  if (!point) return;
  const dx = event.clientX - point.x;
  const dy = event.clientY - point.y;
  point.x = event.clientX;
  point.y = event.clientY;
  if (pointers.size === 2) {
    const next = distance();
    if (pinchDistance && next) {
      const ratio = next / pinchDistance;
      zoomLevel.value = Math.min(8, Math.max(0.25, zoomLevel.value * ratio));
    }
    pinchDistance = next;
  } else if (canPan.value) {
    pan.x += dx;
    pan.y += dy;
  }
  clampPan();
}

function stopPan(event: PointerEvent) {
  pointers.delete(event.pointerId);
  dragging.value = pointers.size > 0 && canPan.value;
}

function syncFullscreen() {
  fullscreen.value = document.fullscreenElement === host.value;
  scheduleFit();
}

async function toggleFullscreen() {
  try {
    if (document.fullscreenElement === host.value) await document.exitFullscreen();
    else await host.value?.requestFullscreen();
  } catch {
    emit('error', '浏览器未允许切换全屏。');
  }
}

onMounted(() => {
  document.addEventListener('fullscreenchange', syncFullscreen);
  resizeObserver = new ResizeObserver(scheduleFit);
  if (host.value) resizeObserver.observe(host.value);
});

onBeforeUnmount(() => {
  document.removeEventListener('fullscreenchange', syncFullscreen);
  resizeObserver?.disconnect();
  cancelAnimationFrame(resizeFrame);
});
</script>

<template>
  <div
    ref="host"
    class="image-viewer"
    :class="{ 'is-pannable': canPan, 'is-dragging': dragging }"
    @wheel="handleWheel"
    @pointerdown="startPan"
    @pointermove="movePan"
    @pointerup="stopPan"
    @pointercancel="stopPan"
    @lostpointercapture="stopPan"
    @dblclick="toggleZoom"
  >
    <img
      ref="image"
      :src="source"
      :alt="title"
      :style="imageStyle"
      draggable="false"
      @load="fitImage"
      @error="emit('error', '浏览器无法加载或解码这个图片源文件')"
    />
    <NSpace class="image-viewer-controls" size="small" align="center" @pointerdown.stop @dblclick.stop>
      <NTooltip :to="fullscreen && host ? host : undefined"
        ><template #trigger
          ><NButton quaternary text-color="#ffffff" aria-label="缩小" @click="zoom(-0.25)">
            <template #icon><NIcon :component="Minus" /></template> </NButton></template
        >缩小</NTooltip
      >
      <span class="image-viewer-zoom">{{ Math.round(zoomLevel * 100) }}%</span>
      <NTooltip :to="fullscreen && host ? host : undefined"
        ><template #trigger
          ><NButton quaternary text-color="#ffffff" aria-label="适应画布" @click="resetZoom">
            <template #icon><NIcon :component="Scan" /></template> </NButton></template
        >适应画布</NTooltip
      >
      <NTooltip :to="fullscreen && host ? host : undefined"
        ><template #trigger
          ><NButton quaternary text-color="#ffffff" aria-label="放大" @click="zoom(0.25)">
            <template #icon><NIcon :component="Plus" /></template> </NButton></template
        >放大</NTooltip
      >
      <NTooltip :to="fullscreen && host ? host : undefined"
        ><template #trigger
          ><NButton quaternary text-color="#ffffff" :aria-label="fullscreenLabel" @click="toggleFullscreen">
            <template #icon><NIcon :component="fullscreen ? Minimize : Maximize" /></template> </NButton></template
        >{{ fullscreenLabel }}</NTooltip
      >
    </NSpace>
  </div>
</template>

<style scoped>
.image-viewer {
  position: relative;
  isolation: isolate;
  width: 100%;
  height: 100%;
  overflow: hidden;
  contain: layout paint;
  background: #020617;
  cursor: default;
  touch-action: none;
  user-select: none;
}

.image-viewer.is-pannable {
  cursor: grab;
}

.image-viewer.is-dragging {
  cursor: grabbing;
}

.image-viewer img {
  position: absolute;
  display: block;
  max-width: none;
  max-height: none;
  pointer-events: none;
  object-fit: fill;
  transition:
    left 80ms ease-out,
    top 80ms ease-out,
    transform 120ms ease;
  transform-origin: center;
  will-change: left, top, transform;
}

.image-viewer.is-dragging img {
  transition: none;
}

.image-viewer-controls {
  position: absolute;
  right: 16px;
  bottom: 16px;
  max-width: calc(100% - 32px);
  padding: 6px;
  border-radius: 8px;
  background: rgba(15, 23, 42, 0.92);
  cursor: default;
}

.image-viewer-zoom {
  min-width: 44px;
  color: rgba(255, 255, 255, 0.88);
  font-size: 12px;
  font-variant-numeric: tabular-nums;
  text-align: center;
}

@media (max-width: 720px) {
  .image-viewer-controls {
    right: 10px;
    bottom: 10px;
    max-width: calc(100% - 20px);
  }
}
</style>
