// Draws the map: a globe or a flow diagram of the same View on one canvas,
// and places the HTML labels ("pins") over it. The component owns the DOM
// and the pointer events; this file owns geometry, camera and motion.
//
// Each app is a coloured strand. Strands that share a hop run side by side
// as one bundle and split where they part, so a glance shows what goes
// through which server.

import { geoCircle, geoOrthographic, geoPath } from 'd3-geo';
import { feature, mesh } from 'topojson-client';
import { atlasId } from './iso';
import type { Path, Row, Stop, View } from './model';
import { hopCity } from './types';

export type Mode = 'globe' | 'flow';
export interface Insets { l: number; t: number; r: number; b: number }

export interface Pin {
  id: string;
  kind: 'you' | 'server' | 'app';
  title: string;
  sub: string;
  state: string; // '' | ok | flaky | down
  unsure: boolean; // a best guess (pool node)
  row?: Row;
  stops: Stop[]; // what sits here
  rows: string[]; // rows that pass through
}

type Vec = [number, number, number];

const N = 44; // points per strand
const LABEL_PITCH = 44, ROW_PITCH = 37; // px between label centres in a column
const BADGES = 14; // app badges on the globe; the rest are dots
const RAD = Math.PI / 180;
const TAU = Math.PI * 2;
const STATE_COLOR: Record<string, string> = { ok: '#5fd07a', flaky: '#ffc857', down: '#ff6f6f' };

const lerp = (a: number, b: number, t: number) => a + (b - a) * t;
const clamp = (v: number, a: number, b: number) => Math.max(a, Math.min(b, v));
const ease = (t: number) => (t < 0.5 ? 4 * t * t * t : 1 - Math.pow(-2 * t + 2, 3) / 2);
// 0 at 1 KB/s, 1 at 10 MB/s: traffic spans four orders of magnitude.
const scale = (rate: number) => clamp(Math.log10(Math.max(rate, 1) / 1000) / 4, 0, 1);

function vec([lon, lat]: [number, number]): Vec {
  const a = lon * RAD, b = lat * RAD;
  return [Math.cos(b) * Math.cos(a), Math.cos(b) * Math.sin(a), Math.sin(b)];
}

// arc samples the raised great circle between two spots.
function arc(a: Vec, b: Vec): Float32Array {
  const dot = clamp(a[0] * b[0] + a[1] * b[1] + a[2] * b[2], -1, 1);
  if (dot < -0.999) b = vec([Math.atan2(b[1], b[0]) / RAD + 3, Math.asin(b[2]) / RAD * 0.97]);
  const d = Math.acos(clamp(a[0] * b[0] + a[1] * b[1] + a[2] * b[2], -1, 1));
  const lift = Math.min(0.4, d * 0.36), sin = Math.sin(d) || 1;
  const out = new Float32Array(N * 3);
  for (let i = 0; i < N; i++) {
    const t = i / (N - 1), p = Math.sin((1 - t) * d) / sin, q = Math.sin(t * d) / sin, k = 1 + Math.sin(Math.PI * t) * lift;
    for (let c = 0; c < 3; c++) out[i * 3 + c] = (p * a[c] + q * b[c]) * k;
  }
  return out;
}

interface Strand {
  key: string;
  alt: string; // what it turns into when the view or the path changes
  row: Row;
  rate: number;
  w: number; // drawn width; glides to toW
  toW: number;
  world?: Float32Array; // globe: the arc in 3D
  off: number; // globe: distance from the bundle's middle; glides to toOff
  toOff: number;
  home?: Float32Array; // flow: where it belongs
  pts: Float32Array; // on screen now: x, y, visible
  al: number;
}
interface Node {
  id: string;
  alt: string;
  pin: Pin;
  labelled: boolean;
  at?: Vec; // globe
  home?: { x: number; y: number; w: number; h: number }; // flow
  x: number; y: number; w: number; h: number;
  v: number; // 0 = behind the globe
}
interface Layout { strands: Map<string, Strand>; nodes: Map<string, Node> }
interface Camera { lon: number; lat: number; r: number; ox: number; oy: number }

let atlas: { land: any; borders: any; byId: Map<number, any> } | null = null;
async function loadAtlas() {
  if (atlas) return;
  // Bundled with the app (no CDN: it must work offline), in its own chunk.
  const mod: any = await import('world-atlas/countries-110m.json');
  const world = mod.default ?? mod;
  const land: any = feature(world, world.objects.countries);
  atlas = {
    land,
    borders: mesh(world, world.objects.countries, (a: any, b: any) => a !== b),
    byId: new Map(land.features.map((f: any) => [Number(f.id), f])),
  };
}

export class Scene {
  // room: how wide a label may get before it runs into the next column.
  onPins: (pins: Pin[], hidden: number, room: number) => void = () => {};
  onManual: (manual: boolean) => void = () => {};
  // Where the pin elements are, filled in by the component.
  els = new Map<string, HTMLElement>();
  card: { id: string; el: HTMLElement } | null = null;
  reduced = false;
  time = Date.now(); // the moment shown, for day and night

  private cx: CanvasRenderingContext2D;
  private W = 0; private H = 0; private dpr = 1;
  private free: Insets = { l: 0, t: 0, r: 0, b: 0 };
  private mode: Mode = 'globe';
  private view: View = { rows: [], down: [], rate: 0, conns: 0 };
  private tint = new Map<number, number>(); // atlas id → share
  private focus: Set<string> | null = null; // lit rows
  private picked: Set<string> | null = null; // rows the camera looks at
  private lay: Layout = { strands: new Map(), nodes: new Map() };
  private from: { strands: Map<string, Strand>; sAlt: Map<string, Strand>; nodes: Map<string, Node>; nAlt: Map<string, Node>; t0: number; dur: number } | null = null;
  private switching = false; // gliding from one view to the other
  private sig = '';
  private order = new Map<string, number>();
  private badges = new Set<string>();
  private phase = new Map<string, number>();
  private pinAt = new Map<string, { x: number; y: number }>();
  private sizes = new Map<string, [number, number]>();
  private cam: Camera = { lon: 10, lat: 30, r: 0, ox: 0, oy: 0 };
  private aim: Camera = { ...this.cam };
  private manual = false;
  private globeMix = 1;
  private raf = 0;
  private last = 0;
  private busyUntil = 0;
  private ortho = geoOrthographic().clipAngle(90).precision(0.5);
  private path: any;

  constructor(private cv: HTMLCanvasElement) {
    this.cx = cv.getContext('2d')!;
    this.path = geoPath(null as any, this.cx);
    void loadAtlas();
  }

  start() {
    const frame = (ts: number) => {
      this.raf = requestAnimationFrame(frame);
      // Full rate only while something other than the dashes moves.
      if (ts < this.busyUntil || ts - this.last > 30) this.draw(ts);
    };
    this.raf = requestAnimationFrame(frame);
  }
  stop() { cancelAnimationFrame(this.raf); }
  private busy(ms: number) { this.busyUntil = Math.max(this.busyUntil, performance.now() + ms); }

  resize(w: number, h: number, free: Insets) {
    this.dpr = Math.min(2, window.devicePixelRatio || 1);
    this.W = w; this.H = h; this.free = free;
    this.cv.width = Math.round(w * this.dpr);
    this.cv.height = Math.round(h * this.dpr);
    this.build();
    this.reframe(!this.manual || this.cam.r === 0, this.cam.r === 0);
  }

  setMode(m: Mode) {
    if (m === this.mode) return;
    this.mode = m;
    this.snap(1000);
    this.switching = !!this.from;
    this.sig = '';
    this.build(true);
  }

  setView(v: View, countries: { country: string; share: number }[]) {
    this.view = v;
    this.tint.clear();
    for (const c of countries) { const id = atlasId(c.country); if (id) this.tint.set(id, c.share); }
    this.build();
    this.reframe(false);
  }

  // setFocus lights the given rows and dims the rest; turn = look at them.
  setFocus(rows: Set<string> | null, turn: boolean) {
    this.focus = rows;
    if (!turn) return;
    this.picked = rows;
    this.build();
    this.setManual(false);
    this.reframe(true);
  }

  measure() { for (const [id, el] of this.els) this.sizes.set(id, [el.offsetWidth, el.offsetHeight]); }

  // ---- camera ----

  private get rect() {
    const f = this.free;
    return { x: (f.l + this.W - f.r) / 2, y: (f.t + this.H - f.b) / 2, w: Math.max(120, this.W - f.l - f.r), h: Math.max(120, this.H - f.t - f.b) };
  }
  private setManual(m: boolean) { if (m !== this.manual) { this.manual = m; this.onManual(m); } }

  recenter() { this.setManual(false); this.reframe(true); }

  drag(dx: number, dy: number) {
    if (this.mode !== 'globe') return;
    const k = 1 / RAD / this.cam.r;
    this.cam.lon -= dx * k;
    this.cam.lat = clamp(this.cam.lat + dy * k, -80, 80);
    this.aim = { ...this.cam };
    this.setManual(true);
    this.busy(200);
  }
  zoom(factor: number) {
    if (this.mode !== 'globe') return;
    const g = this.rect, base = Math.min(g.w, g.h) / 2;
    this.aim = { ...this.aim, r: clamp(this.aim.r * factor, base * 0.8, base * 9) };
    this.setManual(true);
    this.busy(600);
  }

  // fit is the camera that shows the given spots, and the arcs between
  // them, as large as they go.
  private fit(at: Vec[], arcs: Float32Array[]): Camera {
    const g = this.rect, base = Math.min(g.w, g.h) / 2;
    if (!at.length) return { lon: this.cam.lon, lat: 25, r: base * 0.96, ox: 0, oy: 0 };
    // The angle that keeps every spot well in front, then the most central
    // one. Tried out rather than computed: the middle of a Tehran–San
    // Francisco path is the North Pole, which is no way to look at it.
    let lon = 0, lat = 0, best = -Infinity;
    for (let la = -35; la <= 45; la += 5) for (let lo = -180; lo < 180; lo += 5) {
      const f = vec([lo, la]);
      let least = 1, sum = 0;
      for (const v of at) { const z = f[0] * v[0] + f[1] * v[1] + f[2] * v[2]; least = Math.min(least, z); sum += z; }
      const score = Math.min(least, 0.3) * 10 + sum / at.length;
      if (score > best) { best = score; lon = lo; lat = la; }
    }
    let x0 = Infinity, x1 = -Infinity, y0 = Infinity, y1 = -Infinity;
    const cover = (v: Vec) => {
      const p = turn(v, lon, lat), L = Math.hypot(p[0], p[1]);
      const k = p[2] < 0 && L < 1 ? 1 / (L || 1) : 1; // behind the globe: its edge
      x0 = Math.min(x0, p[0] * k); x1 = Math.max(x1, p[0] * k);
      y0 = Math.min(y0, p[1] * k); y1 = Math.max(y1, p[1] * k);
    };
    at.forEach(cover);
    for (const a of arcs) for (let i = 9; i < N - 9; i += 6) cover([a[i * 3], a[i * 3 + 1], a[i * 3 + 2]]);
    const r = clamp(Math.min((g.w - 130) / Math.max(0.05, x1 - x0), (g.h - 110) / Math.max(0.05, y1 - y0)), base * 0.96, base * 2.6);
    const slackX = Math.max(0, r - g.w / 2 + 14), slackY = Math.max(0, r - g.h / 2 + 14);
    return { lon, lat, r, ox: clamp((-(x0 + x1) / 2) * r, -slackX, slackX), oy: clamp(((y0 + y1) / 2) * r, -slackY, slackY) };
  }

  // reframe turns the camera to the lit paths (or all of them). Unless
  // forced it only moves when something would be out of view, or everything
  // would fit much larger.
  private reframe(force: boolean, jump = false) {
    if (this.manual && !force) return;
    const spots = new Map<string, Vec>(), arcs = new Map<string, Float32Array>();
    for (const r of this.view.rows) {
      if (this.picked && !this.picked.has(r.id)) continue;
      for (const p of r.paths) p.stops.forEach((s, i) => {
        if (!spots.has(s.place)) spots.set(s.place, vec(s.at));
        const a = p.stops[i - 1], k = a && `${a.place}>${s.place}`;
        if (a && a.place !== s.place && !arcs.has(k!)) arcs.set(k!, arc(vec(a.at), vec(s.at)));
      });
    }
    if (!this.picked) for (const s of this.view.down) spots.set(s.place, vec(s.at));
    const at = [...spots.values()], next = this.fit(at, [...arcs.values()]);
    if (!force) {
      const g = this.rect, a = this.aim;
      const out = at.some((v) => {
        const p = turn(v, a.lon, a.lat);
        return Math.abs(p[0] * a.r + a.ox) > g.w / 2 - 6 || Math.abs(-p[1] * a.r + a.oy) > g.h / 2 - 6 || p[2] < -0.1;
      });
      if (!out && next.r < a.r * 1.4) return;
      if (out && Math.abs(turnTo(a.lon, next.lon) - a.lon) < 4 && Math.abs(next.lat - a.lat) < 4 && Math.abs(next.r / a.r - 1) < 0.05) return;
    }
    this.aim = next;
    if (jump) this.cam = { ...next };
    this.busy(1600);
  }

  private moveCamera(dt: number, ts: number) {
    const k = this.reduced ? 1 : 1 - Math.exp(-dt * 4), c = this.cam, a = this.aim;
    // A slow sway keeps the globe reading as a ball, not a picture.
    const base = Math.min(this.rect.w, this.rect.h) / 2;
    const sway = this.reduced || this.manual ? 0 : (5 * base / a.r) * Math.sin(ts / 9000);
    c.lon = lerp(c.lon, turnTo(c.lon, a.lon + sway), k);
    c.lat = lerp(c.lat, a.lat, k);
    c.r = lerp(c.r, a.r, k);
    c.ox = lerp(c.ox, a.ox, k);
    c.oy = lerp(c.oy, a.oy, k);
  }

  // ---- structure: which strands and nodes there are ----

  private build(changed = false) {
    const next = this.mode === 'globe' ? this.globeLayout() : this.flowLayout();
    const sig = [...next.lay.strands.keys()].join('\n');
    if (sig !== this.sig) {
      if (this.sig && !changed) this.snap(850);
      this.sig = sig;
    }
    // Carry on from what is on screen; place() glides the rest of the way.
    for (const [k, s] of next.lay.strands) {
      const o = this.lay.strands.get(k);
      if (o) { s.pts = o.pts; s.al = o.al; s.w = o.w; s.off = o.off; }
    }
    for (const [k, n] of next.lay.nodes) {
      const o = this.lay.nodes.get(k);
      if (o && n.home) { n.x = o.x; n.y = o.y; n.w = o.w; n.h = o.h; }
    }
    this.lay = next.lay;
    this.onPins([...next.lay.nodes.values()].filter((n) => n.labelled).map((n) => n.pin), next.hidden, next.room);
  }

  // snap keeps what is on screen, for the new layout to glide from.
  private snap(dur: number) {
    if (this.reduced) { this.from = null; return; }
    const strands = new Map<string, Strand>(), sAlt = new Map<string, Strand>();
    for (const [k, s] of this.lay.strands) {
      const c = { ...s, pts: s.pts.slice() };
      strands.set(k, c);
      if (!sAlt.has(s.alt)) sAlt.set(s.alt, c);
    }
    const nodes = new Map<string, Node>(), nAlt = new Map<string, Node>();
    for (const [k, n] of this.lay.nodes) { const c = { ...n }; nodes.set(k, c); if (!nAlt.has(n.alt)) nAlt.set(n.alt, c); }
    this.from = { strands, sAlt, nodes, nAlt, t0: performance.now(), dur };
    this.busy(dur + 100);
  }

  private serverPin(id: string, stops: Stop[], rows: Set<string>, flow: boolean): Pin {
    const seen = new Map<string, Stop>();
    for (const s of stops) if (!seen.has(s.hop.role + s.hop.label)) seen.set(s.hop.role + s.hop.label, s);
    // An exit is its server's own way out: name the server.
    const named = [...seen.values()].filter((s) => s.hop.role !== 'exit');
    const show = named.length ? named : [...seen.values()];
    const states = show.map((s) => s.hop.state || '');
    const out = states.filter((s) => s === 'down').length;
    const state = out && out === states.length ? 'down' : out || states.includes('flaky') ? 'flaky' : states.includes('ok') ? 'ok' : '';
    const city = hopCity(show[0].hop);
    const one = show.length === 1 ? show[0].hop : null;
    const ms = one?.ms ? `${one.ms} ms` : '';
    const health = state === 'down' ? 'down' : out ? `${out} down` : state === 'flaky' ? ['unstable', ms].filter(Boolean).join(' · ') : ms;
    const names = one ? one.label : `${show.length} servers`;
    return {
      id, kind: 'server', state, stops: [...seen.values()], rows: [...rows],
      unsure: show.every((s) => s.hop.uncertain),
      title: flow ? names : city || names,
      // The narrower flow labels lose their end first: health leads there.
      sub: (flow ? [health, city] : [names, health]).filter(Boolean).join(' · '),
    };
  }

  private globeLayout(): { lay: Layout; hidden: number; room: number } {
    const strands = new Map<string, Strand>(), nodes = new Map<string, Node>();
    const edges = new Map<string, Strand[]>();
    const servers = new Map<string, { stops: Stop[]; rows: Set<string>; w: number }>();
    const dests = new Map<string, { row: Row; stop: Stop; rate: number }>();
    let you: Stop | undefined;
    for (const row of this.view.rows) {
      for (const p of row.paths) {
        const ss = p.stops;
        for (let i = 0; i < ss.length; i++) {
          const s = ss[i];
          if (s.hop.role === 'you') you = s;
          else if (s.hop.role === 'dest') {
            const id = `a|${row.id}|${s.place}`, d = dests.get(id);
            if (d) d.rate += p.rate; else dests.set(id, { row, stop: s, rate: p.rate });
          } else {
            const n = servers.get(s.place) ?? { stops: [], rows: new Set<string>(), w: 0 };
            n.stops.push(s); n.rows.add(row.id);
            servers.set(s.place, n);
          }
          if (!i || ss[i - 1].place === s.place) continue;
          const a = ss[i - 1], edge = `${a.place}>${s.place}`, key = `${row.id}|${edge}`;
          let st = strands.get(key);
          if (!st) {
            const role = s.hop.role;
            st = { key, alt: `${row.id}|${role}`, row, rate: 0, w: 0, toW: 0, world: arc(vec(a.at), vec(s.at)), off: 0, toOff: 0, pts: new Float32Array(N * 3), al: 0 };
            strands.set(key, st);
            const list = edges.get(edge) ?? [];
            list.push(st);
            edges.set(edge, list);
          }
          st.rate += p.rate;
        }
      }
    }
    for (const [edge, list] of edges) {
      list.sort((a, b) => (a.row.id < b.row.id ? -1 : 1)); // fixed lanes in the bundle
      let total = -1.2;
      for (const s of list) { s.w = s.toW = 1.5 + 5.3 * scale(s.rate); total += s.w + 1.2; }
      let o = -total / 2;
      for (const s of list) { s.off = s.toOff = o + s.w / 2; o += s.w + 1.2; }
      for (const place of edge.split('>')) { const n = servers.get(place); if (n) n.w = Math.max(n.w, total); }
    }
    const node = (id: string, alt: string, at: [number, number], size: number, pin: Pin, labelled: boolean) =>
      nodes.set(id, { id, alt, pin, labelled, at: vec(at), x: 0, y: 0, w: size, h: size, v: 0 });

    for (const [place, n] of servers) node(`s|${place}`, `s|${place}`, n.stops[0].at, clamp(n.w + 5, 11, 30), this.serverPin(`s|${place}`, n.stops, n.rows, false), true);
    for (const s of this.view.down) {
      const id = `s|${s.place}`, have = nodes.get(id);
      if (!have) node(id, id, s.at, 11, this.serverPin(id, [s], new Set(), false), true);
      else if (!have.pin.stops.some((x) => x.hop.label === s.hop.label)) {
        have.pin = this.serverPin(id, [...have.pin.stops, s], new Set(have.pin.rows), false);
      }
    }
    if (you) node('you', 'you', you.at, 13, { id: 'you', kind: 'you', title: hopCity(you.hop) || 'You', sub: 'This Mac', state: '', unsure: false, stops: [you], rows: [] }, true);

    // Badges for the busiest destinations; one that has a badge keeps it
    // until another is clearly busier.
    const rank = (id: string, rate: number, kind: string) => (rate + 1) * (this.badges.has(id) ? 1.8 : 1) * (kind === 'leak' ? 1e6 : 1);
    const top = [...dests].sort((a, b) => rank(b[0], b[1].rate, b[1].row.kind) - rank(a[0], a[1].rate, a[1].row.kind));
    this.badges = new Set(top.slice(0, BADGES).map((d) => d[0]));
    for (const [id, d] of dests) {
      const big = this.badges.has(id) || !!this.picked?.has(d.row.id);
      node(id, `a|${d.row.id}`, d.stop.at, big ? 7 : 5, this.appPin(id, d.row, d.stop), big);
    }
    return { lay: { strands, nodes }, hidden: 0, room: 170 };
  }

  private appPin(id: string, row: Row, stop: Stop): Pin {
    return { id, kind: 'app', title: row.name, sub: '', state: '', unsure: false, row, stops: [stop], rows: [row.id] };
  }

  private flowLayout(): { lay: Layout; hidden: number; room: number } {
    const strands = new Map<string, Strand>(), nodes = new Map<string, Node>();
    const x0 = this.free.l + 14, x1 = this.W - this.free.r - (this.rect.w > 900 ? 190 : 146);
    const y0 = this.free.t + 46, y1 = this.H - this.free.b - 12;
    interface Lane { id: string; row: Row; pool: string; server: string; rate: number; w: number; path: Path }

    // The busiest rows that fit.
    const room = Math.max(3, Math.floor((y1 - y0) / ROW_PITCH) + 1);
    const all = this.view.rows.filter((r) => r.paths.length);
    const rows = all.slice(0, room);
    const lanes = new Map<string, Lane>();
    const stops = { pool: new Map<string, { s: Stop[]; rows: Set<string> }>(), server: new Map<string, { s: Stop[]; rows: Set<string> }>() };
    let you: Stop | undefined;
    for (const row of rows) for (const p of row.paths) {
      const hops = p.flow.hops ?? [];
      const y = p.stops.find((s) => s.hop.role === 'you'); if (y) you = y;
      const pool = hops.find((h) => h.role === 'pool'), server = hops.find((h) => h.role === 'server'), exit = hops.find((h) => h.role === 'exit');
      const id = `${row.id}|${pool?.label ?? ''}|${server?.label ?? ''}`;
      const l = lanes.get(id);
      if (l) l.rate += p.rate; else lanes.set(id, { id, row, pool: pool?.label ?? '', server: server?.label ?? '', rate: p.rate, w: 0, path: p });
      for (const [k, h] of [['pool', pool], ['server', server]] as const) {
        if (!h) continue;
        // In this view a server is named with the place it exits from.
        const at = k === 'server' && exit?.precision ? { ...exit, role: 'server', label: h.label, state: h.state, ms: h.ms } : h;
        const n = stops[k].get(h.label) ?? { s: [], rows: new Set<string>() };
        n.s.push({ hop: at, place: `${k}|${h.label}`, at: [at.lon, at.lat] });
        n.rows.add(row.id);
        stops[k].set(h.label, n);
      }
    }

    // Lanes keep their order while the paths stay the same: re-sorting by
    // rate on every poll would have them swap places all the time.
    const known = [...lanes.keys()].every((k) => this.order.has(k)) && this.order.size === lanes.size;
    if (!known) {
      const sum = new Map<string, number>(), rowTop = new Map<string, Lane>();
      for (const l of lanes.values()) {
        sum.set(l.server, (sum.get(l.server) ?? 0) + l.rate);
        const t = rowTop.get(l.row.id);
        if (!t || l.rate > t.rate) rowTop.set(l.row.id, l);
      }
      const rankOf = (k: string) => ({ route: 0, direct: 1, leak: 2 }[k] ?? 0);
      const sorted = [...lanes.values()].sort((a, b) => {
        const A = rowTop.get(a.row.id)!, B = rowTop.get(b.row.id)!;
        return rankOf(a.row.kind) - rankOf(b.row.kind) || sum.get(B.server)! - sum.get(A.server)! || (A.server < B.server ? -1 : A.server > B.server ? 1 : 0)
          || (A.pool < B.pool ? -1 : A.pool > B.pool ? 1 : 0) || B.row.rate - A.row.rate || (a.row.id < b.row.id ? -1 : a.row.id > b.row.id ? 1 : 0) || b.rate - a.rate;
      });
      this.order = new Map(sorted.map((l, i) => [l.id, i]));
    }
    const list = [...lanes.values()].sort((a, b) => this.order.get(a.id)! - this.order.get(b.id)!);

    // Few rows in a tall window (full screen): spread out and draw bolder.
    const roomy = clamp((y1 - y0) / ((rows.length + 1) * ROW_PITCH * 1.2), 1, 1.6);
    let sum = 0;
    for (const l of list) sum += (l.w = (3 + 30 * scale(l.rate)) * roomy);
    const k = Math.min(1, ((y1 - y0) * 0.6) / (sum || 1));
    for (const l of list) l.w *= k;

    const cols: { x: number; of: (l: Lane) => string; pitch: number }[] = [{ x: 0, of: () => 'you', pitch: 0 }];
    if (stops.pool.size) cols.push({ x: 0, of: (l) => (l.pool ? `s|pool|${l.pool}` : `~${l.id}`), pitch: LABEL_PITCH * roomy });
    if (stops.server.size) cols.push({ x: 0, of: (l) => (l.server ? `s|server|${l.server}` : `~${l.id}`), pitch: LABEL_PITCH * roomy });
    cols.push({ x: 0, of: (l) => `a|${l.row.id}`, pitch: ROW_PITCH * roomy });
    cols.forEach((c, i) => { c.x = lerp(x0, x1, i / (cols.length - 1)); });

    const ys = cols.map((c) => {
      const groups: { id: string; ls: Lane[] }[] = [];
      for (const l of list) {
        const id = c.of(l);
        let gr = groups.find((q) => q.id === id);
        if (!gr) groups.push((gr = { id, ls: [] }));
        gr.ls.push(l);
      }
      // Far enough apart for their labels, closer when the column is full.
      const size = groups.map((q) => q.ls.reduce((b, l) => b + l.w, 0));
      const gaps = groups.map((q, i) => {
        if (!i) return 0;
        const bare = q.id[0] === '~' && groups[i - 1].id[0] === '~';
        return Math.max(12, (bare ? 0 : c.pitch) - (size[i] + size[i - 1]) / 2);
      });
      const total = (a: number[]) => a.reduce((x, v) => x + v, 0);
      const squeeze = Math.min(1, (y1 - y0 - total(size)) / (total(gaps) || 1));
      let y = (y0 + y1 - total(size) - total(gaps) * squeeze) / 2;
      const pos = new Map<string, number>();
      for (const [i, q] of groups.entries()) {
        y += gaps[i] * squeeze;
        const top = y;
        for (const l of q.ls) { pos.set(l.id, y + l.w / 2); y += l.w; }
        const home = { x: c.x, y: (top + y) / 2, w: 9, h: Math.max(6, y - top + 3) };
        const at = { ...home, home, v: 1 };
        if (q.id === 'you') nodes.set('you', { id: 'you', alt: 'you', labelled: true, ...at, pin: { id: 'you', kind: 'you', title: 'This Mac', sub: you ? hopCity(you.hop) : '', state: '', unsure: false, stops: you ? [you] : [], rows: [] } });
        else if (q.id[0] === 'a') {
          const r = q.ls[0].row, p = q.ls[0].path;
          nodes.set(q.id, { id: q.id, alt: q.id, labelled: true, ...at, pin: this.appPin(q.id, r, p.stops[p.stops.length - 1]) });
        } else if (q.id[0] === 's') {
          const n = stops[q.id.startsWith('s|pool|') ? 'pool' : 'server'].get(q.id.split('|').slice(2).join('|'))!;
          nodes.set(q.id, { id: q.id, alt: `s|${n.s[0].hop.precision === 'city' ? `c|${n.s[0].hop.country}|${n.s[0].hop.city}` : `k|${n.s[0].hop.country}`}`, labelled: true, ...at, pin: this.serverPin(q.id, n.s, n.rows, true) });
        }
      }
      return pos;
    });
    const serverCol = cols.length - 2;
    this.view.down.forEach((s, i) => {
      const id = `s|server|${s.hop.label}`;
      const home = { x: cols[serverCol].x, y: this.free.t + 12 + i * LABEL_PITCH, w: 9, h: 9 };
      if (serverCol > 0 && !nodes.has(id)) nodes.set(id, { id, alt: `s|${s.place}`, labelled: true, ...home, home, v: 1, pin: this.serverPin(id, [s], new Set(), true) });
    });

    // One ribbon per lane and column pair.
    for (const l of list) for (let c = 0; c < cols.length - 1; c++) {
      const role = c === cols.length - 2 ? 'dest' : c === serverCol - 1 && stops.server.size ? 'server' : 'pool';
      const key = `${l.id}|${c}`, pts = new Float32Array(N * 3), w = Math.max(1.6, l.w - 1.2);
      for (let i = 0; i < N; i++) {
        const u = i / (N - 1), s = u * u * (3 - 2 * u);
        pts[i * 3] = lerp(cols[c].x, cols[c + 1].x, u);
        pts[i * 3 + 1] = lerp(ys[c].get(l.id)!, ys[c + 1].get(l.id)!, s);
        pts[i * 3 + 2] = 1;
      }
      strands.set(key, { key, alt: `${l.row.id}|${role}`, row: l.row, rate: l.rate, w, toW: w, off: 0, toOff: 0, home: pts, pts: pts.slice(), al: 0 });
    }
    return { lay: { strands, nodes }, hidden: all.length - rows.length, room: clamp((x1 - x0) / (cols.length - 1) - 52, 60, 170) };
  }

  // ---- per frame ----

  // place works out the screen geometry for the current camera, gliding from
  // the last layout while a change is fresh.
  private place(dt: number): number {
    const k = this.reduced ? 1 : 1 - Math.exp(-dt * 4);
    const c = this.cam, g = this.rect, X = g.x + c.ox, Y = g.y + c.oy;
    const f = this.from, t = f ? clamp((performance.now() - f.t0) / f.dur, 0, 1) : 1, e = ease(t);
    if (t >= 1) { this.from = null; this.switching = false; }
    const mid = new Float32Array(N * 3);
    for (const [key, s] of this.lay.strands) {
      const o = f && t < 1 ? f.strands.get(key) ?? f.sAlt.get(s.alt) : undefined;
      let pts = new Float32Array(N * 3);
      s.w = lerp(s.w, s.toW, k);
      s.off = lerp(s.off, s.toOff, k);
      if (s.world) {
        for (let i = 0; i < N; i++) {
          const v = turn([s.world[i * 3], s.world[i * 3 + 1], s.world[i * 3 + 2]], c.lon, c.lat);
          mid[i * 3] = X + v[0] * c.r; mid[i * 3 + 1] = Y - v[1] * c.r;
          mid[i * 3 + 2] = v[2] > 0 || v[0] * v[0] + v[1] * v[1] > 1 ? 1 : 0;
        }
        for (let i = 0; i < N; i++) {
          const a = Math.max(0, i - 1) * 3, b = Math.min(N - 1, i + 1) * 3;
          const dx = mid[b] - mid[a], dy = mid[b + 1] - mid[a + 1], L = Math.hypot(dx, dy) || 1;
          const taper = Math.min(1, Math.sin((Math.PI * i) / (N - 1)) * 5); // together at both ends
          pts[i * 3] = mid[i * 3] - (dy / L) * s.off * taper;
          pts[i * 3 + 1] = mid[i * 3 + 1] + (dx / L) * s.off * taper;
          pts[i * 3 + 2] = mid[i * 3 + 2];
        }
      } else if (o) pts.set(s.home!);
      else pts = s.pts.map((v, i) => lerp(v, s.home![i], k));
      if (o) { for (let i = 0; i < pts.length; i++) pts[i] = lerp(o.pts[i], pts[i], e); s.al = lerp(o.al, 1, e); }
      else s.al = f && t < 1 ? e : 1;
      s.pts = pts;
    }
    for (const n of this.lay.nodes.values()) {
      const o = f && t < 1 ? f.nodes.get(n.id) ?? f.nAlt.get(n.alt) : undefined;
      if (n.at) {
        const v = turn(n.at, c.lon, c.lat);
        n.x = X + v[0] * c.r; n.y = Y - v[1] * c.r; n.v = v[2] > 0 ? 1 : 0;
      } else {
        const h = n.home!, q = o ? 1 : k;
        n.x = lerp(n.x, h.x, q); n.y = lerp(n.y, h.y, q); n.w = lerp(n.w, h.w, q); n.h = lerp(n.h, h.h, q); n.v = 1;
      }
      if (o) { n.x = lerp(o.x, n.x, e); n.y = lerp(o.y, n.y, e); n.v = lerp(o.v, n.v, e); }
      else if (f && t < 1) n.v *= e;
    }
    return e;
  }

  private draw(ts: number) {
    if (!this.W || !this.H) return;
    const dt = Math.min(0.06, Math.max(0, (ts - this.last) / 1000)), cx = this.cx;
    this.last = ts;
    this.moveCamera(dt, ts);
    const mix = this.mode === 'globe' ? 1 : 0;
    this.globeMix = this.reduced || Math.abs(this.globeMix - mix) < 0.01 ? mix : lerp(this.globeMix, mix, clamp(dt * 4, 0, 1));
    const e = this.place(dt);

    cx.setTransform(this.dpr, 0, 0, this.dpr, 0, 0);
    cx.fillStyle = '#121216';
    cx.fillRect(0, 0, this.W, this.H);
    if (this.globeMix > 0) this.globe(this.globeMix);

    if (this.from) for (const [k, s] of this.from.strands) {
      if (!this.lay.strands.has(k)) this.strand({ ...s, al: s.al * (1 - e) }, 0, false, true);
    }
    const lit = (r: string) => !this.focus || this.focus.has(r);
    const strands = [...this.lay.strands.values()];
    for (const s of strands) if (!lit(s.row.id)) this.strand(s, dt, true);
    for (const s of strands) if (lit(s.row.id)) this.strand(s, dt, false);
    this.drawNodes(ts, lit);
    this.placePins(lit);
    if (this.phase.size > 600) this.phase.clear();
  }

  private globe(al: number) {
    const cx = this.cx, c = this.cam, g = this.rect, X = g.x + c.ox, Y = g.y + c.oy, R = c.r;
    const disc = (r: number, fill: CanvasGradient | string) => { cx.fillStyle = fill; cx.beginPath(); cx.arc(X, Y, r, 0, TAU); cx.fill(); };
    cx.globalAlpha = al;
    let gr = cx.createRadialGradient(X, Y, R * 0.97, X, Y, R * 1.2);
    gr.addColorStop(0, 'rgba(110,150,230,.36)'); gr.addColorStop(0.3, 'rgba(90,125,205,.13)'); gr.addColorStop(1, 'rgba(80,110,190,0)');
    disc(R * 1.2, gr);
    gr = cx.createRadialGradient(X - R * 0.38, Y - R * 0.45, R * 0.05, X, Y, R);
    gr.addColorStop(0, '#2b3348'); gr.addColorStop(0.6, '#1a1f2d'); gr.addColorStop(1, '#10131c');
    disc(R, gr);
    if (atlas) {
      this.path.projection(this.ortho.rotate([-c.lon, -c.lat]).scale(R).translate([X, Y]));
      const shape = (s: any) => { cx.beginPath(); this.path(s); };
      shape(atlas.land); cx.fillStyle = '#4b5573'; cx.fill();
      for (const [id, share] of this.tint) {
        const f = atlas.byId.get(id);
        if (f) { shape(f); cx.fillStyle = `rgba(110,168,255,${0.16 + 0.5 * share})`; cx.fill(); }
      }
      shape(atlas.borders); cx.strokeStyle = '#232838'; cx.lineWidth = 0.7; cx.stroke();
      // Night: a few circles around the point opposite the sun, for a soft edge.
      const [slon, slat] = sun(this.time);
      cx.fillStyle = 'rgba(8,9,18,.048)';
      for (let r = 94; r > 70; r -= 2) { shape(geoCircle().center([slon + 180, -slat]).radius(r)()); cx.fill(); }
    }
    gr = cx.createRadialGradient(X - R * 0.3, Y - R * 0.35, R * 0.5, X, Y, R);
    gr.addColorStop(0, 'rgba(8,9,16,0)'); gr.addColorStop(1, 'rgba(8,9,16,.5)');
    disc(R, gr);
    cx.globalAlpha = 1;
  }

  private strand(s: Strand, dt: number, dim: boolean, still = false) {
    const cx = this.cx, p = s.pts, flow = !s.world, k = scale(s.rate), moving = s.rate >= 1 && !dim && !still;
    const phase = (this.phase.get(s.key) ?? 0) + (this.reduced ? 0 : dt * (24 + 95 * k));
    this.phase.set(s.key, phase % 1e5);
    const base = (dim ? 0.1 : s.rate >= 1 ? 1 : 0.55) * s.al;
    const line = (i: number, j: number) => {
      cx.beginPath(); cx.moveTo(p[i * 3], p[i * 3 + 1]);
      for (let q = i + 1; q <= j; q++) cx.lineTo(p[q * 3], p[q * 3 + 1]);
      cx.stroke();
    };
    cx.lineJoin = 'round';
    for (let i = 0; i < N - 1;) {
      const vis = p[i * 3 + 2] > 0.5;
      let j = i + 1;
      while (j < N - 1 && p[j * 3 + 2] > 0.5 === vis) j++;
      cx.lineCap = 'butt';
      cx.lineWidth = s.w;
      cx.strokeStyle = s.row.color;
      cx.globalAlpha = base * (vis ? (flow ? 0.62 : 0.82) : 0.13); // behind the globe: a hint
      cx.setLineDash(s.row.kind === 'leak' ? [7, 6] : []);
      line(i, j);
      if (vis && moving) {
        cx.globalAlpha = base * 0.85;
        cx.strokeStyle = '#fff';
        cx.lineCap = 'round';
        cx.lineWidth = clamp(s.w * 0.4, 1.1, flow ? 3 : 2.4);
        cx.setLineDash(flow ? [16, 64] : [6, 47]);
        cx.lineDashOffset = -phase;
        line(i, j);
      }
      cx.setLineDash([]);
      i = j;
    }
    cx.globalAlpha = 1;
  }

  private nodeLit(n: Node, lit: (r: string) => boolean): boolean {
    return !this.focus || n.pin.kind === 'you' || n.pin.rows.some(lit);
  }

  private drawNodes(ts: number, lit: (r: string) => boolean) {
    const cx = this.cx;
    for (const n of this.lay.nodes.values()) {
      if (n.v < 0.3) continue;
      const al = n.v * (this.nodeLit(n, lit) ? 1 : 0.22), st = n.pin.state, you = n.pin.kind === 'you';
      const color = you ? '#fff' : n.pin.row ? n.pin.row.color : '#e4e4ea';
      if (you || st === 'down' || st === 'flaky') { // a slow ring
        const q = this.reduced ? 0.4 : (ts / 1600) % 1, grow = n.home ? 16 : 34;
        cx.globalAlpha = al * (1 - q) * 0.55;
        cx.strokeStyle = you ? '#fff' : STATE_COLOR[st];
        cx.lineWidth = 2;
        box(cx, n.x, n.y, n.w + q * grow, n.h + q * grow);
        cx.stroke();
      }
      cx.globalAlpha = al;
      box(cx, n.x, n.y, n.w, n.h);
      cx.fillStyle = color;
      cx.fill();
      cx.lineWidth = n.pin.kind === 'server' ? 2.5 : 2;
      cx.strokeStyle = n.pin.kind === 'server' ? STATE_COLOR[st] ?? '#8d8da0' : '#121216';
      cx.stroke();
    }
    cx.globalAlpha = 1;
  }

  // placePins moves the HTML labels next to their nodes and apart from each
  // other, with a thin line back where one ended up further away.
  private placePins(lit: (r: string) => boolean) {
    const flow = this.mode === 'flow', g = this.rect, c = this.cam, X = g.x + c.ox, Y = g.y + c.oy;
    const l = this.free.l, t = this.free.t, r = this.W - this.free.r, b = this.H - this.free.b;
    const items: { n: Node; el: HTMLElement; x: number; y: number; w: number; h: number }[] = [];
    for (const [id, el] of this.els) {
      const n = this.lay.nodes.get(id);
      const show = !!n && n.labelled && n.v >= 0.5 && (flow || (n.x > l - 20 && n.x < r + 20 && n.y > t - 20 && n.y < b + 20));
      el.style.visibility = show ? 'visible' : 'hidden';
      if (!n || !show) { this.pinAt.delete(id); continue; }
      el.classList.toggle('dimmed', !this.nodeLit(n, lit));
      // Halfway between the views labels would only pile up.
      el.classList.toggle('moving', this.switching && performance.now() - this.from!.t0 < this.from!.dur * 0.7);
      let s = this.sizes.get(id);
      if (!s || !s[0]) this.sizes.set(id, (s = [el.offsetWidth, el.offsetHeight]));
      const [w, h] = s;
      let x: number, y: number;
      if (flow) {
        const you = n.pin.kind === 'you';
        x = you ? l : n.x + 13;
        y = you ? n.y - n.h / 2 - h - 8 : n.y - h / 2;
      } else {
        const dx = n.x - X, dy = n.y - Y, L = Math.hypot(dx, dy) || 1, app = n.pin.kind === 'app';
        const pool = n.pin.stops.some((q) => q.hop.role === 'pool');
        x = n.x + (app ? (dx / L) * 26 : 0) - w / 2;
        y = n.y + (app ? (dy / L) * 26 : n.pin.kind === 'you' || pool ? 30 : -30) - h / 2;
      }
      items.push({ n, el, x, y, w, h });
    }
    if (!flow) for (let round = 0; round < 24; round++) {
      for (let i = 0; i < items.length; i++) {
        const a = items[i];
        for (let j = i + 1; j < items.length; j++) {
          const q = items[j];
          const ox = Math.min(a.x + a.w, q.x + q.w) - Math.max(a.x, q.x) + 9, oy = Math.min(a.y + a.h, q.y + q.h) - Math.max(a.y, q.y) + 9;
          if (ox <= 0 || oy <= 0) continue;
          if (ox < oy) { const d = ((a.x + a.w / 2 < q.x + q.w / 2 ? -1 : 1) * ox) / 2; a.x += d; q.x -= d; }
          else { const d = ((a.y + a.h / 2 < q.y + q.h / 2 ? -1 : 1) * oy) / 2; a.y += d; q.y -= d; }
        }
        for (const n of this.lay.nodes.values()) {
          if (n.v < 0.5 || !n.labelled) continue;
          const px = clamp(n.x, a.x, a.x + a.w), py = clamp(n.y, a.y, a.y + a.h), d = Math.hypot(n.x - px, n.y - py), rr = n.w / 2 + 3;
          if (d < rr) a.y += (a.y + a.h / 2 < n.y ? -1 : 1) * (rr - d) * 0.7;
        }
        a.x = clamp(a.x, l, Math.max(l, r - a.w));
        a.y = clamp(a.y, t, Math.max(t, b - a.h));
      }
    }
    const cx = this.cx;
    cx.lineWidth = 1.2;
    for (const q of items) {
      const id = q.n.id;
      let p = this.pinAt.get(id);
      if (!p || this.reduced) this.pinAt.set(id, (p = { x: q.x, y: q.y }));
      else { const k = flow && !this.from ? 1 : 0.22; p.x = lerp(p.x, q.x, k); p.y = lerp(p.y, q.y, k); }
      q.el.style.transform = `translate(${p.x.toFixed(1)}px,${p.y.toFixed(1)}px)`;
      if (flow) continue;
      const px = clamp(q.n.x, p.x, p.x + q.w), py = clamp(q.n.y, p.y, p.y + q.h);
      if (Math.hypot(px - q.n.x, py - q.n.y) <= q.n.w / 2 + 3) continue;
      cx.globalAlpha = this.nodeLit(q.n, lit) ? 0.7 : 0.12;
      cx.strokeStyle = q.n.pin.row ? q.n.pin.row.color : '#8d8da0';
      cx.beginPath(); cx.moveTo(q.n.x, q.n.y); cx.lineTo(px, py); cx.stroke();
    }
    cx.globalAlpha = 1;

    if (this.card) {
      const p = this.pinAt.get(this.card.id), el = this.card.el, s = this.sizes.get(this.card.id) ?? [0, 0];
      const w = el.offsetWidth, h = el.offsetHeight;
      if (p) {
        const right = p.x + s[0] + 10 + w <= r;
        el.style.transform = `translate(${(right ? p.x + s[0] + 10 : Math.max(l, p.x - w - 10)).toFixed(1)}px,${clamp(p.y - 10, t, Math.max(t, b - h)).toFixed(1)}px)`;
      }
      el.style.visibility = p ? 'visible' : 'hidden';
    }
  }

  // hit finds the row whose strand is under a point.
  hit(x: number, y: number): string | null {
    let best: string | null = null, near = 9;
    for (const s of this.lay.strands.values()) {
      for (let i = 0; i < N; i++) {
        if (s.pts[i * 3 + 2] < 0.5) continue;
        const d = Math.hypot(s.pts[i * 3] - x, s.pts[i * 3 + 1] - y) - s.w / 2;
        if (d < near) { near = d; best = s.row.id; }
      }
    }
    return best;
  }
}

// turn rotates a spot into the camera's frame: x right, y up, z towards us.
function turn(v: ArrayLike<number>, lon: number, lat: number): Vec {
  const sl = Math.sin(lon * RAD), cl = Math.cos(lon * RAD), sp = Math.sin(lat * RAD), cp = Math.cos(lat * RAD);
  const a = v[0] * cl + v[1] * sl;
  return [-v[0] * sl + v[1] * cl, v[2] * cp - a * sp, a * cp + v[2] * sp];
}

// turnTo is `to` as the longitude nearest `from`, so turns go the short way.
function turnTo(from: number, to: number): number {
  return from + ((((to - from + 180) % 360) + 360) % 360) - 180;
}

// box traces a rounded bar centred on x, y (roundRect needs Safari 16).
function box(cx: CanvasRenderingContext2D, x: number, y: number, w: number, h: number) {
  const r = Math.min(w, h) / 2, l = x - w / 2, t = y - h / 2;
  cx.beginPath();
  cx.moveTo(l + r, t);
  cx.arcTo(l + w, t, l + w, t + h, r);
  cx.arcTo(l + w, t + h, l, t + h, r);
  cx.arcTo(l, t + h, l, t, r);
  cx.arcTo(l, t, l + w, t, r);
  cx.closePath();
}

// sun is the spot the sun stands over, near enough for shading.
function sun(ms: number): [number, number] {
  const d = new Date(ms), day = (ms - Date.UTC(d.getUTCFullYear(), 0, 0)) / 864e5, h = d.getUTCHours() + d.getUTCMinutes() / 60;
  return [-15 * (h - 12), -23.44 * Math.cos((TAU * (day + 10)) / 365)];
}
