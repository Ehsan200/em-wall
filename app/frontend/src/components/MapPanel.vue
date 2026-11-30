<script lang="ts" setup>
import { ref, computed, onMounted, onUnmounted, watch, nextTick } from 'vue';
import { startPoll } from '../poll';
import { MapPaths, Leaks, AddRule } from '../../wailsjs/go/main/App';
import type { ipc } from '../../wailsjs/go/models';
import GroupIcon from './GroupIcon.vue';
import SearchSelect from './SearchSelect.vue';
import WorldMap from './map/WorldMap.vue';
import { flowKey, flowRate, fmtRate, fmtBytes, groupColor, hasGroupIcon, hopShortPlace, placed } from './map/types';
import type { MapResult, ViewFlow } from './map/types';
import type { MockOptions } from './map/mock';

// World map of live proxied flows: you → pool node → server → exit →
// destination, one arc per hop, the group's icon travelling along it. All
// the data comes from map.paths (the daemon locates hops in its offline
// geo DB); this panel only draws it.

const result = ref<MapResult | null>(null);
const error = ref('');
const loaded = ref(false);
let stopPoll: (() => void) | undefined;
let seq = 0;

// Dev-only sample data (see map/mock.ts for how to switch it on). The
// import.meta.env.DEV guard is folded at build time, so a production
// bundle never contains the mock.
const mock = ref<MockOptions | null>(null);
let mockPaths: ((o: MockOptions) => MapResult) | null = null;

async function refresh() {
  const mine = ++seq;
  try {
    let got: MapResult;
    if (mock.value && mockPaths) got = mockPaths(mock.value);
    // Filters are applied here, not in the call: the select options are
    // derived from the current flows, and a server-side filter would
    // shrink them to the one already chosen.
    else got = (await MapPaths('', '')) as unknown as MapResult;
    if (mine !== seq) return;
    result.value = got;
    error.value = '';
  } catch (e: any) {
    if (mine !== seq) return;
    error.value = String(e?.message ?? e);
  }
  loaded.value = true;
}

// ---- leaks ----
// Connections that go out directly although a route rule means them to be
// routed (daemon/leaks.go): an app that skipped em-wall's DNS. Polled
// slower than the map; the daemon rescans at most every 10s anyway.
const leaks = ref<ipc.LeakDTO[]>([]);
const leaksOpen = ref(false);
const leakBusy = ref('');
const leakError = ref('');
// Ranges added from here this session: the old sockets stay direct until
// the app reconnects, so the finding lingers; don't offer the fix twice.
const leakAdded = ref(new Set<string>());
let leakTick = 0;
async function refreshLeaks(force = false) {
  if (mock.value) return;
  if (!force && leakTick++ % 3 !== 0) return;
  try {
    const r = await Leaks();
    leaks.value = r.active ? (r.leaks ?? []) : [];
  } catch { /* an older daemon without leaks.list */ }
}
function leakOwner(l: ipc.LeakDTO): string {
  return l.groupName || l.org || l.ip;
}
async function routeLeak(l: ipc.LeakDTO) {
  leakBusy.value = l.suggest;
  leakError.value = '';
  try {
    await AddRule(l.suggest, 'route', l.ruleIface, true, false);
    leakAdded.value = new Set([...leakAdded.value, l.suggest]);
  } catch (e: any) {
    const msg = String(e?.message ?? e);
    leakError.value = msg.startsWith('multi-exit:')
      ? `${l.ruleIface} leaves from several exit IPs — add the rule ${l.suggest} from the Rules tab to confirm that.`
      : msg;
  }
  leakBusy.value = '';
}

// ---- filters ----
// "" in the select means "all"; a flow with no group gets its own value.
const NO_GROUP = '__none__';
function groupValue(g: string): string { return g || NO_GROUP; }

// em-wall is switched off: the daemon answers with direct connections.
const direct = computed(() => result.value?.mode === 'direct');

const groupFilter = ref('');
const ifaceFilter = ref('');

const allFlows = computed<ViewFlow[]>(() =>
  (result.value?.flows ?? []).map((f) => ({
    key: flowKey(f),
    flow: f,
    color: groupColor(f),
    rate: flowRate(f),
    label: f.groupName || f.group || 'No group',
  })));

const groupOptions = computed(() => {
  const m = new Map<string, string>();
  for (const vf of allFlows.value) m.set(groupValue(vf.flow.group), vf.label);
  // Keep the chosen group listed after its last flow ends.
  if (groupFilter.value && !m.has(groupFilter.value)) m.set(groupFilter.value, groupFilter.value);
  return [...m.entries()].sort((a, b) => a[1].localeCompare(b[1]));
});
const ifaceOptions = computed(() => {
  const s = new Set<string>();
  for (const vf of allFlows.value) {
    if (!groupFilter.value || groupValue(vf.flow.group) === groupFilter.value) {
      if (vf.flow.iface) s.add(vf.flow.iface);
    }
  }
  if (ifaceFilter.value) s.add(ifaceFilter.value);
  return [...s].sort();
});

const flows = computed(() =>
  allFlows.value
    .filter((vf) => !groupFilter.value || groupValue(vf.flow.group) === groupFilter.value)
    .filter((vf) => !ifaceFilter.value || vf.flow.iface === ifaceFilter.value)
    .sort((a, b) => b.rate - a.rate || b.flow.conns - a.flow.conns));

const totals = computed(() => {
  let up = 0, down = 0, conns = 0;
  for (const vf of flows.value) { up += vf.flow.rateUp || 0; down += vf.flow.rateDown || 0; conns += vf.flow.conns || 0; }
  return { up, down, conns };
});

const unplacedHops = computed(() => {
  let n = 0;
  for (const vf of flows.value) for (const h of vf.flow.hops ?? []) if (!placed(h)) n++;
  return n;
});

// ---- view ----
const fit = ref(true);

const reducedMotion = ref(false);
let mq: MediaQueryList | undefined;
const onMq = () => { reducedMotion.value = !!mq?.matches; };

// ---- highlight / selection ----
const hover = ref<string[]>([]);
const selected = ref<string | null>(null);
const active = computed(() => (selected.value ? [selected.value, ...hover.value] : hover.value));
const activeSet = computed(() => new Set(active.value));

// A selection whose flow ended goes away with it.
watch(allFlows, (fs) => {
  if (selected.value && !fs.some((f) => f.key === selected.value)) selected.value = null;
});

const listEl = ref<HTMLElement | null>(null);
function onMapSelect(key: string | null) {
  selected.value = key && selected.value !== key ? key : null;
  if (selected.value) {
    nextTick(() => {
      listEl.value?.querySelector<HTMLElement>(`[data-key="${CSS.escape(selected.value!)}"]`)
        ?.scrollIntoView({ block: 'nearest' });
    });
  }
}
function toggleRow(key: string) {
  selected.value = selected.value === key ? null : key;
}

function pathSummary(vf: ViewFlow): string {
  return (vf.flow.hops ?? []).map(hopShortPlace).join(' → ');
}
function appsText(vf: ViewFlow): string {
  const as = vf.flow.apps ?? [];
  return as.length > 2 ? `${as.slice(0, 2).join(', ')} +${as.length - 2}` : as.join(', ');
}
function hostsText(vf: ViewFlow): string {
  const hs = vf.flow.hosts ?? [];
  if (!hs.length) return '—';
  return hs.length > 2 ? `${hs.slice(0, 2).join(', ')} +${hs.length - 2}` : hs.join(', ');
}

onMounted(async () => {
  mq = window.matchMedia('(prefers-reduced-motion: reduce)');
  onMq();
  mq.addEventListener('change', onMq);
  if (import.meta.env.DEV) {
    const m = await import('./map/mock');
    mock.value = m.mockOptions();
    mockPaths = m.mockPaths;
  }
  await refresh();
  refreshLeaks(true);
  stopPoll = startPoll(() => { refreshLeaks(); return refresh(); }, 2000);
});
onUnmounted(() => {
  stopPoll?.();
  mq?.removeEventListener('change', onMq);
});
</script>

<template>
  <div class="panel map-panel">
    <div class="head" data-tour="map-head">
      <h2>Map</h2>
      <span v-if="mock" class="mock-pill" title="Dev build showing sample data (map/mock.ts)">sample data</span>
      <div class="filters">
        <SearchSelect v-model="groupFilter" :aria-label="direct ? 'Group or app' : 'Group'" @change="ifaceFilter = ''"
                      :options="[{ value: '', label: direct ? 'All groups & apps' : 'All groups' }, ...groupOptions.map(([g, name]) => ({ value: g, label: name }))]"
                      :search-placeholder="direct ? 'search groups & apps…' : 'search groups…'" style="min-width: 160px" />
        <SearchSelect v-if="!direct" v-model="ifaceFilter" aria-label="Set"
                      :options="[{ value: '', label: 'All sets' }, ...ifaceOptions]"
                      search-placeholder="search sets…" style="min-width: 160px" />
        <div class="seg-group" role="group" aria-label="View">
          <button class="seg" :class="{ active: fit }" @click="fit = true">Fit paths</button>
          <button class="seg" :class="{ active: !fit }" @click="fit = false">World</button>
        </div>
      </div>
      <div v-if="loaded && flows.length" class="totals muted">
        <span>{{ flows.length }} {{ flows.length === 1 ? 'flow' : 'flows' }}</span>
        <span>{{ totals.conns }} conn</span>
        <span>↓ {{ fmtRate(totals.down) }}</span>
        <span>↑ {{ fmtRate(totals.up) }}</span>
      </div>
    </div>

    <div v-if="error" class="error">{{ error }}</div>
    <div v-if="leaks.length && !direct" class="leaks" data-tour="map-leaks">
      <button class="leaks-head" :aria-expanded="leaksOpen" @click="leaksOpen = !leaksOpen">
        <span>⚠ {{ leaks.length }} {{ leaks.length === 1 ? 'connection bypasses' : 'connections bypass' }} your route rules</span>
        <span class="muted">{{ leaksOpen ? 'hide' : 'show' }}</span>
      </button>
      <template v-if="leaksOpen">
        <p class="muted leaks-why">
          These apps reached a service you route through a proxy, but went out directly. Usually the app
          didn't ask em-wall's DNS: it uses fixed IP addresses (Telegram does), its own secure DNS, or an
          answer it cached earlier. Routing the service's IP range catches them.
        </p>
        <div v-if="leakError" class="error">{{ leakError }}</div>
        <table class="leaks-table">
          <thead><tr><th>App</th><th>Address</th><th>Should go via</th><th>Went via</th><th></th></tr></thead>
          <tbody>
            <tr v-for="l in leaks" :key="l.app + l.ip">
              <td>{{ l.app }} <span v-if="!l.conns" class="muted" title="Not open right now">(earlier)</span></td>
              <td :title="[l.org, l.country].filter(Boolean).join(' · ')">{{ l.ip }}<span class="muted"> · {{ leakOwner(l) }}</span></td>
              <td><code>{{ l.ruleIface }}</code> <span class="muted">({{ l.rulePattern }})</span></td>
              <td><code>{{ l.iface || '?' }}</code></td>
              <td class="act">
                <template v-if="l.kind === 'route-missing'">
                  <span class="muted" title="An IP rule covers this address, but this connection isn't using its route. It may predate the rule; restarting the app usually fixes it.">IP rule exists</span>
                </template>
                <span v-else-if="leakAdded.has(l.suggest)" class="muted">Added · new connections use it</span>
                <button v-else :disabled="leakBusy === l.suggest" @click="routeLeak(l)"
                        :title="`Add a rule routing ${l.suggest} via ${l.ruleIface}`">
                  Route {{ l.suggest }}
                </button>
              </td>
            </tr>
          </tbody>
        </table>
      </template>
    </div>
    <div v-if="direct" class="banner">
      Nothing goes through a proxy right now (em-wall is off, or set to Blocks only). These are the
      connections apps on this Mac make directly, read from the system's connection table, shown by
      app and by the network they reach. There are no hostnames, because the table only has addresses.
    </div>
    <div v-if="result && !result.cityData" class="banner">
      Country precision — city data is downloading. Hops sit at their country's centre until it arrives.
    </div>

    <div v-if="!loaded" class="body">
      <div class="skeleton map-skel"></div>
      <div class="side"><div class="skeleton-stack"><span v-for="i in 5" :key="i" class="skeleton" style="height: 44px"></span></div></div>
    </div>

    <div v-else-if="!allFlows.length && !error && direct" class="empty">
      <strong>No direct connections right now</strong>
      <span class="muted">Apps' connections to the internet show up here while proxies are off.</span>
    </div>
    <div v-else-if="!allFlows.length && !error" class="empty">
      <strong>No proxied connections right now</strong>
      <span class="muted">
        Flows show up here while traffic goes through a <code>proxy:</code>, <code>xray:</code> or
        <code>xrayset:</code> rule. Direct and blocked traffic isn't drawn.
      </span>
    </div>

    <div v-else-if="allFlows.length" class="body">
      <div class="map-col">
        <WorldMap :flows="flows" :active="active" :fit="fit" :reducedMotion="reducedMotion"
                  @hover="(k: string[]) => hover = k" @select="onMapSelect" />
        <div class="legend muted">
          <span><i class="dot r-you"></i>You</span>
          <template v-if="!direct">
            <span><i class="dot r-pool"></i>Pool node</span>
            <span><i class="dot r-server"></i>Server</span>
            <span><i class="dot r-exit"></i>Exit</span>
          </template>
          <span><i class="dot r-dest"></i>Destination</span>
          <span><i class="dash"></i>Uncertain</span>
          <span><i class="ring"></i>Anycast</span>
          <span><i class="hollow"></i>Country only</span>
          <span v-if="unplacedHops">{{ unplacedHops }} {{ unplacedHops === 1 ? 'hop' : 'hops' }} without a location</span>
        </div>
      </div>

      <div ref="listEl" class="side" role="list">
        <div v-if="!flows.length" class="muted none">No flows match these filters.</div>
        <div v-for="vf in flows" :key="vf.key" :data-key="vf.key" role="listitem" tabindex="0"
             class="row-item" :class="{ active: activeSet.has(vf.key), selected: selected === vf.key }"
             :style="{ '--c': vf.color }"
             @mouseenter="hover = [vf.key]" @mouseleave="hover = []"
             @focus="hover = [vf.key]" @blur="hover = []"
             @click="toggleRow(vf.key)" @keydown.enter.prevent="toggleRow(vf.key)">
          <div class="r1">
            <GroupIcon v-if="hasGroupIcon(vf.flow)" :groupKey="vf.flow.group" :size="18" />
            <span v-else class="nogroup">{{ vf.flow.direct ? vf.label.charAt(0) : '' }}</span>
            <strong class="name">{{ vf.label }}</strong>
            <span class="rate">{{ fmtRate(vf.rate) }}</span>
          </div>
          <div class="r2 muted">
            <code>{{ vf.flow.iface }}</code>
            <template v-if="vf.flow.upstream && vf.flow.upstream !== vf.flow.iface"> · {{ vf.flow.upstream }}</template>
            <span v-if="vf.flow.apps?.length" class="apps" :title="vf.flow.apps.join('\n')"> · {{ appsText(vf) }}</span>
            <span class="conns">{{ vf.flow.conns }} conn</span>
          </div>
          <div class="r3" :title="(vf.flow.hosts ?? []).join('\n')">{{ hostsText(vf) }}</div>
          <div class="r4 muted" :title="pathSummary(vf)">{{ pathSummary(vf) }}</div>
          <div v-if="selected === vf.key" class="r5 muted">
            ↓ {{ fmtRate(vf.flow.rateDown) }} ({{ fmtBytes(vf.flow.bytesDown) }})
            · ↑ {{ fmtRate(vf.flow.rateUp) }} ({{ fmtBytes(vf.flow.bytesUp) }})
          </div>
        </div>
      </div>
    </div>
  </div>
</template>

<style scoped>
.map-panel {
  /* Role palette, shared with the map and the hop card. */
  --map-you: var(--accent);
  --map-pool: var(--warn);
  --map-server: #b48cff;
  --map-exit: var(--success);
  --map-dest: var(--text);
  --map-ocean: var(--bg);
  --map-land: var(--panel-2);
  --map-border: var(--border);
  display: flex;
  flex-direction: column;
  overflow: hidden;
  min-height: 0;
}
.head { display: flex; align-items: center; flex-wrap: wrap; gap: 10px 14px; margin-bottom: 12px; }
.head h2 { margin: 0; }
.filters { display: flex; align-items: center; gap: 8px; flex-wrap: wrap; }
.filters select { max-width: 200px; padding: 4px 8px; font-size: 12px; }
.totals { margin-left: auto; display: flex; gap: 12px; font-size: 12px; font-variant-numeric: tabular-nums; }
.mock-pill {
  padding: 1px 8px;
  border-radius: 10px;
  font-size: 11px;
  color: var(--warn);
  border: 1px solid var(--warn);
}
.seg-group { display: flex; }
.seg {
  background: transparent;
  border: 1px solid var(--border);
  border-right: none;
  border-radius: 0;
  padding: 3px 10px;
  color: var(--text-dim);
  font-size: 11px;
}
.seg:first-child { border-top-left-radius: 6px; border-bottom-left-radius: 6px; }
.seg:last-child { border-right: 1px solid var(--border); border-top-right-radius: 6px; border-bottom-right-radius: 6px; }
.seg.active { color: var(--text); background: var(--panel); border-color: var(--accent); }

.banner {
  margin-bottom: 10px;
  padding: 8px 12px;
  border-radius: 8px;
  font-size: 12px;
  color: var(--warn);
  background: rgba(255, 200, 87, 0.1);
  border: 1px solid rgba(255, 200, 87, 0.35);
}

.body { flex: 1; min-height: 0; display: grid; grid-template-columns: minmax(0, 1fr) 320px; gap: 12px; }
@media (max-width: 860px) {
  .body { grid-template-columns: minmax(0, 1fr); grid-template-rows: minmax(260px, 1fr) minmax(160px, 40%); }
}
.map-col { display: flex; flex-direction: column; min-height: 0; gap: 6px; }
.map-col > :first-child { flex: 1; }
.map-skel { height: 100%; min-height: 260px; border-radius: 8px; }

.legend { display: flex; flex-wrap: wrap; gap: 4px 14px; font-size: 11px; }
.legend span { display: inline-flex; align-items: center; gap: 5px; }
.legend .dot { width: 8px; height: 8px; border-radius: 50%; background: var(--role-c); }
.legend .dash { width: 16px; border-top: 2px dashed var(--text-dim); }
.legend .ring { width: 10px; height: 10px; border-radius: 50%; border: 1px dashed var(--text); }
.legend .hollow { width: 8px; height: 8px; border-radius: 50%; border: 1.5px dashed var(--text-dim); }
.r-you { --role-c: var(--map-you); }
.r-pool { --role-c: var(--map-pool); }
.r-server { --role-c: var(--map-server); }
.r-exit { --role-c: var(--map-exit); }
.r-dest { --role-c: var(--map-dest); }

.side {
  min-height: 0;
  overflow: auto;
  display: flex;
  flex-direction: column;
  gap: 6px;
}
.none { padding: 12px; font-size: 12px; }
.row-item {
  padding: 8px 10px;
  background: var(--panel-2);
  border: 1px solid var(--border);
  border-left: 3px solid var(--c);
  border-radius: 6px;
  cursor: pointer;
  display: flex;
  flex-direction: column;
  gap: 3px;
  font-size: 12px;
  outline: none;
}
.row-item.active { background: var(--panel); border-color: var(--c); }
.row-item.selected { box-shadow: 0 0 0 1px var(--c); }
.row-item:focus-visible { box-shadow: 0 0 0 2px var(--accent); }
.r1 { display: flex; align-items: center; gap: 8px; min-width: 0; }
.name { flex: 1; min-width: 0; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
.rate { font-variant-numeric: tabular-nums; flex: none; }
.r2 { display: flex; gap: 4px; align-items: baseline; font-size: 11px; min-width: 0; }
.r2 code { font-size: 11px; }
.conns { margin-left: auto; flex: none; }
.r2 .apps { min-width: 0; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
.r3, .r4 { overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
.r4, .r5 { font-size: 11px; }
/* No group: the app's initial on a badge shaped like the group icons. */
.nogroup {
  width: 18px; height: 18px; border-radius: 5px; flex: none;
  display: inline-flex; align-items: center; justify-content: center;
  font-size: 11px;
  background:
    linear-gradient(180deg, rgba(255, 255, 255, 0.3), rgba(255, 255, 255, 0) 55%),
    linear-gradient(135deg, var(--c), color-mix(in srgb, var(--c) 62%, #000));
  box-shadow: inset 0 0 0 1px rgba(255, 255, 255, 0.18), 0 1px 2px rgba(0, 0, 0, 0.35);
  color: #fff; text-shadow: 0 1px 1px rgba(0, 0, 0, 0.35);
  font-weight: 700; text-transform: uppercase; letter-spacing: -0.02em;
}

.leaks {
  margin: 0 0 10px;
  border: 1px solid rgba(255, 200, 87, 0.4);
  border-radius: 8px;
  background: rgba(255, 200, 87, 0.08);
}
.leaks-head {
  display: flex;
  justify-content: space-between;
  width: 100%;
  padding: 8px 12px;
  border: none;
  background: transparent;
  color: var(--warn);
  font-weight: 600;
  text-align: left;
  cursor: pointer;
}
.leaks-why { margin: 0 12px 8px; font-size: 12px; }
.leaks .error { margin: 0 12px 8px; }
.leaks-table { width: calc(100% - 24px); margin: 0 12px 10px; border-collapse: collapse; font-size: 12px; }
.leaks-table th { text-align: left; font-weight: 600; color: var(--text-dim); padding: 4px 6px; }
.leaks-table td { padding: 4px 6px; border-top: 1px solid var(--border); vertical-align: middle; }
.leaks-table td.act { text-align: right; white-space: nowrap; }

.empty {
  flex: 1;
  display: flex;
  flex-direction: column;
  align-items: center;
  justify-content: center;
  gap: 8px;
  text-align: center;
  max-width: 460px;
  margin: 0 auto;
}
</style>
