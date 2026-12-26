<script lang="ts" setup>
import { computed, nextTick, ref, watch } from 'vue';
import GroupIcon from '../GroupIcon.vue';
import { destCity, exitCountries, ifaceLabel, serverOf } from './model';
import type { CountryShare, Row, View } from './model';
import { fmtRate, hopCity, placed } from './types';

// The list beside the map: what sites see, then every app with its speed.
// It only shows things; rules are edited on the Rules page.
const props = defineProps<{
  view: View;
  countries: CountryShare[];
  country: string;
  picked: string | null;
  hovered: Set<string> | null;
  trails: Map<string, number[]>; // recent speeds per row
}>();
const emit = defineEmits<{
  (e: 'hover', rows: string[] | null): void;
  (e: 'pick', row: string | null): void;
  (e: 'country', code: string): void;
  (e: 'draft-rule', pattern: string, iface: string): void;
}>();

// Ordered by a slow average, and not at all while the pointer is over the
// list: rows that swap places under the cursor can't be clicked.
const slow = new Map<string, number>();
const order = ref<string[]>([]);
const over = ref(false);
watch(() => props.view, (v) => {
  for (const r of v.rows) slow.set(r.id, (slow.get(r.id) ?? r.rate) * 0.85 + r.rate * 0.15);
  if (over.value) return;
  const rank = (r: Row) => (r.kind === 'leak' ? 1e15 : 0) + (slow.get(r.id) ?? 0);
  order.value = [...v.rows].sort((a, b) => rank(b) - rank(a) || b.conns - a.conns || (a.id < b.id ? -1 : 1)).map((r) => r.id);
}, { immediate: true });

const rows = computed(() => {
  const at = new Map(order.value.map((id, i) => [id, i]));
  return props.view.rows
    .filter((r) => !props.country || exitCountries(r).has(props.country))
    .sort((a, b) => (at.get(a.id) ?? 1e6) - (at.get(b.id) ?? 1e6));
});

function summary(r: Row): string {
  if (r.kind === 'leak') return r.conns ? 'Not using your rule' : 'Skipped your rule earlier';
  const p = r.paths[0];
  if (!p) return '';
  const from = r.kind === 'direct' ? 'Direct' : serverOf(p).city || serverOf(p).label, to = destCity(p);
  return to ? `${from} → ${to}` : from;
}
// The servers carrying a row now, busiest first.
function servers(r: Row) {
  const m = new Map<string, { label: string; city: string; state: string; ms: number; rate: number }>();
  for (const p of r.paths) {
    const s = serverOf(p), o = m.get(s.label);
    if (o) o.rate += p.rate;
    else m.set(s.label, { label: s.label, city: s.city, state: s.hop?.state || '', ms: s.hop?.ms || 0, rate: p.rate });
  }
  return [...m.values()].sort((a, b) => b.rate - a.rate).slice(0, 4);
}
function pathOf(r: Row): string {
  return (r.paths[0]?.flow.hops ?? []).map((h) => (h.role === 'you' ? 'You' : h.role === 'dest' ? (h.anycast ? 'nearest edge' : hopCity(h)) : placed(h) ? hopCity(h) : h.label)).filter(Boolean)
    .filter((c, i, a) => c !== a[i - 1]).join(' → ').replace(/^You$/, 'You → unknown');
}
function some(list: string[], n: number): string {
  const u = [...new Set(list)];
  return u.slice(0, n).join(', ') + (u.length > n ? ` and ${u.length - n} more` : '');
}
const hosts = (r: Row) => some(r.paths.flatMap((p) => p.flow.hosts ?? []), 5);
const apps = (r: Row) => some(r.paths.flatMap((p) => p.flow.apps ?? []), 4);

function spark(r: Row): string {
  const t = props.trails.get(r.id);
  if (!t || t.length < 3) return '';
  const top = Math.max(...t, 1);
  return t.map((v, i) => `${i ? 'L' : 'M'}${(58 - (t.length - 1 - i) * 2.6).toFixed(1)} ${(13 - (12 * v) / top).toFixed(1)}`).join('');
}
const pctText = (s: number) => (s < 0.01 ? '<1%' : `${Math.round(s * 100)}%`);

const listEl = ref<HTMLElement | null>(null);
watch(() => props.picked, (id) => {
  if (id) nextTick(() => listEl.value?.querySelector(`[data-row="${CSS.escape(id)}"]`)?.scrollIntoView({ block: 'nearest' }));
});
</script>

<template>
  <aside class="side">
    <header>
      <b>{{ fmtRate(view.rate) }}</b>
      <span>{{ view.conns }} {{ view.conns === 1 ? 'connection' : 'connections' }}</span>
    </header>
    <section v-if="countries.length" class="seen">
      <h3>Sites see you in</h3>
      <button v-for="c in countries.slice(0, 6)" :key="c.country" :class="{ you: c.you }" :aria-pressed="country === c.country"
              :title="c.you ? 'Traffic that goes out without a proxy' : `Show what leaves from ${c.name}`" @click="emit('country', c.country)">
        <span class="n">{{ c.you ? 'Your real location' : c.name }}</span>
        <span class="bar"><i :style="{ width: c.share * 100 + '%' }"></i></span>
        <span class="v">{{ pctText(c.share) }}</span>
      </button>
    </section>
    <div ref="listEl" class="list" @pointerenter="over = true" @pointerleave="over = false; emit('hover', null)">
      <div v-for="r in rows" :key="r.id" class="item" :class="[r.kind, { sel: picked === r.id, on: hovered?.has(r.id) }]" :data-row="r.id" :style="{ '--c': r.color }"
           @pointerenter="emit('hover', [r.id])">
        <button class="top" :aria-expanded="picked === r.id" @click="emit('pick', r.id)">
          <GroupIcon v-if="r.icon" :groupKey="r.icon" :size="28" />
          <span v-else class="initial">{{ r.name.charAt(0) }}</span>
          <span class="mid"><b>{{ r.name }}</b><span>{{ summary(r) }}</span></span>
          <span class="end">
            {{ fmtRate(r.rate) }}
            <svg width="58" height="14" aria-hidden="true"><path :d="spark(r)" fill="none" :stroke="r.color" stroke-width="1.5" /></svg>
          </span>
        </button>

        <div v-if="picked === r.id" class="more">
          <template v-if="r.kind === 'leak'">
            <p v-if="r.leaks[0].kind === 'route-missing'">
              An IP rule covers this address, but the connection is older than the rule or ignores it. Restarting {{ r.name }} usually fixes it.
            </p>
            <p v-else>
              {{ r.name }} went straight to a fixed address, so your rule for <code>{{ r.leaks[0].rulePattern }}</code> never saw a name.
              {{ r.leaks[0].groupName || 'The service' }} sees your real location. An IP rule for <code>{{ r.leaks[0].suggest }}</code> catches it.
            </p>
            <dl><dt>Address</dt><dd>{{ some(r.leaks.map((l) => l.ip), 4) }}</dd></dl>
            <button v-if="r.leaks[0].kind !== 'route-missing'" class="open" @click="emit('draft-rule', r.leaks[0].suggest, r.iface)">Add this rule in Rules</button>
          </template>
          <dl v-else>
            <template v-if="r.kind === 'route'">
              <dt>Route through</dt>
              <dd>{{ ifaceLabel(r.iface).name }} <small>{{ ifaceLabel(r.iface).kind }}</small></dd>
              <dt>Now on</dt>
              <dd>
                <div v-for="s in servers(r)" :key="s.label" class="srv" :class="s.state" :title="s.city">
                  <i></i>{{ s.label }}<small>{{ s.state === 'down' ? 'down' : [s.state === 'flaky' ? 'unstable' : '', s.ms ? `${s.ms} ms` : ''].filter(Boolean).join(' · ') }}</small>
                </div>
              </dd>
            </template>
            <template v-else-if="r.call"><dt>Route through</dt><dd>Nothing, it goes out directly.</dd></template>
            <template v-else><dt>Rule</dt><dd>None matches, so it goes out directly.</dd></template>
            <dt>Path</dt><dd>{{ pathOf(r) || 'Unknown' }}</dd>
            <template v-if="hosts(r)"><dt>{{ r.call ? 'Address' : 'Sites' }}</dt><dd>{{ hosts(r) }}</dd></template>
            <template v-if="apps(r)"><dt>Apps</dt><dd>{{ apps(r) }}</dd></template>
            <dt>Speed</dt><dd class="num">↓ {{ fmtRate(r.down) }} &nbsp;↑ {{ fmtRate(r.up) }}</dd>
            <dt>Connections</dt><dd class="num">{{ r.conns }} <small v-if="r.quic">({{ r.quic === r.conns ? '' : `${r.quic} ` }}QUIC)</small></dd>
          </dl>
        </div>
      </div>
      <p v-if="!rows.length && country" class="none">Nothing leaves from there right now.</p>
    </div>
  </aside>
</template>

<style scoped>
.side { display: flex; flex-direction: column; overflow: hidden; font-size: 13px; }
button { border: 0; background: none; padding: 0; text-align: left; color: inherit; }
header { display: flex; align-items: baseline; gap: 8px; padding: 12px 14px 10px; border-bottom: 1px solid var(--border); }
header b { font-size: 22px; font-weight: 650; letter-spacing: -0.02em; line-height: 1.1; font-variant-numeric: tabular-nums; }
header span, h3 { color: var(--text-dim); }
.seen { padding: 10px 14px; border-bottom: 1px solid var(--border); }
h3 { margin: 0 0 4px; font-size: 12px; font-weight: 400; }
.seen button { display: grid; grid-template-columns: 116px minmax(0, 1fr) 36px; gap: 10px; align-items: center; width: calc(100% + 12px); margin: 0 -6px; padding: 3px 6px; border-radius: 6px; }
.seen button:hover, .seen button[aria-pressed='true'] { background: rgba(255, 255, 255, 0.08); }
.n { overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
.v { text-align: right; font-variant-numeric: tabular-nums; }
.bar { height: 6px; border-radius: 3px; background: rgba(255, 255, 255, 0.07); overflow: hidden; }
.bar i { display: block; height: 100%; border-radius: 3px; background: var(--accent); transition: width 0.5s; }
.you .bar i { background: #80808f; }
.list { flex: 1; min-height: 0; overflow: auto; padding: 6px; }
.item { border-radius: 9px; }
.item.on { background: rgba(255, 255, 255, 0.045); }
.item.sel { background: rgba(255, 255, 255, 0.07); }
.top { display: grid; grid-template-columns: 28px minmax(0, 1fr) auto; gap: 10px; align-items: center; width: 100%; padding: 7px 8px; border-radius: 9px; }
.top:hover { background: none; }
.top:focus-visible, .seen button:focus-visible, .open:focus-visible { outline: 2px solid var(--accent); outline-offset: -2px; }
.initial { display: grid; place-items: center; width: 28px; height: 28px; border-radius: 22%; background: color-mix(in srgb, var(--c) 45%, #22242e); color: #fff; font-weight: 700; text-transform: uppercase; }
.mid { min-width: 0; }
.mid b, .mid span { display: block; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
.mid b { font-weight: 600; }
.mid span { font-size: 12px; color: var(--text-dim); }
.leak .mid span { color: var(--warn); }
.end { text-align: right; font-variant-numeric: tabular-nums; }
.end svg { display: block; margin: 2px 0 0 auto; }
.more { padding: 2px 10px 11px 12px; font-size: 12px; }
.more p { margin: 0 0 6px; line-height: 1.45; }
dl { display: grid; grid-template-columns: 82px minmax(0, 1fr); gap: 4px 8px; margin: 0; }
dt { color: var(--text-dim); }
dd { margin: 0; overflow-wrap: anywhere; }
small { margin-left: 5px; font-size: 12px; color: var(--text-dim); }
code { font-size: 11px; }
.srv { overflow-wrap: normal; word-break: keep-all; }
.srv i { display: inline-block; width: 7px; height: 7px; margin-right: 6px; border-radius: 50%; background: #8d8da0; }
.srv.ok i { background: var(--success); } .srv.flaky i { background: var(--warn); } .srv.down i { background: var(--danger); }
.num { font-variant-numeric: tabular-nums; }
.open { margin-top: 9px; padding: 6px 11px; border-radius: 7px; background: var(--warn); color: #231a00; font-weight: 600; }
.open:hover { background: #ffd684; }
.none { padding: 8px; margin: 0; color: var(--text-dim); }
</style>
