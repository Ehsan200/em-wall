// What the map draws, worked out from map.paths, leaks.list and map.history:
// one Row per app and binding, each with the Paths its traffic takes. No
// drawing here; scene.ts turns a View into geometry.

import type { Leak, MapEvent, MapFlow, MapHistoryResult, MapHop } from './types';
import { hopCity, placed } from './types';

export type Kind = 'route' | 'direct' | 'leak';

// A hop with a spot on the map. Hops drawn at one spot share a place.
export interface Stop {
  hop: MapHop;
  place: string;
  at: [number, number]; // lon, lat
}

export interface Path {
  flow: MapFlow;
  rate: number;
  stops: Stop[]; // the hops with a known place, in order; the last is the destination
}

export interface Row {
  id: string;
  kind: Kind;
  name: string;
  icon: string; // group key with an icon, "" = show the initial
  color: string;
  iface: string;
  up: number;
  down: number;
  rate: number;
  conns: number;
  quic: number; // of conns
  call: string; // "meet" | "teams", "" = not a call
  country: string; // where its sites see it (two-letter code)
  countryName: string;
  paths: Path[]; // busiest first
  leaks: Leak[];
}

export interface View {
  rows: Row[]; // busiest first
  down: Stop[]; // servers that are out and carry nothing
  rate: number;
  conns: number;
}

export const ACCENT = '#6ea8ff';
const WARN = '#ffc857';
const DIRECT = '#8d92aa';

// lineColor lifts a dark brand colour until a line in it shows on the dark
// map (many group colours are near black).
export function lineColor(c: string): string {
  const m = /^#([0-9a-f]{6})$/i.exec((c || '').trim());
  if (!m) return ACCENT;
  const n = parseInt(m[1], 16);
  const rgb = [n >> 16, (n >> 8) & 255, n & 255];
  const lum = (0.3 * rgb[0] + 0.59 * rgb[1] + 0.11 * rgb[2]) / 255;
  if (lum >= 0.36) return m[0];
  const t = (0.36 - lum) / (1 - lum);
  return '#' + rgb.map((v) => Math.round(v + (255 - v) * t).toString(16).padStart(2, '0')).join('');
}

// Geo data can put two addresses of one city a few km apart; the first seen
// wins, so a place doesn't jitter between polls.
const spots = new Map<string, [number, number]>();
function stopOf(h: MapHop): Stop {
  const place = h.role === 'you' ? 'you' : h.precision === 'city' ? `c|${h.country}|${h.city}` : `k|${h.country}`;
  if (place === 'you') return { hop: h, place, at: [h.lon, h.lat] };
  let at = spots.get(place);
  if (!at) spots.set(place, (at = [h.lon, h.lat]));
  return { hop: h, place, at };
}

function stopsOf(hops: MapHop[]): Stop[] {
  const out: Stop[] = [];
  for (const h of hops) {
    const last = out[out.length - 1];
    if (h.role === 'dest' && last && (!placed(h) || h.anycast)) {
      // No location, or an anycast address (its listed location is where it
      // is registered; you reach the edge nearest the exit): keep it at the
      // hop it is reached from.
      out.push({ hop: h, place: last.place, at: last.at });
    } else if (placed(h)) {
      out.push(stopOf(h));
    }
  }
  return out.length && out[out.length - 1].hop.role === 'dest' ? out : [];
}

// flowKey is the daemon's own aggregation key, so the same flow keeps its
// identity from poll to poll while its busiest host changes.
export function flowKey(f: MapFlow): string {
  const hops = f.hops ?? [];
  const pool = hops.find((h) => h.role === 'pool');
  const d = hops[hops.length - 1];
  return [f.direct ? 'd' : 'r', f.group, f.call ?? '', f.iface, f.upstream, pool?.label ?? '',
    d ? (placed(d) ? `${d.country}/${d.city}` : d.ip || d.label) : ''].join('|');
}

function rowId(f: MapFlow): string {
  const app = f.call ? `${f.group} call` : f.group;
  return f.direct ? `d|${app}` : `r|${app}|${f.iface}`;
}

// colorOf: routed traffic in its group's colour, direct traffic grey —
// unless everything is direct (em-wall off), where grey would say nothing.
export function colorOf(f: MapFlow, allDirect: boolean): string {
  return f.direct && !allDirect ? DIRECT : lineColor(f.groupColor);
}

function exitOf(hops: MapHop[]): MapHop | undefined {
  return [...hops].reverse().find((h) => h.role !== 'dest' && h.role !== 'pool' && h.country);
}

export interface ViewInput {
  flows: MapFlow[];
  leaks?: Leak[];
  down?: MapHop[];
  you?: MapHop;
  allDirect?: boolean;
}

export function buildView(inp: ViewInput): View {
  const rows = new Map<string, Row>();
  const byCountry = new Map<Row, Map<string, { name: string; w: number }>>();
  const row = (id: string, make: () => Partial<Row>): Row => {
    let r = rows.get(id);
    if (!r) {
      r = { id, kind: 'route', name: '', icon: '', color: ACCENT, iface: '', up: 0, down: 0, rate: 0, conns: 0, quic: 0, call: '',
        country: '', countryName: '', paths: [], leaks: [], ...make() };
      rows.set(id, r);
      byCountry.set(r, new Map());
    }
    return r;
  };
  const add = (r: Row, f: MapFlow) => {
    const rate = (f.rateUp || 0) + (f.rateDown || 0);
    r.up += f.rateUp || 0;
    r.down += f.rateDown || 0;
    r.rate += rate;
    r.conns += f.conns || 0;
    r.quic += f.quic || 0;
    const hops = f.hops ?? [];
    r.paths.push({ flow: f, rate, stops: stopsOf(hops) });
    const e = exitOf(hops);
    if (e) {
      const m = byCountry.get(r)!;
      const c = m.get(e.country) ?? { name: e.countryName || e.country, w: 0 };
      c.w += rate + (f.conns || 0) * 0.001;
      m.set(e.country, c);
    }
  };

  for (const f of inp.flows) {
    add(row(rowId(f), () => ({
      kind: f.direct ? 'direct' : 'route',
      name: f.groupName || f.group || 'Ungrouped sites',
      icon: f.group && !f.group.startsWith('app:') ? f.group : '',
      color: colorOf(f, !!inp.allDirect),
      iface: f.iface,
      call: f.call ?? '',
    })), f);
  }
  for (const l of inp.leaks ?? []) {
    const r = row(`l|${l.app}|${l.suggest}`, () => ({
      kind: 'leak', name: l.app, icon: l.groupKey, color: WARN, iface: l.ruleIface,
    }));
    r.leaks.push(l);
    if (!l.conns) continue; // seen earlier, not open now: listed, not drawn
    const dest: MapHop = { role: 'dest', label: l.ip, ip: l.ip, country: l.country, countryName: l.countryName, city: l.city,
      lat: l.lat, lon: l.lon, precision: l.precision, asn: 0, org: l.org, anycast: false, uncertain: false };
    add(r, { group: l.groupKey, groupName: l.app, groupColor: WARN, iface: l.ruleIface, upstream: '', hosts: [l.ip],
      hops: inp.you ? [inp.you, dest] : [dest], conns: l.conns, rateUp: l.rateUp, rateDown: l.rateDown, bytesUp: 0, bytesDown: 0, direct: true });
  }

  const v: View = { rows: [...rows.values()], down: [], rate: 0, conns: 0 };
  for (const r of v.rows) {
    r.paths.sort((a, b) => b.rate - a.rate);
    let best = -1;
    for (const [code, c] of byCountry.get(r)!) if (c.w > best) { best = c.w; r.country = code; r.countryName = c.name; }
    v.rate += r.rate;
    v.conns += r.conns;
  }
  v.rows.sort((a, b) => b.rate - a.rate || b.conns - a.conns || (a.id < b.id ? -1 : 1));
  const used = new Set(v.rows.flatMap((r) => r.paths.map((p) => p.flow.upstream)));
  for (const h of inp.down ?? []) if (placed(h) && !used.has(h.label)) v.down.push(stopOf(h));
  return v;
}

export interface CountryShare { country: string; name: string; share: number; you: boolean }

// shares: which country sites see the traffic come from, by bytes (by
// connections while nothing moves).
export function shares(v: View, you?: MapHop): CountryShare[] {
  const m = new Map<string, { name: string; w: number }>();
  const idle = v.rate < 1;
  let total = 0;
  for (const r of v.rows) {
    for (const p of r.paths) {
      const e = exitOf(p.flow.hops ?? []);
      if (!e) continue;
      const w = idle ? p.flow.conns : p.rate;
      const c = m.get(e.country) ?? { name: e.countryName || e.country, w: 0 };
      c.w += w;
      total += w;
      m.set(e.country, c);
    }
  }
  return [...m].map(([country, c]) => ({ country, name: c.name, share: total ? c.w / total : 0, you: country === you?.country }))
    .sort((a, b) => b.share - a.share);
}

// exitCountries lists every country a row leaves from.
export function exitCountries(r: Row): Set<string> {
  return new Set(r.paths.map((p) => exitOf(p.flow.hops ?? [])?.country ?? ''));
}

// ---- live ----

const HOLD_MS = 8000; // a flow stays this long after its last connection closed

// Smoother eases rates between polls and keeps a flow for a moment after it
// ended: apps open and close connections all the time, and lines blinking in
// and out say nothing.
export class Smoother {
  private held = new Map<string, { f: MapFlow; at: number }>();

  update(flows: MapFlow[], now: number): MapFlow[] {
    const seen = new Set<string>();
    for (const f of flows) {
      const k = flowKey(f);
      seen.add(k);
      const old = this.held.get(k)?.f;
      this.held.set(k, { at: now, f: old ? { ...f, rateUp: ease(old.rateUp, f.rateUp), rateDown: ease(old.rateDown, f.rateDown) } : f });
    }
    for (const [k, h] of this.held) {
      if (seen.has(k)) continue;
      if (now - h.at > HOLD_MS) this.held.delete(k);
      else h.f = { ...h.f, conns: 0, quic: 0, rateUp: ease(h.f.rateUp, 0), rateDown: ease(h.f.rateDown, 0) };
    }
    return [...this.held.values()].map((h) => h.f);
  }

  clear() { this.held.clear(); }
}

function ease(from: number, to: number): number {
  const v = (from || 0) + ((to || 0) - (from || 0)) * 0.5;
  return v < 1 ? 0 : v;
}

// ---- the last 30 minutes ----

export const SPAN = 30 * 60; // seconds
const AROUND = 20; // a moment is averaged over the samples this close

interface Sample { at: number; flows: { id: number; up: number; down: number; conns: number; quic?: number }[]; down: MapHop[] }

export class History {
  samples: Sample[] = [];
  events: MapEvent[] = [];
  private paths = new Map<number, MapFlow>();

  get last(): number { return this.samples.length ? this.samples[this.samples.length - 1].at : 0; }

  // merge adds an answer that starts after `last`; whole = it holds everything.
  merge(r: MapHistoryResult, whole: boolean) {
    if (whole) { this.samples = []; this.events = []; this.paths.clear(); }
    for (const p of r.paths ?? []) this.paths.set(p.id, p.flow);
    for (const s of r.samples ?? []) this.samples.push({ at: s.at, flows: s.flows ?? [], down: s.down ?? [] });
    const known = new Set(this.events.map((e) => `${e.at}|${e.kind}|${e.name}`));
    for (const e of r.events ?? []) if (!known.has(`${e.at}|${e.kind}|${e.name}`)) this.events.push(e);
    const oldest = this.last - SPAN;
    this.samples = this.samples.filter((s) => s.at >= oldest);
    this.events = this.events.filter((e) => e.at >= oldest);
  }

  private nearest(t: number): Sample | undefined {
    let best: Sample | undefined;
    for (const s of this.samples) if (!best || Math.abs(s.at - t) < Math.abs(best.at - t)) best = s;
    return best && Math.abs(best.at - t) <= AROUND ? best : undefined;
  }

  flowsAt(t: number): MapFlow[] {
    const sum = new Map<number, { up: number; down: number; conns: number; quic: number }>();
    let weight = 0;
    for (const s of this.samples) {
      const w = 1 - Math.abs(s.at - t) / AROUND;
      if (w <= 0) continue;
      weight += w;
      for (const f of s.flows) {
        const o = sum.get(f.id) ?? { up: 0, down: 0, conns: 0, quic: 0 };
        o.up += f.up * w; o.down += f.down * w; if (f.conns >= o.conns) { o.conns = f.conns; o.quic = f.quic ?? 0; }
        sum.set(f.id, o);
      }
    }
    const out: MapFlow[] = [];
    for (const [id, o] of sum) {
      const f = this.paths.get(id);
      if (f) out.push({ ...f, rateUp: o.up / weight, rateDown: o.down / weight, conns: o.conns, quic: o.quic, bytesUp: 0, bytesDown: 0 });
    }
    return out;
  }

  downAt(t: number): MapHop[] { return this.nearest(t)?.down ?? []; }

  // bands: traffic per row over time, for the timeline.
  bands(): Band[] {
    const by = new Map<string, Band>();
    this.samples.forEach((s, i) => {
      for (const f of s.flows) {
        const flow = this.paths.get(f.id);
        if (!flow) continue;
        const id = rowId(flow);
        let b = by.get(id);
        if (!b) by.set(id, (b = { id, color: colorOf(flow, false), total: 0, rates: new Float64Array(this.samples.length) }));
        b.rates[i] += f.up + f.down;
        b.total += f.up + f.down;
      }
    });
    return [...by.values()].sort((a, b) => b.total - a.total);
  }
}

export interface Band { id: string; color: string; total: number; rates: Float64Array }

// ---- text ----

// ifaceLabel splits a rule target into its name and what kind of thing it is.
export function ifaceLabel(iface: string): { name: string; kind: string } {
  const m = /^(xrayset|xraysub|xray|proxy):(.*)$/.exec(iface);
  if (!m) return { name: iface, kind: iface ? 'interface' : '' };
  const several = m[2].includes(',');
  const kind = { xrayset: 'set', xraysub: 'subscription', xray: several ? 'xray outbounds' : 'xray outbound', proxy: several ? 'proxies' : 'proxy' }[m[1]]!;
  return { name: m[2].split(',').join(', '), kind };
}

// serverPlace is where a path leaves to the internet, and through what.
export function serverOf(p: Path): { label: string; city: string; hop?: MapHop } {
  const hops = p.flow.hops ?? [];
  const server = hops.find((h) => h.role === 'server');
  const exit = hops.find((h) => h.role === 'exit' && placed(h)) ?? server;
  return { label: p.flow.upstream || server?.label || '', city: exit ? hopCity(exit) : '', hop: server };
}

export function destCity(p: Path): string {
  const d = (p.flow.hops ?? []).find((h) => h.role === 'dest');
  if (!d) return '';
  return d.anycast ? 'nearest edge' : hopCity(d);
}
