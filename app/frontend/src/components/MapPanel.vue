<script lang="ts" setup>
import { computed, nextTick, onMounted, onUnmounted, ref, shallowRef, watch } from 'vue';
import { startPoll } from '../poll';
import { MapPaths, MapHistory, Leaks } from '../../wailsjs/go/main/App';
import { WindowFullscreen, WindowIsFullscreen, WindowUnfullscreen } from '../../wailsjs/runtime/runtime';
import MapSide from './map/MapSide.vue';
import MapTimeline from './map/MapTimeline.vue';
import TrafficScene from './map/TrafficScene.vue';
import { History, SPAN, Smoother, buildView, exitCountries, shares } from './map/model';
import type { Band, CountryShare, View } from './map/model';
import type { Insets, Mode } from './map/scene';
import type { Leak, MapEvent, MapFlow, MapHistoryResult, MapHop, MapResult } from './map/types';
import type { MockOptions } from './map/mock';

// Live traffic on a globe or as a flow diagram: which app goes through
// which server, and where that puts you. Data: map.paths every 2 s,
// leaks.list, and map.history for the last 30 minutes. It only shows
// things; nothing here changes a rule.
const emit = defineEmits<{ (e: 'draft-rule', pattern: string, iface: string): void }>();

// ---- data ----
const EMPTY: View = { rows: [], down: [], rate: 0, conns: 0 };
const view = shallowRef<View>(EMPTY);
const countries = shallowRef<CountryShare[]>([]);
const trails = shallowRef(new Map<string, number[]>());
const loaded = ref(false);
const error = ref('');
const cityData = ref(true);
const allDirect = ref(false); // em-wall is off or on blocks only
const now = ref(Date.now() / 1000);

const history = new History();
const past = shallowRef<{ bands: Band[]; times: number[]; events: MapEvent[] }>({ bands: [], times: [], events: [] });
const smoother = new Smoother();
let live: { result: MapResult; leaks: Leak[] } | null = null;
let you: MapHop | undefined;
let stops: (() => void)[] = [];
let seq = 0, polls = 0, fetches = 0;

// Dev-only sample data (map/mock.ts). The import.meta.env.DEV guard is
// folded at build time, so a production bundle never contains it.
const mock = ref<MockOptions | null>(null);
let mocks: typeof import('./map/mock') | null = null;

function saved<T>(key: string, fallback: T): T {
  try { const v = localStorage.getItem(key); return v === null ? fallback : (JSON.parse(v) as T); } catch { return fallback; }
}
const save = (key: string, v: unknown) => { try { localStorage.setItem(key, JSON.stringify(v)); } catch { /* storage unavailable */ } };
const mode = ref<Mode>(saved<Mode>('em-wall.map.view', 'globe') === 'flow' ? 'flow' : 'globe');
const showDirect = ref(saved('em-wall.map.direct', false));
// A call sent direct is em-wall's own doing (Settings → Calls), so it shows
// either way.
const shown = (f: MapFlow) => showDirect.value || !f.direct || !!f.call;
watch(mode, (m) => save('em-wall.map.view', m));

async function poll() {
  const mine = ++seq;
  try {
    const result: MapResult = mock.value && mocks ? mocks.mockPaths(mock.value, showDirect.value) : (await MapPaths(showDirect.value) as unknown as MapResult);
    let leaks = live?.leaks ?? [];
    if (polls++ % 3 === 0) { // the daemon rescans every 10 s at most
      if (mock.value && mocks) leaks = mocks.mockLeaks(mock.value);
      else { const l = await Leaks(); leaks = l.active ? ((l.leaks ?? []) as unknown as Leak[]) : []; }
    }
    if (mine !== seq) return;
    const direct = result.mode === 'direct';
    if (direct !== allDirect.value) { allDirect.value = direct; smoother.clear(); }
    live = { result: { ...result, flows: smoother.update(result.flows ?? [], Date.now()) }, leaks: direct ? [] : leaks };
    you = result.you;
    cityData.value = result.cityData;
    error.value = '';
  } catch (e: any) {
    if (mine !== seq) return;
    error.value = String(e?.message ?? e);
  }
  loaded.value = true;
  now.value = Date.now() / 1000;
  if (when.value === null) refresh();
}

async function pollHistory() {
  const whole = fetches++ % 6 === 0; // now and then everything: names and places may have changed
  try {
    const since = whole ? 0 : history.last;
    const r = mock.value && mocks ? mocks.mockHistory(mock.value, since) : ((await MapHistory(since)) as unknown as MapHistoryResult);
    history.merge(r, whole);
    past.value = { bands: history.bands(), times: history.samples.map((s) => s.at), events: [...history.events] };
  } catch { fetches = 0; /* no history: the timeline stays hidden */ }
}

// refresh rebuilds the picture for the moment shown.
function refresh() {
  if (when.value !== null) {
    const flows = history.flowsAt(when.value).filter(shown);
    view.value = buildView({ flows, down: history.downAt(when.value), you });
  } else if (live) {
    const flows = (live.result.flows ?? []).filter((f) => allDirect.value || shown(f));
    view.value = buildView({ flows, leaks: live.leaks, down: live.result.down ?? [], you, allDirect: allDirect.value });
    const next = new Map<string, number[]>();
    for (const r of view.value.rows) next.set(r.id, [...(trails.value.get(r.id) ?? []).slice(-22), r.rate]);
    trails.value = next;
  }
  countries.value = shares(view.value, you);
  if (country.value && !countries.value.some((c) => c.country === country.value)) country.value = '';
}

function toggleDirect() {
  showDirect.value = !showDirect.value;
  save('em-wall.map.direct', showDirect.value);
  refresh();
  void poll();
}

// ---- time ----
const when = ref<number | null>(null); // unix seconds, null = live
const playing = ref(false);
let player = 0;
const agoText = computed(() => {
  const m = Math.round((now.value - (when.value ?? now.value)) / 60);
  return m < 1 ? 'Less than a minute ago' : `${m} min ago`;
});
function seek(t: number | null) {
  when.value = t;
  refresh();
}
function pause() { playing.value = false; window.clearInterval(player); }
function togglePlay() {
  if (playing.value) { pause(); return; }
  if (when.value === null) seek(past.value.times[0] ?? null);
  playing.value = true;
  let last = performance.now();
  player = window.setInterval(() => { // half an hour in half a minute
    const ts = performance.now(), t = (when.value ?? now.value) + ((ts - last) / 1000) * 60;
    last = ts;
    if (t >= Date.now() / 1000 - 5) { pause(); seek(null); } else seek(t);
  }, 120);
}

// ---- what is highlighted ----
const hovered = shallowRef<Set<string> | null>(null);
const picked = ref<string | null>(null);
const country = ref('');
const chosen = computed<Set<string> | null>((old) => {
  const ids = picked.value ? [picked.value] : country.value ? view.value.rows.filter((r) => exitCountries(r).has(country.value)).map((r) => r.id) : null;
  // The same rows: the same set, so a poll doesn't turn the globe again.
  if (ids && old && ids.length === old.size && ids.every((i) => old.has(i))) return old;
  return ids ? new Set(ids) : null;
});
const lit = computed(() => hovered.value ?? chosen.value);
function onHover(rows: string[] | null) { hovered.value = rows ? new Set(rows) : null; }
function onPick(row: string | null) {
  hovered.value = null;
  picked.value = row && row !== picked.value ? row : null;
  if (!row) country.value = '';
}
function onCountry(c: string) { picked.value = null; country.value = c === country.value ? '' : c; }
// A pick goes when its row does; not while looking back, where rows come and go.
watch(view, (v) => { if (picked.value && when.value === null && !v.rows.some((r) => r.id === picked.value)) picked.value = null; });

// ---- layout ----
const root = ref<HTMLElement | null>(null);
const topEl = ref<HTMLElement | null>(null);
const side = ref<InstanceType<typeof MapSide> | null>(null);
const time = ref<InstanceType<typeof MapTimeline> | null>(null);
const scene = ref<InstanceType<typeof TrafficScene> | null>(null);
const insets = shallowRef<Insets>({ l: 14, t: 60, r: 330, b: 120 });
let ro: ResizeObserver | null = null;
// layout tells the scene which part of it nothing covers.
function layout() {
  const box = root.value?.getBoundingClientRect(), s = side.value?.$el?.getBoundingClientRect() as DOMRect | undefined;
  if (!box?.width || !s || !topEl.value) return;
  const below = s.left - box.left < 60; // narrow window: the list is under the map
  const t = (time.value?.$el as HTMLElement | undefined)?.getBoundingClientRect();
  const next = {
    l: 14, t: topEl.value.getBoundingClientRect().bottom - box.top + 10,
    r: below ? 14 : box.right - s.left + 10,
    b: box.bottom - (t?.top ?? (below ? s.top : box.bottom - 6)) + 10,
  };
  const o = insets.value;
  if (o.t !== next.t || o.r !== next.r || o.b !== next.b) insets.value = next;
}
const hasPast = computed(() => past.value.times.length > 1);
watch(hasPast, () => nextTick(layout));

// ---- full screen ----
// The map takes the whole window, and the window the whole screen. The
// window goes back only if it was us who enlarged it.
const full = ref(false);
let enlarged = 0; // when we did
async function enterFull() {
  full.value = true;
  try {
    if (!(await WindowIsFullscreen())) { enlarged = Date.now(); WindowFullscreen(); }
  } catch { /* not in the app window (dev in a browser) */ }
}
function leaveFull() {
  full.value = false;
  if (enlarged) WindowUnfullscreen();
  enlarged = 0;
}
// The green button and ⌃⌘F leave full screen without telling us.
async function onResize() {
  if (!enlarged || Date.now() - enlarged < 2000) return;
  try { if (!(await WindowIsFullscreen())) { enlarged = 0; full.value = false; } } catch { /* as above */ }
}

function onKey(e: KeyboardEvent) {
  const el = e.target as HTMLElement;
  if (e.metaKey || e.ctrlKey || e.altKey || el.closest?.('input, textarea, [contenteditable]')) return;
  if (document.querySelector('.tour-card, [role="dialog"][aria-modal="true"]')) return;
  if (e.key === 'f' || e.key === 'F') { if (full.value) leaveFull(); else void enterFull(); return; }
  if (e.key !== 'Escape') return;
  if (scene.value?.closeCard()) return;
  if (picked.value || country.value) { picked.value = null; country.value = ''; } else if (full.value) leaveFull();
}

onMounted(async () => {
  window.addEventListener('keydown', onKey);
  window.addEventListener('resize', onResize);
  ro = new ResizeObserver(layout);
  for (const el of [root.value, topEl.value, side.value?.$el]) if (el) ro.observe(el);
  if (import.meta.env.DEV) {
    mocks = await import('./map/mock');
    mock.value = mocks.mockOptions();
  }
  stops = [startPoll(poll, 2000), startPoll(pollHistory, 10_000)];
  await Promise.all([poll(), pollHistory()]);
});
onUnmounted(() => {
  window.removeEventListener('keydown', onKey);
  window.removeEventListener('resize', onResize);
  ro?.disconnect();
  stops.forEach((s) => s());
  pause();
  if (full.value) leaveFull();
});
</script>

<template>
  <div ref="root" class="map" :class="{ full }">
    <TrafficScene ref="scene" :view="view" :mode="mode" :countries="countries" :insets="insets" :lit="lit" :picked="chosen"
                  :time="(when ?? now) * 1000" @hover="onHover" @pick="onPick" />

    <div ref="topEl" class="top">
      <div class="bar" data-tour="map-head">
        <h2>Map</h2>
        <div class="seg" role="group" aria-label="View">
          <button :aria-pressed="mode === 'globe'" @click="mode = 'globe'">Globe</button>
          <button :aria-pressed="mode === 'flow'" @click="mode = 'flow'">Flow</button>
        </div>
        <button v-if="!allDirect" class="tog" role="switch" :aria-checked="showDirect"
                title="Also show connections no rule sends through a proxy" @click="toggleDirect"><i></i>Show direct traffic</button>
        <button class="icon" :aria-label="full ? 'Leave full screen' : 'Full screen'" :title="full ? 'Leave full screen (Esc)' : 'Full screen (F)'"
                data-tour="map-full" @click="full ? leaveFull() : enterFull()">
          <svg width="15" height="15" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2.2" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true">
            <path :d="full ? 'M9 3v6H3M15 3v6h6M9 21v-6H3M15 21v-6h6' : 'M3 9V3h6M21 9V3h-6M3 15v6h6M21 15v6h-6'" />
          </svg>
        </button>
        <span v-if="mock" class="sample" title="Dev build showing sample data (map/mock.ts)">Sample data</span>
      </div>
      <p v-if="error" class="note bad">{{ error }}</p>
      <p v-if="allDirect" class="note">Nothing goes through a proxy right now, so this is what your apps connect to directly.</p>
      <p v-if="loaded && !cityData" class="note">City data is still downloading. Until then everything sits at the centre of its country.</p>
    </div>

    <div v-if="loaded && !error && !view.rows.length" class="empty" :style="{ left: insets.l + 'px', right: insets.r + 'px', top: insets.t + 'px', bottom: insets.b + 'px' }">
      <div>
        <strong>{{ when !== null ? 'Nothing was going through a proxy' : allDirect ? 'No connections right now' : 'Nothing goes through a proxy right now' }}</strong>
        <span v-if="when === null && !allDirect">Traffic shows up here as soon as a rule routes it.</span>
      </div>
    </div>

    <MapSide ref="side" class="glass side" :view="view" :countries="countries" :country="country" :picked="picked" :hovered="hovered" :trails="when === null ? trails : new Map()"
             @hover="onHover" @pick="onPick" @country="onCountry" @draft-rule="(p, i) => emit('draft-rule', p, i)" />

    <div v-if="when !== null" class="ago glass" :style="{ right: insets.r + 'px', left: insets.l + 'px', bottom: insets.b - 2 + 'px' }">
      <span>{{ agoText }}</span><button @click="pause(); seek(null)">Back to live</button>
    </div>
    <MapTimeline v-if="hasPast" ref="time" class="glass time" data-tour="map-time" :bands="past.bands" :times="past.times" :events="past.events"
                 :now="now" :when="when" :playing="playing" :lit="lit" @seek="(t) => { pause(); seek(t); }" @play="togglePlay" />
  </div>
</template>

<style scoped>
.map { position: relative; flex: 1; min-height: 0; overflow: hidden; background: var(--bg); }
.map.full { position: fixed; inset: 0; z-index: 40; }
.glass { background: rgba(26, 26, 34, 0.93); border: 1px solid var(--border); border-radius: 12px; }
.top { position: absolute; left: 14px; right: 334px; top: 12px; display: grid; gap: 8px; justify-items: start; pointer-events: none; }
.top > * { pointer-events: auto; }
.bar { display: flex; flex-wrap: wrap; gap: 8px 10px; align-items: center; }
h2 { margin: 0 2px 0 0; font-size: 16px; font-weight: 600; }
.seg { display: flex; padding: 3px; border: 1px solid var(--border); border-radius: 9px; background: rgba(26, 26, 34, 0.93); }
.seg button { padding: 4px 13px; border: 0; border-radius: 6px; background: none; color: var(--text-dim); }
.seg button[aria-pressed='true'] { background: #343443; color: var(--text); }
.tog, .icon { display: flex; gap: 7px; align-items: center; padding: 6px 10px; border-radius: 9px; background: rgba(26, 26, 34, 0.93); color: var(--text-dim); }
.icon { padding: 8px 9px; }
.icon:hover, .tog:hover { color: var(--text); }
.tog i { position: relative; width: 26px; height: 16px; border-radius: 9px; background: #3a3a49; transition: background 0.2s; }
.tog i::after { content: ''; position: absolute; left: 2px; top: 2px; width: 12px; height: 12px; border-radius: 50%; background: #c9c9d6; transition: left 0.2s; }
.tog[aria-checked='true'] { color: var(--text); }
.tog[aria-checked='true'] i { background: var(--accent); }
.tog[aria-checked='true'] i::after { left: 12px; background: #fff; }
.sample { font-size: 12px; color: var(--warn); }
.note { margin: 0; padding: 6px 11px; border-radius: 8px; font-size: 12px; background: rgba(32, 32, 42, 0.95); color: var(--text); border: 1px solid var(--border); }
.note.bad { color: var(--danger); }
.side { position: absolute; right: 14px; top: 12px; bottom: 14px; width: 306px; }
.time { position: absolute; left: 14px; right: 334px; bottom: 14px; }
.empty { position: absolute; display: grid; place-items: center; text-align: center; pointer-events: none; }
.empty div { display: grid; gap: 4px; padding: 12px 18px; border-radius: 10px; background: rgba(18, 18, 22, 0.86); }
.empty span { color: var(--text-dim); }
.ago { position: absolute; width: max-content; margin: 0 auto; display: flex; gap: 10px; align-items: center; padding: 5px 6px 5px 13px; border-radius: 20px; }
.ago button { padding: 3px 11px; border: 0; border-radius: 14px; background: var(--accent); color: #071224; font-weight: 600; }
@media (max-width: 900px) {
  .top { right: 14px; }
  .side { left: 14px; width: auto; top: auto; height: 38%; }
  .time { right: 14px; bottom: calc(38% + 22px); height: 74px; }
}
@media (prefers-reduced-motion: reduce) { .map * { transition: none !important; } }
</style>
