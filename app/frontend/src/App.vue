<script lang="ts" setup>
import { ref, computed, watch, onMounted, onUnmounted, defineAsyncComponent } from 'vue';
import { startPoll } from './poll';
import StatusBar from './components/StatusBar.vue';
import RulesPanel from './components/RulesPanel.vue';
import LogsPanel from './components/LogsPanel.vue';
import DashboardPanel from './components/DashboardPanel.vue';
import HealthPanel from './components/HealthPanel.vue';
import NetworkPanel from './components/NetworkPanel.vue';
// Lazy: d3-geo and the bundled world atlas load only when the Map tab opens.
const MapPanel = defineAsyncComponent(() => import('./components/MapPanel.vue'));
import ProxiesPanel from './components/ProxiesPanel.vue';
import SuggestionsPanel from './components/SuggestionsPanel.vue';
import XrayPanel from './components/XrayPanel.vue';
import SettingsPanel from './components/SettingsPanel.vue';
import InstallPanel from './components/InstallPanel.vue';
import AppTour from './components/AppTour.vue';
import TourMenu from './components/TourMenu.vue';
import { autoRun, markSeen, sectionRun, newSteps, type Tab, type TourRun } from './tour';
import { Status, SetPower, InstallStatus, IsPackaged, AppVersion, CheckForUpdate, DownloadAndApplyUpdate, CancelUpdate, PublicIP, SuggestList } from '../wailsjs/go/main/App';
import { BrowserOpenURL, EventsOn, EventsOff } from '../wailsjs/runtime/runtime';
import type { ipc, installer, main } from '../wailsjs/go/models';
import { loadDisplayTimezone } from './timezone';
import { uiErrorToast, showUIErrors } from './uiErrors';

// Sidebar, grouped by job. Order here is the order on screen.
const NAV: { title: string; items: { tab: Tab; label: string }[] }[] = [
  { title: 'Routing', items: [{ tab: 'rules', label: 'Rules' }, { tab: 'suggest', label: 'Suggestions' }] },
  { title: 'Outbounds', items: [{ tab: 'xray', label: 'Xray' }, { tab: 'proxies', label: 'Proxies' }] },
  { title: 'Monitor', items: [
    { tab: 'map', label: 'Map' }, { tab: 'usage', label: 'Usage' },
    { tab: 'health', label: 'Health' }, { tab: 'logs', label: 'Logs' },
  ] },
  { title: 'System', items: [{ tab: 'network', label: 'Network' }, { tab: 'settings', label: 'Settings' }] },
];
// One stroke path per tab (24×24 grid), so items scan by shape as well as name.
const NAV_ICONS: Record<Tab, string> = {
  rules: 'M8 6h13M8 12h13M8 18h13M3 6h.01M3 12h.01M3 18h.01',
  suggest: 'M9 18h6M10 22h4M12 2a7 7 0 0 0-4 12.7V16h8v-1.3A7 7 0 0 0 12 2z',
  xray: 'M12 2 3 7v10l9 5 9-5V7zM3 7l9 5 9-5M12 12v10',
  proxies: 'M5 12h14M13 6l6 6-6 6M5 6v12',
  map: 'M12 22a10 10 0 1 0 0-20 10 10 0 0 0 0 20zM2 12h20M12 2a15 15 0 0 1 0 20M12 2a15 15 0 0 0 0 20',
  usage: 'M3 3v18h18M7 16v-5M12 16V8M17 16v-8',
  health: 'M22 12h-4l-3 9L9 3l-3 9H2',
  logs: 'M14 2H6a2 2 0 0 0-2 2v16a2 2 0 0 0 2 2h12a2 2 0 0 0 2-2V8zM14 2v6h6M8 13h8M8 17h8',
  network: 'M5 12.5a10 10 0 0 1 14 0M8.5 16a5 5 0 0 1 7 0M2 9a15 15 0 0 1 20 0M12 20h.01',
  settings: 'M4 21v-7M4 10V3M12 21v-9M12 8V3M20 21v-5M20 12V3M1 14h6M9 8h6M17 16h6',
};
const TAB_KEY = 'em-wall.tab';
function readTab(): Tab {
  try {
    const t = localStorage.getItem(TAB_KEY) as Tab | null;
    if (t && NAV.some((g) => g.items.some((i) => i.tab === t))) return t;
  } catch { /* storage unavailable */ }
  return 'rules';
}
const tab = ref<Tab>(readTab());
watch(tab, (t) => { try { localStorage.setItem(TAB_KEY, t); } catch { /* ignore */ } });

// Guided tour, in sections. The first time the main UI shows (right after
// install, not over the install gate) the section picker opens as a
// welcome dialog; after an update that added steps, What's new plays
// instead. The sidebar's Tour button opens the same picker. Finishing or
// skipping a run marks its steps seen; the tab is put back.
const tourRun = ref<TourRun | null>(null);
const tourMenuOpen = ref(false);
const tourMenuDialog = ref(false);
// Bumped on every markSeen so the menu's and button's "new" counts
// recompute — the seen set lives in localStorage, outside Vue.
const tourSeenSeq = ref(0);
const tourUnseen = computed(() => (tourSeenSeq.value, newSteps().length));
let tabBeforeTour: Tab | null = null;
function startTour(run: TourRun) {
  tourMenuOpen.value = false;
  if (!tourRun.value) tabBeforeTour = tab.value;
  tourRun.value = run;
}
function finishRun() {
  if (tourRun.value) markSeen(tourRun.value.steps);
  tourSeenSeq.value++;
}
function closeTour() {
  finishRun();
  tourRun.value = null;
  if (tabBeforeTour) tab.value = tabBeforeTour;
  tabBeforeTour = null;
}
function continueTour(sectionId: string) {
  finishRun();
  const next = sectionRun(sectionId);
  if (next) tourRun.value = next; else closeTour();
}

// Suggestions badge. The page reports its own count while open; otherwise
// a slow poll keeps the badge roughly current.
const suggestCount = ref(0);
async function refreshSuggestCount() {
  try { suggestCount.value = ((await SuggestList()) || []).length; } catch { /* daemon may predate it */ }
}
let suggestTimer: number | undefined;

// Suggestions → Rules hand-off: open a group's apply form on the Rules page.
// Map → Rules: the same, with one rule (pattern) put in the add form.
type OpenRequest = { seq: number; key: string; preset: { action: 'block' | 'route'; iface: string } | null; pattern?: string };
const openRequest = ref<OpenRequest | null>(null);
let openSeq = 0;
function openGroup(key: string, preset: OpenRequest['preset']) {
  openRequest.value = { seq: ++openSeq, key, preset };
  tab.value = 'rules';
}
function draftRule(pattern: string, iface: string) {
  openRequest.value = { seq: ++openSeq, key: '', preset: { action: 'route', iface }, pattern };
  tab.value = 'rules';
}
const status = ref<ipc.StatusResult | null>(null);
const error = ref<string>('');
const appVersion = ref<string>('');
const install = ref<installer.Status | null>(null);
const packaged = ref<boolean>(true);
// False until the first refresh() lands. Before that we don't know whether
// the daemon is installed, so show a neutral splash instead of flashing
// the install gate (or a "daemon unreachable" status) on every launch.
const booted = ref(false);
const egressLoading = ref(false);
// True while Settings → Reinstall is mid-flight. Reinstall bootouts the
// LaunchDaemon and re-bootstraps it; in between, our 2s poll observes
// daemonRunning=false and would flip the whole UI back to the install
// gate, losing the user's context inside Settings. Suppressing the
// gate while this flag is set keeps them on the Settings tab end to
// end. SettingsPanel is the only emitter — it sets true before
// calling Install() and clears it after WaitForDaemon returns.
const reinstalling = ref<boolean>(false);
const updateInfo = ref<main.UpdateInfo | null>(null);
const updateDismissed = ref(false);
// Version the user dismissed. Dismiss silences one specific version; a
// later periodic check that finds a *newer* version un-dismisses so the
// banner reappears without needing an app restart.
const dismissedVersion = ref('');
// How often the running app re-polls GitHub for a newer release. GitHub's
// unauthenticated API allows 60 req/hr/IP; 30 min = 2/hr, negligible.
const UPDATE_POLL_MS = 30 * 60 * 1000;
let updateTimer: number | undefined;

function dismissUpdate() {
  updateDismissed.value = true;
  dismissedVersion.value = updateInfo.value?.version || '';
}

// Poll for a newer release on the fly (no app restart needed). Skips while
// a download is mid-flight so it can't clobber the in-progress banner.
async function checkUpdate() {
  if (updating.value) return;
  try {
    const info = await CheckForUpdate();
    if (info.hasUpdate) {
      updateInfo.value = info;
      if (info.version !== dismissedVersion.value) updateDismissed.value = false;
    } else {
      updateInfo.value = null;
    }
  } catch { /* transient; keep last known state */ }
}
// Self-update download state. `updating` gates the banner buttons while
// the .dmg streams down; `updateProgress` (0..1) drives the bar. On
// success the app quits and relaunches itself, so these never reset —
// the process is gone. `updateError` surfaces a pre-handoff failure
// (download/mount) where the running app is left untouched.
const updating = ref(false);
const updateProgress = ref(0);
const updateError = ref('');
// Set while the backend waits to retry a dropped download; cleared as soon
// as bytes flow again. Bytes already on disk are kept across retries,
// cancels and app restarts, so a retry resumes rather than restarts.
type UpdateRetry = { attempt: number; max: number; waitSec: number; error: string; downloaded: number; size: number };
const updateRetry = ref<UpdateRetry | null>(null);

function mb(n: number): string { return (n / (1024 * 1024)).toFixed(1) + ' MB'; }
// Partial download from an earlier attempt (but not a finished one).
const updateResumable = computed(() => {
  const u = updateInfo.value;
  return !!u && u.downloaded > 0 && (!u.size || u.downloaded < u.size);
});
const updateCached = computed(() => {
  const u = updateInfo.value;
  return !!u && u.size > 0 && u.downloaded === u.size;
});

async function startUpdate() {
  if (!updateInfo.value) return;
  updateError.value = '';
  updateRetry.value = null;
  const u = updateInfo.value;
  updateProgress.value = u.size ? u.downloaded / u.size : 0;
  updating.value = true;
  try {
    // Resolves to nothing: the app quits on success. A thrown error
    // means the download or mount failed before any swap — safe to retry.
    await DownloadAndApplyUpdate(updateInfo.value.downloadUrl);
  } catch (e: any) {
    updateError.value = e?.message || String(e);
    updating.value = false;
    updateRetry.value = null;
    // Refresh the kept-bytes count so the button can offer Resume.
    checkUpdate();
  }
}
// Public egress identity (default-route IP + geo). Polled on a slow
// cadence — the daemon caches the ip-api.com probe for a few minutes,
// and a public IP rarely changes — so this stays cheap.
const egress = ref<ipc.ExitIPResult | null>(null);
let egressTimer: number | undefined;
// Bumped each time the user clicks "Reinstall" in the compatibility
// banner. SettingsPanel watches it to scroll the Reinstall card into
// view and flash it — a counter (not a boolean) so repeated clicks
// re-trigger without needing a reset handshake.
const focusReinstallSeq = ref<number>(0);
let stopPoll: (() => void) | undefined;

// The "dev" sentinel is what an unversioned build reports (core/version
// default, used by `wails dev` / `make run-*`). Never flag compatibility
// against it.
const DEV_VERSION = 'dev';
const daemonVersion = computed(() => status.value?.version || '');

// The daemon binary and this app are built from the same core/version in
// a single `make app-bundle`, so a version mismatch means the on-disk
// daemon is stale — the app was updated but the daemon was never
// reinstalled. Such a daemon may be missing IPC methods this app calls
// (surfacing as "unknown method" errors deeper in the UI). We compare
// exact strings, and skip the check whenever either side is "dev" (the
// normal dev loop, or a dev build deliberately pointed at an installed
// daemon). status is non-null only when the daemon answered Status(), so
// this is implicitly false while the install gate is up.
const daemonIncompatible = computed(() => {
  const app = appVersion.value;
  const dae = daemonVersion.value;
  if (!app || !dae) return false;
  if (app === DEV_VERSION || dae === DEV_VERSION) return false;
  return app !== dae;
});

function goToReinstall() {
  tab.value = 'settings';
  focusReinstallSeq.value++;
}

// Show the install gate when:
//  - this is a packaged build (so install can actually do anything), AND
//  - we're not currently in the middle of a Reinstall (transient
//    daemon-down windows shouldn't kick the user out of Settings), AND
//  - the daemon isn't fully installed and running.
// The dev path (unpackaged build) skips the gate so devs can hit a
// separately-running daemon — they're expected to know what they're doing.
const showInstallGate = computed(() =>
  packaged.value && !reinstalling.value &&
  (!install.value || !install.value.daemonRunning || !install.value.binaryPresent || !install.value.plistPresent)
);
// The tour starts on its own only once the daemon it describes is the one
// running: answering, the same version as the app, and not mid-reinstall.
// After an update that means right after Settings → Reinstall finishes,
// not over the version-mismatch banner.
const tourReady = computed(() =>
  booted.value && !showInstallGate.value && !!status.value && !daemonIncompatible.value && !reinstalling.value);
watch(tourReady, (ready) => {
  if (!ready || tourRun.value) return;
  const run = autoRun();
  if (run === 'picker') { tourMenuDialog.value = true; tourMenuOpen.value = true; }
  else if (run) startTour(run);
}, { immediate: true });

async function refresh() {
  // installStatus is local to the UI process — never fails.
  try { install.value = await InstallStatus(); } catch { /* ignore */ }

  // Status() goes over IPC and may fail when daemon isn't running yet.
  try {
    status.value = await Status();
    error.value = '';
  } catch (e: any) {
    error.value = e?.message || String(e);
    status.value = null;
  }
}

// Power switch, without uninstalling (daemon power.go). "blocks-only":
// block rules apply, route rules don't (proxies bypassed). "off": no rules,
// system DNS put back. Leaving "on" removes em-wall's routes and closes
// proxied connections; "on" brings all of it back.
type Power = 'on' | 'blocks-only' | 'off';
const POWER_MODES: { mode: Power; label: string; title: string }[] = [
  { mode: 'on', label: 'On', title: 'Every rule applies: blocks and proxies' },
  { mode: 'blocks-only', label: 'Blocks', title: 'Block rules only: proxies are bypassed and that traffic goes out directly. Handy when your proxies are down.' },
  { mode: 'off', label: 'Off', title: 'em-wall off without uninstalling: no rules, its routes removed, your normal DNS back' },
];
const power = computed<Power>(() => (status.value?.power as Power) || 'on');
const powerBusy = ref(false);
const powerError = ref('');
async function setPower(mode: Power) {
  if (powerBusy.value || mode === power.value) return;
  powerBusy.value = true;
  powerError.value = '';
  try {
    await SetPower(mode);
  } catch (e: any) {
    powerError.value = e?.message || String(e);
  }
  await refresh();
  powerBusy.value = false;
  // The exit IP changes when routing does.
  refreshEgress();
}

async function refreshEgress() {
  let probed = false;
  egressLoading.value = true;
  try {
    const r = await PublicIP();
    egress.value = r;
    probed = !!r?.probed;
  } catch { /* daemon may be down / starting; leave last value */ }
  egressLoading.value = false;
  // Self-scheduling: retry quickly until we have a real exit IP (covers
  // daemon-still-starting and transient probe failures), then back off
  // to a slow poll since a public IP rarely changes.
  if (egressTimer) window.clearTimeout(egressTimer);
  egressTimer = window.setTimeout(refreshEgress, probed ? 120000 : 12000);
}

async function onInstalled() {
  // Force an immediate refresh so the UI flips to the regular tabs.
  await refresh();
}

onMounted(async () => {
  // Independent calls: run them together so the splash is as short as
  // the slowest one, not their sum.
  await Promise.all([
    IsPackaged().then((v) => { packaged.value = v; }, () => { packaged.value = false; }),
    AppVersion().then((v) => { appVersion.value = v; }, () => { appVersion.value = ''; }),
    refresh(),
  ]);
  booted.value = true;
  stopPoll = startPoll(refresh, 2000);
  refreshEgress(); // self-schedules its own next run
  // Check for updates on startup, then keep re-checking on a slow cadence
  // so a release published while the app is open surfaces on the fly — no
  // close-and-reopen needed. The first call runs in the background so it
  // never delays the initial UI render.
  checkUpdate();
  refreshSuggestCount();
  suggestTimer = window.setInterval(refreshSuggestCount, 60_000);
  loadDisplayTimezone();
  updateTimer = window.setInterval(checkUpdate, UPDATE_POLL_MS);
  EventsOn('update:progress', (p: number) => { updateProgress.value = p; updateRetry.value = null; });
  EventsOn('update:retry', (r: UpdateRetry) => { updateRetry.value = r; });
});
onUnmounted(() => {
  stopPoll?.();
  if (egressTimer) window.clearTimeout(egressTimer);
  if (updateTimer) window.clearInterval(updateTimer);
  if (suggestTimer) window.clearInterval(suggestTimer);
  EventsOff('update:progress');
  EventsOff('update:retry');
});
</script>

<template>
  <StatusBar :status="status" :error="error" :appVersion="appVersion"
             :incompatible="daemonIncompatible" :daemonVersion="daemonVersion"
             :egress="egress" :egressLoading="egressLoading" :booted="booted"
             @refresh-egress="refreshEgress" />

  <div v-if="daemonIncompatible && !reinstalling" class="compat-banner">
    <div class="col" style="gap: 2px">
      <strong>Daemon version mismatch — reinstall required</strong>
      <span style="font-size: 12px; opacity: 0.9">
        The installed daemon is <code>v{{ daemonVersion }}</code> but this app is
        <code>v{{ appVersion }}</code>. They must match — a daemon out of step with
        the app may not understand its requests, so some features will fail until
        you reinstall it from this app.
      </span>
    </div>
    <button class="primary" @click="goToReinstall">Reinstall daemon</button>
  </div>

  <div v-if="status && (power !== 'on' || powerError)" class="paused-banner"
       :class="{ blocks: power === 'blocks-only' }" role="status">
    <div class="col" style="gap: 2px">
      <template v-if="power === 'off'">
        <strong>em-wall is off</strong>
        <span style="font-size: 12px; opacity: 0.9">
          No rules apply, nothing is routed through proxies and your normal DNS is in use.
          Everything goes out directly until you turn it back on.
        </span>
      </template>
      <template v-else-if="power === 'blocks-only'">
        <strong>Blocks only</strong>
        <span style="font-size: 12px; opacity: 0.9">
          Block rules still apply, but proxies are bypassed: names your route rules would send
          through a proxy go out directly.
        </span>
      </template>
      <span v-if="powerError" class="paused-error">{{ powerError }}</span>
    </div>
    <button v-if="power !== 'on'" class="primary" :disabled="powerBusy" @click="setPower('on')">
      <span v-if="powerBusy" class="spinner"></span> Turn fully on
    </button>
  </div>

  <div v-if="updateInfo && !updateDismissed" class="update-banner">
    <span v-if="!updating">
      Update available: <strong>{{ updateInfo.version }}</strong>
      <span v-if="updateError" style="color: #c0392b; font-size: 12px; margin-left: 8px">{{ updateError }}</span>
    </span>
    <span v-else-if="updateRetry">
      Connection dropped ({{ updateRetry.error }}) — retrying in {{ Math.ceil(updateRetry.waitSec) }}s,
      attempt {{ updateRetry.attempt + 1 }}/{{ updateRetry.max }}<span v-if="updateRetry.downloaded">
      · {{ mb(updateRetry.downloaded) }} kept</span>
    </span>
    <span v-else>
      Downloading {{ updateInfo.version }}… {{ Math.round(updateProgress * 100) }}%
      — the app will restart automatically.
    </span>
    <div v-if="!updating" class="row" style="gap: 8px">
      <button v-if="updateInfo.downloadUrl" class="primary" @click="startUpdate">
        <template v-if="updateCached">Install</template>
        <template v-else-if="updateResumable">Resume download ({{ mb(updateInfo.downloaded) }} of {{ mb(updateInfo.size) }})</template>
        <template v-else>Download &amp; install</template>
      </button>
      <button :class="{ primary: !updateInfo.downloadUrl }" @click="BrowserOpenURL(updateInfo!.url)">View release</button>
      <button @click="dismissUpdate">Dismiss</button>
    </div>
    <div v-else class="row" style="gap: 8px; align-items: center; flex: 1">
      <div class="update-progress">
        <div class="update-progress-fill" :style="{ width: (updateProgress * 100) + '%' }"></div>
      </div>
      <button @click="CancelUpdate()">Cancel</button>
    </div>
  </div>

  <div v-if="!booted" class="boot">
    <span class="spinner lg"></span>
    <span>Connecting to em-wall…</span>
  </div>
  <template v-else-if="showInstallGate">
    <InstallPanel :status="install" :packaged="packaged" @installed="onInstalled" />
  </template>
  <template v-else>
    <div class="shell">
      <nav class="sidebar" aria-label="Sections">
        <div class="power" :class="power" role="radiogroup" aria-label="em-wall power" data-tour="power">
          <div class="power-head">
            <span>em-wall</span>
            <span v-if="powerBusy" class="spinner" aria-label="switching"></span>
          </div>
          <div class="power-seg">
            <button v-for="m in POWER_MODES" :key="m.mode" role="radio" :aria-checked="power === m.mode"
                    :class="{ active: power === m.mode }" :disabled="powerBusy || !status" :title="m.title"
                    @click="setPower(m.mode)">{{ m.label }}</button>
          </div>
        </div>
        <div v-for="g in NAV" :key="g.title" class="nav-group" :data-tour="'group-' + g.title">
          <div class="nav-title">{{ g.title }}</div>
          <button v-for="i in g.items" :key="i.tab" class="nav-item" :class="{ active: tab === i.tab }"
                  :aria-current="tab === i.tab ? 'page' : undefined" :data-tour="'nav-' + i.tab" @click="tab = i.tab">
            <svg class="nav-icon" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2"
                 stroke-linecap="round" stroke-linejoin="round" aria-hidden="true">
              <path :d="NAV_ICONS[i.tab]" />
            </svg>
            <span class="nav-label">{{ i.label }}</span>
            <span v-if="i.tab === 'suggest' && suggestCount > 0" class="nav-badge">{{ suggestCount }}</span>
            <span v-if="i.tab === 'map' && (status?.leaks ?? 0) > 0" class="nav-badge warn"
                  title="Connections bypassing your route rules — see the Map">{{ status?.leaks }}</span>
          </button>
        </div>
        <button class="nav-item nav-foot" :class="{ active: tourMenuOpen }" title="Guided tours of the app"
                @click="tourMenuDialog = false; tourMenuOpen = !tourMenuOpen">
          <svg class="nav-icon" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2"
               stroke-linecap="round" stroke-linejoin="round" aria-hidden="true">
            <path d="M12 22a10 10 0 1 0 0-20 10 10 0 0 0 0 20zM16.2 7.8l-2.1 6.3-6.3 2.1 2.1-6.3z" />
          </svg>
          <span class="nav-label">Tour</span>
          <span v-if="tourUnseen > 0" class="nav-badge" title="New since your last tour">{{ tourUnseen }}</span>
        </button>
      </nav>

      <main class="content">
    <RulesPanel    v-if="tab==='rules'"    :openRequest="openRequest"
                   @changed="refresh" @request-handled="openRequest = null" />
    <SuggestionsPanel v-else-if="tab==='suggest'" @open-group="openGroup"
                   @count="(n: number) => suggestCount = n" />
    <LogsPanel     v-else-if="tab==='logs'" />
    <DashboardPanel v-else-if="tab==='usage'" />
    <HealthPanel   v-else-if="tab==='health'" />
    <MapPanel      v-else-if="tab==='map'" @draft-rule="draftRule" />
    <NetworkPanel  v-else-if="tab==='network'" />
    <ProxiesPanel  v-else-if="tab==='proxies'" />
    <XrayPanel     v-else-if="tab==='xray'" />
    <SettingsPanel v-else
                   :focusReinstallSeq="focusReinstallSeq"
                   @changed="refresh"
                   @reinstalling="(v: boolean) => reinstalling = v" />
      </main>
    </div>
    <TourMenu v-if="tourMenuOpen" :seenSeq="tourSeenSeq" :dialog="tourMenuDialog"
              @pick="startTour" @close="tourMenuOpen = false" />
    <AppTour :run="tourRun" @close="closeTour" @continue="continueTour" @navigate="(t) => { if (t) tab = t; }" />
  </template>

  <!-- A frontend error (often a panel that rendered blank). Full list and
       stacks: Logs → UI errors. -->
  <div v-if="uiErrorToast" class="ui-error-toast" role="alert">
    <div class="col" style="gap: 2px; min-width: 0">
      <strong>Something in this window failed</strong>
      <span class="ui-error-msg">{{ uiErrorToast.component ? uiErrorToast.component + ': ' : '' }}{{ uiErrorToast.message }}</span>
    </div>
    <button @click="tab = 'logs'; showUIErrors()">Details</button>
    <button @click="uiErrorToast = null" aria-label="Dismiss">✕</button>
  </div>
</template>
