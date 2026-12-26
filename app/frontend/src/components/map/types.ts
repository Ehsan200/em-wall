// Plain mirrors of the map DTOs in core/ipc/protocol.go. The generated
// wailsjs classes are structurally assignable to these, and the dev mock can
// build them as object literals.

export interface MapHop {
  role: string; // you | pool | server | exit | dest
  label: string;
  host?: string;
  ip?: string;
  country: string;
  countryName: string;
  city: string;
  lat: number;
  lon: number;
  precision: string; // "city" | "country" | "" (unplaced)
  asn: number;
  org: string;
  anycast: boolean;
  uncertain: boolean;
  alternatives?: string[];
  state?: string; // ok | flaky | down, "" = not measured
  ms?: number;
}

export interface MapFlow {
  group: string;
  groupName: string;
  groupColor: string;
  iface: string;
  upstream: string;
  hosts: string[] | null;
  hops: MapHop[] | null;
  conns: number;
  rateUp: number;
  rateDown: number;
  bytesUp: number;
  bytesDown: number;
  // A connection that doesn't go through a proxy: group is the group its
  // sockets were credited to (icon shown), else "app:NAME" (no icon, the
  // app's initial). Hosts are names where em-wall answered for the address,
  // else "Org · address".
  direct?: boolean;
  // For a direct flow credited to a group: the apps behind it.
  apps?: string[] | null;
  quic?: number; // how many of conns are QUIC
  // "meet" | "teams" when this is a call's media; group then only says which
  // icon to show.
  call?: string;
}

export interface MapResult {
  flows: MapFlow[] | null;
  you?: MapHop;
  down?: MapHop[] | null; // servers that carried traffic lately and are out
  cityData: boolean;
  generatedAt: string;
  // "direct" while em-wall is off: flows are the machine's own connections.
  mode?: string;
}

export interface MapEvent { at: number; kind: string; name?: string }

export interface MapHistoryResult {
  paths: { id: number; flow: MapFlow }[] | null;
  samples: {
    at: number; // unix seconds
    flows: { id: number; up: number; down: number; conns: number; quic?: number }[] | null;
    down?: MapHop[] | null;
  }[] | null;
  events: MapEvent[] | null;
}

// The parts of ipc.LeakDTO the map uses.
export interface Leak {
  app: string;
  ip: string;
  org: string;
  kind: string;
  groupKey: string;
  groupName: string;
  rulePattern: string;
  ruleIface: string;
  suggest: string;
  conns: number;
  country: string;
  countryName: string;
  city: string;
  lat: number;
  lon: number;
  precision: string;
  rateUp: number;
  rateDown: number;
}

export const ROLE_LABEL: Record<string, string> = {
  you: 'You',
  pool: 'Pool node',
  server: 'Server',
  exit: 'Exit',
  dest: 'Destination',
};

export function placed(h: MapHop): boolean {
  return h.precision === 'city' || h.precision === 'country';
}

export function fmtRate(bps: number): string {
  if (!bps || bps < 1) return '0 B/s';
  if (bps < 1024) return `${Math.round(bps)} B/s`;
  if (bps < 1 << 20) return `${(bps / 1024).toFixed(bps < 10240 ? 1 : 0)} KB/s`;
  if (bps < 1 << 30) return `${(bps / (1 << 20)).toFixed(1)} MB/s`;
  return `${(bps / (1 << 30)).toFixed(2)} GB/s`;
}

export function fmtBytes(n: number): string {
  if (!n || n <= 0) return '0 B';
  if (n < 1024) return `${n} B`;
  if (n < 1 << 20) return `${(n / 1024).toFixed(1)} KB`;
  if (n < 1 << 30) return `${(n / (1 << 20)).toFixed(1)} MB`;
  return `${(n / (1 << 30)).toFixed(2)} GB`;
}

// Short place name ("Frankfurt", or the country when that is all we know).
export function hopCity(h: MapHop): string {
  return placed(h) ? h.city || h.countryName || h.country : '';
}
