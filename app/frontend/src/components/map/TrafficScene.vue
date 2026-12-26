<script lang="ts" setup>
import { computed, nextTick, onMounted, onUnmounted, ref, shallowRef, watch } from 'vue';
import GroupIcon from '../GroupIcon.vue';
import HopCard from './HopCard.vue';
import type { CountryShare, View } from './model';
import { Scene } from './scene';
import type { Insets, Mode, Pin } from './scene';
import { fmtRate } from './types';

// The stage of the map: the canvas, the labels over it and the pointer.
const props = defineProps<{
  view: View;
  mode: Mode;
  countries: CountryShare[];
  insets: Insets;
  lit: Set<string> | null; // rows to highlight
  picked: Set<string> | null; // rows to look at
  time: number; // ms, for day and night
}>();
const emit = defineEmits<{
  (e: 'hover', rows: string[] | null): void;
  (e: 'pick', row: string | null): void;
}>();

const root = ref<HTMLElement | null>(null);
const canvas = ref<HTMLCanvasElement | null>(null);
const cardEl = ref<InstanceType<typeof HopCard> | null>(null);
const pins = shallowRef<Pin[]>([]);
const hidden = ref(0);
const room = ref(170);
const moved = ref(false); // the user turned the globe
const cardId = ref('');
const pointing = ref(false);
let scene: Scene | null = null;
let ro: ResizeObserver | null = null;
let mq: MediaQueryList | undefined;
const onMq = () => { if (scene) scene.reduced = !!mq?.matches; };

const card = computed(() => pins.value.find((p) => p.id === cardId.value) ?? null);
const names = computed(() => new Map(props.view.rows.map((r) => [r.id, r.name])));
const rates = computed(() => new Map(props.view.rows.map((r) => [r.id, r.rate])));
const cardApps = computed(() => [...new Set((card.value?.rows ?? []).map((id) => names.value.get(id) ?? '').filter(Boolean))]);

function setEl(id: string, el: unknown) {
  if (el) scene?.els.set(id, el as HTMLElement); else scene?.els.delete(id);
}
function resize() {
  const el = root.value;
  if (el && scene && el.clientWidth) scene.resize(el.clientWidth, el.clientHeight, props.insets);
}
function appSub(p: Pin): string {
  const what = p.row?.kind === 'leak' ? 'Leaking · ' : p.row?.kind === 'direct' && p.row.iface === 'direct' ? 'Direct · ' : '';
  return what + fmtRate(rates.value.get(p.rows[0]) ?? 0);
}

onMounted(() => {
  scene = new Scene(canvas.value!);
  scene.onPins = (p, n, r) => {
    pins.value = p;
    hidden.value = n;
    room.value = r;
    nextTick(() => scene?.measure());
  };
  scene.onManual = (m) => { moved.value = m; };
  mq = window.matchMedia('(prefers-reduced-motion: reduce)');
  mq.addEventListener('change', onMq);
  onMq();
  scene.setMode(props.mode);
  scene.time = props.time;
  resize();
  scene.setView(props.view, props.countries);
  scene.setFocus(props.picked, true);
  scene.start();
  ro = new ResizeObserver(resize);
  ro.observe(root.value!);
});
onUnmounted(() => { scene?.stop(); ro?.disconnect(); mq?.removeEventListener('change', onMq); });

watch(() => props.view, (v) => scene?.setView(v, props.countries));
watch(() => props.mode, (m) => { cardId.value = ''; scene?.setMode(m); });
watch(() => props.insets, resize);
watch(() => props.time, (t) => { if (scene) scene.time = t; });
watch(() => props.lit, (l) => scene?.setFocus(l, false));
watch(() => props.picked, (p) => { scene?.setFocus(p, true); scene?.setFocus(props.lit, false); });
watch([card, cardEl], () => {
  if (scene) scene.card = card.value && cardEl.value ? { id: card.value.id, el: cardEl.value.$el } : null;
}, { flush: 'post' });

// ---- pointer ----
let drag: { x: number; y: number; far: boolean } | null = null;
let over: string | null = null;
const at = (e: PointerEvent) => { const r = root.value!.getBoundingClientRect(); return [e.clientX - r.left, e.clientY - r.top] as const; };
function onDown(e: PointerEvent) {
  if (e.button !== 0) return;
  drag = { x: e.clientX, y: e.clientY, far: false };
  root.value!.setPointerCapture(e.pointerId);
}
function onMove(e: PointerEvent) {
  if (drag) {
    const dx = e.clientX - drag.x, dy = e.clientY - drag.y;
    if (!drag.far && Math.hypot(dx, dy) < 4) return;
    drag.far = true;
    drag.x = e.clientX; drag.y = e.clientY;
    scene?.drag(dx, dy);
    return;
  }
  if (e.target !== canvas.value) return;
  const hit = scene?.hit(...at(e)) ?? null;
  if (hit !== over) { over = hit; pointing.value = !!hit; emit('hover', hit ? [hit] : null); }
}
function onUp() {
  if (drag && !drag.far) { cardId.value = ''; emit('pick', over); }
  drag = null;
}
function onLeave() { if (!drag && over) { over = null; emit('hover', null); } }
function onWheel(e: WheelEvent) {
  if ((e.target as HTMLElement).closest('.card')) return;
  e.preventDefault();
  scene?.zoom(Math.exp(-e.deltaY * (e.ctrlKey ? 0.01 : 0.0015)));
}
function onPin(p: Pin) {
  if (p.row) { cardId.value = ''; emit('pick', p.row.id); } else cardId.value = cardId.value === p.id ? '' : p.id;
}
function offPin() { over = null; pointing.value = false; emit('hover', null); }
defineExpose({
  // closeCard reports whether there was one, so Esc closes one thing at a time.
  closeCard() { const had = !!cardId.value; cardId.value = ''; return had; },
});
</script>

<template>
  <div ref="root" class="stage" :class="{ flow: mode === 'flow', pointing }" :style="{ '--room': room + 'px' }" @wheel="onWheel"
       @pointermove="onMove" @pointerup="onUp" @pointercancel="onUp" @pointerleave="onLeave">
    <canvas ref="canvas" role="img" :aria-label="`Live traffic: ${view.rows.length} apps. The list beside it has the same data.`"
            @pointerdown="onDown" @dblclick="scene?.recenter()"></canvas>
    <button v-for="p in pins" :key="p.id" :ref="(el) => setEl(p.id, el)" class="pin"
            :class="[p.kind, p.state, p.row?.kind, { unsure: p.unsure, call: p.row?.call }]" :style="p.row ? { '--c': p.row.color } : undefined"
            :title="p.row ? p.row.name : undefined" @click="onPin(p)"
            @pointerenter="p.rows.length && emit('hover', p.rows)" @pointerleave="offPin">
      <template v-if="p.row">
        <GroupIcon v-if="p.row.icon" :groupKey="p.row.icon" :size="24" />
        <span v-else class="initial">{{ p.row.name.charAt(0) }}</span>
        <span class="text"><b>{{ p.title }}</b><span>{{ appSub(p) }}</span></span>
      </template>
      <template v-else><i></i><b>{{ p.title }}</b><span v-if="p.sub">{{ p.sub }}</span></template>
    </button>
    <HopCard v-if="card" ref="cardEl" :pin="card" :apps="cardApps" @close="cardId = ''" />
    <button v-if="moved && mode === 'globe'" class="recenter" :style="{ left: insets.l + 'px', top: insets.t + 'px' }"
            @click="scene?.recenter()">Show all paths</button>
    <span v-if="hidden && mode === 'flow'" class="more" :style="{ right: insets.r + 'px', bottom: insets.b - 4 + 'px' }">
      {{ hidden }} quieter {{ hidden === 1 ? 'app' : 'apps' }} in the list only
    </span>
  </div>
</template>

<style scoped>
.stage { position: absolute; inset: 0; overflow: hidden; touch-action: none; user-select: none; -webkit-user-select: none; }
canvas { position: absolute; inset: 0; width: 100%; height: 100%; cursor: grab; }
canvas:active { cursor: grabbing; }
.flow canvas { cursor: default; }
.pointing canvas { cursor: pointer; }
.pin {
  position: absolute; left: 0; top: 0; visibility: hidden;
  padding: 0; border: 0; background: none; text-align: left; white-space: nowrap;
  font-size: 12px; line-height: 1.3; will-change: transform; transition: opacity 0.2s;
}
.pin.dimmed { opacity: 0.18; }
.pin:focus-visible { outline: 2px solid var(--accent); outline-offset: 2px; }
.pin.moving { opacity: 0; }
.pin b { color: var(--text); font-weight: 600; max-width: min(150px, var(--room)); overflow: hidden; text-overflow: ellipsis; }
.pin span { color: var(--text-dim); font-variant-numeric: tabular-nums; }
.you, .server {
  display: grid; grid-template-columns: 8px auto; column-gap: 7px; align-items: center;
  padding: 3px 9px 3px 7px; border: 1px solid #3a3a49; border-radius: 8px; background: rgba(20, 20, 27, 0.9);
}
.you > i, .server > i { width: 8px; height: 8px; border-radius: 50%; background: var(--dot, #8d8da0); }
.you { --dot: #fff; }
.server.ok { --dot: var(--success); }
.server.flaky { --dot: var(--warn); border-color: var(--warn); }
.server.down { --dot: var(--danger); border-color: var(--danger); }
.server.unsure { border-style: dashed; }
.you > span, .server > span { grid-column: 2; max-width: var(--room); overflow: hidden; text-overflow: ellipsis; }
.server.flaky > span { color: var(--warn); }
.server.down > span { color: var(--danger); }
.app { display: flex; gap: 9px; align-items: center; }
.app :deep(img), .app :deep(.placeholder), .initial { box-shadow: 0 0 0 2px #121216, 0 0 0 4px var(--c), 0 4px 14px rgba(0, 0, 0, 0.65) !important; border-radius: 24% !important; }
.pin .initial {
  display: grid; place-items: center; width: 24px; height: 24px; background: #3a3d4c;
  color: #fff; font-weight: 700; text-transform: uppercase;
}
.app .text { display: none; }
.flow .app .text { display: grid; max-width: 104px; }
.flow .app .text > * { overflow: hidden; text-overflow: ellipsis; }
@media (min-width: 1400px) { .flow .app .text { max-width: 146px; } }
.app.leak::after {
  content: '!'; position: absolute; left: 17px; top: -8px; width: 16px; height: 16px; border-radius: 50%;
  background: var(--warn); color: #231a00; font-weight: 800; line-height: 16px; text-align: center;
}
.app.call::after {
  content: ''; position: absolute; left: 17px; top: -8px; width: 16px; height: 16px; border-radius: 50%;
  background: #fff url("data:image/svg+xml,%3Csvg xmlns='http://www.w3.org/2000/svg' viewBox='0 0 24 24'%3E%3Cpath fill='%23121216' d='M6.6 10.8a15 15 0 0 0 6.6 6.6l2.2-2.2a1 1 0 0 1 1-.25 11.4 11.4 0 0 0 3.6.57 1 1 0 0 1 1 1V20a1 1 0 0 1-1 1A17 17 0 0 1 3 4a1 1 0 0 1 1-1h3.5a1 1 0 0 1 1 1c0 1.25.2 2.45.57 3.57a1 1 0 0 1-.25 1z'/%3E%3C/svg%3E") center / 11px no-repeat;
}
.recenter { position: absolute; padding: 5px 11px; border-radius: 14px; font-size: 12px; background: rgba(26, 26, 34, 0.92); }
.more { position: absolute; font-size: 12px; color: var(--text-dim); pointer-events: none; }
@media (prefers-reduced-motion: reduce) { .pin { transition: none; } }
</style>
