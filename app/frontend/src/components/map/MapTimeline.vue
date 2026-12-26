<script lang="ts" setup>
import { computed, onMounted, onUnmounted, ref, watch } from 'vue';
import { SPAN } from './model';
import type { Band } from './model';
import type { MapEvent } from './types';

// The last 30 minutes as one stacked stream, one colour per app. Drag to
// look at a moment; the map then shows where traffic went at that time.
const props = defineProps<{
  bands: Band[];
  times: number[]; // unix seconds of the samples behind the bands
  events: MapEvent[];
  now: number;
  when: number | null; // null = live
  playing: boolean;
  lit: Set<string> | null;
}>();
const emit = defineEmits<{ (e: 'seek', t: number | null): void; (e: 'play'): void }>();

const track = ref<HTMLElement | null>(null);
const canvas = ref<HTMLCanvasElement | null>(null);
const width = ref(0);
let ro: ResizeObserver | null = null;

const start = computed(() => props.now - SPAN);
const pct = (t: number) => Math.max(0, Math.min(1, (t - start.value) / SPAN)) * 100;
const at = computed(() => props.when ?? props.now);
const ago = (t: number) => { const m = Math.round((props.now - t) / 60); return m < 1 ? 'less than a minute ago' : `${m} min ago`; };

const SHOWN = 12; // bands with their own colour
const GAP = 30; // seconds without a sample: the daemon wasn't running

function draw() {
  const cv = canvas.value, w = width.value, h = cv?.clientHeight ?? 0;
  if (!cv || !w || !h) return;
  const dpr = Math.min(2, window.devicePixelRatio || 1);
  cv.width = w * dpr; cv.height = h * dpr;
  const cx = cv.getContext('2d')!;
  cx.scale(dpr, dpr);
  const n = props.times.length;
  if (n < 2) return;
  const smooth = (b: Band, i: number) => {
    let sum = 0, k = 0;
    for (let j = Math.max(0, i - 1); j <= Math.min(n - 1, i + 1); j++) if (Math.abs(props.times[j] - props.times[i]) < GAP) { sum += b.rates[j]; k++; }
    return sum / k;
  };
  const totals = props.times.map((_, i) => props.bands.reduce((a, b) => a + smooth(b, i), 0));
  const max = Math.max(50_000, ...totals);
  // Root scale: one big download shouldn't flatten everything else.
  const unit = totals.map((t) => (t > 0 ? (Math.sqrt(t / max) * (h - 14)) / t : 0));
  const base = new Array(n).fill(h);
  const rest: Band = { id: '', color: '#5c5c70', total: 0, rates: new Float64Array(n) };
  for (const b of props.bands.slice(SHOWN)) b.rates.forEach((v, i) => { rest.rates[i] += v; });
  for (const b of [...props.bands.slice(0, SHOWN), rest]) {
    const top = base.map((y, i) => y - smooth(b, i) * unit[i]);
    cx.fillStyle = b.color;
    cx.globalAlpha = props.lit && !props.lit.has(b.id) ? 0.16 : 0.78;
    for (let i = 0; i < n;) { // one shape per stretch without a gap
      let j = i;
      while (j + 1 < n && props.times[j + 1] - props.times[j] < GAP) j++;
      const x = (k: number) => (pct(props.times[k]) / 100) * w;
      cx.beginPath();
      cx.moveTo(x(i), base[i]);
      for (let k = i; k <= j; k++) cx.lineTo(x(k), top[k]);
      for (let k = j; k >= i; k--) cx.lineTo(x(k), base[k]);
      cx.fill();
      i = j + 1;
    }
    top.forEach((y, i) => { base[i] = y; });
  }
}

const TEXT: Record<string, (n: string) => string> = {
  down: (n) => `${n} down`,
  flaky: (n) => `${n} unstable`,
  up: (n) => `${n} back`,
  leak: (n) => `${n} leaking`,
  network: () => 'Network changed',
  power: (n) => ({ off: 'Turned off', 'blocks-only': 'Blocks only' }[n] ?? 'Turned on'),
};
const COLOR: Record<string, string> = { down: 'var(--danger)', flaky: 'var(--warn)', leak: 'var(--warn)', up: 'var(--success)' };
const WEIGHT = ['down', 'leak', 'power', 'network', 'flaky', 'up'];

// Every event gets a mark; its words only where they don't run into others.
const marks = computed(() => {
  const taken: [number, number][] = [];
  const out = props.events.filter((e) => e.at >= start.value && TEXT[e.kind]).map((e) => ({
    e, x: (pct(e.at) / 100) * width.value, text: TEXT[e.kind](e.name || ''), color: COLOR[e.kind] ?? 'var(--accent)', label: false, left: false,
  }));
  for (const m of [...out].sort((a, b) => WEIGHT.indexOf(a.e.kind) - WEIGHT.indexOf(b.e.kind) || b.e.at - a.e.at)) {
    const w = m.text.length * 6.6 + 14;
    for (const left of [false, true]) {
      const span: [number, number] = left ? [m.x - w, m.x] : [m.x, m.x + w];
      if (span[0] < 0 || span[1] > width.value || taken.some((t) => span[0] < t[1] && span[1] > t[0])) continue;
      m.label = true; m.left = left;
      taken.push(span);
      break;
    }
  }
  return out;
});

function seek(e: PointerEvent) {
  const r = track.value!.getBoundingClientRect();
  const t = start.value + SPAN * Math.max(0, Math.min(1, (e.clientX - r.left) / r.width));
  emit('seek', t > props.now - 8 ? null : t);
}
function onDown(e: PointerEvent) { track.value!.setPointerCapture(e.pointerId); seek(e); }
function onMove(e: PointerEvent) { if (track.value!.hasPointerCapture(e.pointerId)) seek(e); }
function onKey(e: KeyboardEvent) {
  const step = { ArrowLeft: -30, ArrowRight: 30, PageDown: -300, PageUp: 300 }[e.key];
  if (step) { const t = at.value + step; emit('seek', t > props.now - 8 ? null : Math.max(start.value, t)); }
  else if (e.key === 'Home') emit('seek', props.times[0] ?? null);
  else if (e.key === 'End') emit('seek', null);
  else return;
  e.preventDefault();
}

onMounted(() => {
  ro = new ResizeObserver(() => { width.value = track.value?.clientWidth ?? 0; draw(); });
  ro.observe(track.value!);
});
onUnmounted(() => ro?.disconnect());
watch([() => props.bands, () => props.now, () => props.lit], draw, { flush: 'post' });
</script>

<template>
  <div class="time">
    <button class="play" :aria-label="playing ? 'Pause' : 'Play the last 30 minutes'" :title="playing ? 'Pause' : 'Play the last 30 minutes'" @click="emit('play')">
      <svg v-if="playing" width="11" height="13" viewBox="0 0 11 13" aria-hidden="true"><path d="M0 0h4v13H0zM7 0h4v13H7z" /></svg>
      <svg v-else width="12" height="13" viewBox="0 0 12 13" aria-hidden="true"><path d="M1 0l11 6.500-11 6.500z" /></svg>
    </button>
    <div ref="track" class="track" role="slider" tabindex="0" aria-label="Time" :aria-valuemin="-30" :aria-valuemax="0"
         :aria-valuenow="Math.round((at - now) / 60)" :aria-valuetext="when === null ? 'Live' : ago(when)"
         @pointerdown="onDown" @pointermove="onMove" @keydown="onKey">
      <canvas ref="canvas"></canvas>
      <span v-for="(m, i) in marks" :key="i" class="mark" :class="{ left: m.left, bare: !m.label }" :title="`${m.text}, ${ago(m.e.at)}`"
            :style="{ left: m.x + 'px', '--k': m.color }">{{ m.label ? m.text : '' }}</span>
      <div class="head" :style="{ left: pct(at) + '%' }"></div>
      <div class="axis" aria-hidden="true"><span>30 min ago</span><span>20</span><span>10</span><span>Now</span></div>
    </div>
  </div>
</template>

<style scoped>
.time { display: flex; gap: 12px; align-items: center; height: 88px; padding: 8px 14px 8px 11px; }
.play { flex: none; width: 32px; height: 32px; padding: 0; border: 0; border-radius: 50%; background: #343443; display: grid; place-items: center; }
.play svg { fill: var(--text); }
.track { position: relative; flex: 1; min-width: 0; height: 100%; cursor: ew-resize; touch-action: none; user-select: none; -webkit-user-select: none; outline: none; border-radius: 6px; }
.track:focus-visible { box-shadow: 0 0 0 2px var(--accent); }
canvas { position: absolute; left: 0; top: 0; width: 100%; height: calc(100% - 16px); }
.mark { position: absolute; top: 0; height: calc(100% - 16px); padding-left: 6px; border-left: 2px solid var(--k); color: var(--k); font-size: 12px; line-height: 14px; white-space: nowrap; }
.mark.left { transform: translateX(-100%); padding: 0 6px 0 0; border-left: 0; border-right: 2px solid var(--k); }
.mark.bare { top: 17px; height: calc(100% - 33px); }
.head { position: absolute; top: 0; bottom: 14px; width: 2px; margin-left: -1px; background: #fff; pointer-events: none; }
.head::after { content: ''; position: absolute; left: -4px; bottom: -5px; width: 10px; height: 10px; border-radius: 50%; background: #fff; }
.axis { position: absolute; left: 0; right: 0; bottom: -2px; display: flex; justify-content: space-between; font-size: 12px; line-height: 14px; color: var(--text-dim); pointer-events: none; }
</style>
