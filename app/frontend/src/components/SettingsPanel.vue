<script lang="ts" setup>
import { ref, computed, onMounted, onUnmounted, watch, nextTick } from 'vue';
import {
  GetSetting, SetSetting,
  SystemDNSStatus, ActivateSystemDNS, DeactivateSystemDNS,
  InstallStatus, Install, Uninstall, WaitForDaemon,
  Groups,
} from '../../wailsjs/go/main/App';
import type { ipc, installer } from '../../wailsjs/go/models';
import ExportDialog from './ExportDialog.vue';
import SearchSelect from './SearchSelect.vue';
import {
  displayTimezone, systemTimezone, allTimezones, utcOffsetLabel,
  saveDisplayTimezone, loadDisplayTimezone, fmtTime,
} from '../timezone';
import ImportDialog from './ImportDialog.vue';
import UpdateSettings from './UpdateSettings.vue';
import GeoSettings from './GeoSettings.vue';
import SuggestSettings from './SuggestSettings.vue';
import CallSettings from './CallSettings.vue';
import { onTourView } from '../tour';

// Only the visible tab is mounted, so a hidden card doesn't poll. Unsaved
// input (fallback DNS, uninstall confirmation) lives here and survives a
// tab change.
type View = 'dns' | 'calls' | 'groups' | 'app' | 'install';
const TABS: { id: View; label: string }[] = [
  { id: 'dns', label: 'DNS' },
  { id: 'calls', label: 'Calls' },
  { id: 'groups', label: 'Suggestions & geo' },
  { id: 'app', label: 'App' },
  { id: 'install', label: 'Install' },
];
const view = ref<View>('dns');
onTourView('settings', (v) => { view.value = v as View; });

// focusReinstallSeq is bumped by the parent when the user clicks the
// version-mismatch banner's "Reinstall daemon" button. Each bump scrolls
// the Reinstall card into view and flashes it so the CTA is obvious.
const props = defineProps<{
  focusReinstallSeq?: number
}>();

const emit = defineEmits<{
  (e: 'changed'): void
  // Fired with true at the start of Reinstall and false when it
  // finishes (success, error, or user-cancelled prompt). App.vue uses
  // this to suppress the install gate while the LaunchDaemon is in
  // its bootout/bootstrap window — otherwise the regular 2s poll
  // observes daemonRunning=false and yanks the user out of Settings.
  (e: 'reinstalling', value: boolean): void
}>();

const blockEncrypted = ref<boolean>(false);
const sysStatus = ref<ipc.SystemDNSStatus | null>(null);
const error = ref<string>('');
const busy = ref<boolean>(false);
const lastRefresh = ref<Date | null>(null);
// Until these land, the hijack tag would read "inactive" (with Activate
// enabled) and the DoH toggle "off" — wrong states, not just empty ones.
const settingsLoaded = ref(false);
const statusLoaded = ref(false);
let timer: number | undefined;

// ---- Fallback DNS ----
// User-defined resolvers appended (lowest priority) to the daemon's
// upstream list. Used only when every network-local resolver soft-fails
// a name — empty means the built-in default (1.1.1.1, 8.8.8.8).
const fallbackDns = ref<string>('');
const fallbackBusy = ref<boolean>(false);
const fallbackError = ref<string>('');
const fallbackSaved = ref<boolean>(false);

// ---- Display timezone ----
// '' = follow the system zone (default). Picking any zone — even the one
// the system is on — makes it custom; "Use system" goes back to following.
const tzBusy = ref<boolean>(false);
const tzError = ref<string>('');
const tzOptions = computed(() => allTimezones().map((tz) => ({
  value: tz, label: tz, hint: utcOffsetLabel(tz),
})));
const tzPick = computed<string>({
  get: () => displayTimezone.value || systemTimezone,
  set: (tz) => { void setTimezone(tz); },
});
async function setTimezone(tz: string) {
  tzBusy.value = true;
  tzError.value = '';
  try {
    await saveDisplayTimezone(tz);
  } catch (e: any) {
    tzError.value = e?.message || String(e);
  } finally {
    tzBusy.value = false;
  }
}

// ---- Backup & restore (export / import) ----
const knownGroups = ref<ipc.GroupDTO[]>([]);
const exportOpen = ref<boolean>(false);
const exportFixed = ref<ipc.ExportSelection | null>(null);
const importOpen = ref<boolean>(false);
async function loadGroups() {
  try { knownGroups.value = await Groups(); } catch { /* daemon may be down; picker just empty */ }
}
function openExportAll() {
  exportFixed.value = { all: true, ruleIds: [], curatedKeys: [], customKeys: [] };
  exportOpen.value = true;
}
function openExportChoose() {
  exportFixed.value = null; // null → ExportDialog shows the scope/group picker
  exportOpen.value = true;
}
function closeExport() { exportOpen.value = false; exportFixed.value = null; }
function onImportDone() { emit('changed'); }

// ---- Uninstall flow state ----
const installStatus = ref<installer.Status | null>(null);
const uninstallExpanded = ref<boolean>(false);
const purgeData = ref<boolean>(false);
const confirmText = ref<string>('');
const uninstallError = ref<string>('');
const uninstallBusy = ref<boolean>(false);

// The DNS hijack is auto-deactivated by App.Uninstall before the
// daemon is torn down, so we just show a hint when it's currently on
// — the user doesn't have to do anything manually.
const perEntries = computed(() => Object.entries(sysStatus.value?.perService || {}));
const hijackedCount = computed(() =>
  perEntries.value.filter(([, ips]) => Array.isArray(ips) && ips.includes('127.0.0.1')).length
);
const isPartial = computed(() =>
  perEntries.value.length > 0 && hijackedCount.value > 0 && hijackedCount.value < perEntries.value.length
);
const isAllActive = computed(() =>
  perEntries.value.length > 0 && hijackedCount.value === perEntries.value.length
);
const isAnyActive = computed(() =>
  hijackedCount.value > 0 || sysStatus.value?.active === true
);
const dnsActiveHint = computed(() => isAnyActive.value);
const confirmRequired = computed(() => purgeData.value ? 'delete everything' : 'uninstall');
const canUninstall = computed(() =>
  !uninstallBusy.value
  && confirmText.value.trim() === confirmRequired.value
);

function bytes(n: number): string {
  if (!n) return '0 B';
  const u = ['B', 'KB', 'MB', 'GB'];
  let i = 0; let v = n;
  while (v >= 1024 && i < u.length - 1) { v /= 1024; i++; }
  return `${v.toFixed(i ? 1 : 0)} ${u[i]}`;
}

async function loadInstallStatus() {
  try { installStatus.value = await InstallStatus(); } catch { /* ignore */ }
}

// ---- Reinstall daemon ----
//
// Re-runs the install script (idempotent: bootouts the LaunchDaemon,
// overwrites the on-disk binary with whatever this app embeds, then
// bootstrap+kickstart). Use this when an "unknown method" error tells
// you the running daemon is older than this app, or whenever a
// deployed binary feels broken and you want a clean redeploy without
// losing your rules DB.
const reinstallBusy = ref<boolean>(false);
const reinstallError = ref<string>('');
const reinstallStage = ref<'idle' | 'authorising' | 'starting'>('idle');
const reinstallSucceeded = ref<boolean>(false);
// Counts seconds remaining while WaitForDaemon polls. Drives the
// inline hint so the user sees the timer ticking instead of a static
// "Starting daemon…" — without it, a 10-second wait feels broken.
const reinstallSecondsLeft = ref<number>(0);

const REINSTALL_MAX_WAIT_MS = 15000;

// Template ref + one-shot flash for deep-linking from the compatibility
// banner (see focusReinstallSeq prop).
const reinstallCard = ref<HTMLElement | null>(null);
const reinstallFlash = ref<boolean>(false);
let flashTimer: number | undefined;

async function flashReinstall() {
  view.value = 'install';
  await nextTick(); // ensure the card is in the DOM before scrolling
  reinstallCard.value?.scrollIntoView({ behavior: 'smooth', block: 'center' });
  // Re-arm the CSS animation: drop the class, let it paint, re-add.
  reinstallFlash.value = false;
  await nextTick();
  reinstallFlash.value = true;
  if (flashTimer) window.clearTimeout(flashTimer);
  flashTimer = window.setTimeout(() => { reinstallFlash.value = false; }, 1900);
}

// Fires on later clicks (component already mounted). The very first click
// also switches tab → mounts this component, where onMounted handles it.
watch(() => props.focusReinstallSeq, (seq) => { if (seq) flashReinstall(); });

async function reinstallDaemon() {
  reinstallBusy.value = true;
  reinstallError.value = '';
  reinstallSucceeded.value = false;
  reinstallStage.value = 'authorising';
  emit('reinstalling', true);
  try {
    await Install();
    reinstallStage.value = 'starting';

    // Run WaitForDaemon and a 1-Hz countdown ticker concurrently. The
    // ticker is purely cosmetic — it's there so the user can see "12
    // seconds left, 11 seconds left…" instead of a frozen spinner
    // while launchctl bootout/bootstrap/kickstart works through its
    // pipeline.
    reinstallSecondsLeft.value = Math.ceil(REINSTALL_MAX_WAIT_MS / 1000);
    const ticker = window.setInterval(() => {
      if (reinstallSecondsLeft.value > 0) reinstallSecondsLeft.value -= 1;
    }, 1000);
    let ok = false;
    try {
      ok = await WaitForDaemon(REINSTALL_MAX_WAIT_MS);
    } finally {
      window.clearInterval(ticker);
      reinstallSecondsLeft.value = 0;
    }

    if (!ok) {
      reinstallError.value = `Daemon redeployed but did not answer within ${REINSTALL_MAX_WAIT_MS / 1000}s. Check Console.app for "em-walld" — it may still be starting in the background.`;
    } else {
      reinstallSucceeded.value = true;
      setTimeout(() => { reinstallSucceeded.value = false; }, 4000);
    }
    emit('changed');
  } catch (e: any) {
    const msg = e?.message || String(e);
    if (msg !== 'cancelled') reinstallError.value = msg;
  } finally {
    reinstallBusy.value = false;
    reinstallStage.value = 'idle';
    await loadInstallStatus();
    // Clear the suppression after loadInstallStatus so App.vue's next
    // poll sees the truthful (post-reinstall) state — daemon up, gate
    // not needed, user stays exactly where they were.
    emit('reinstalling', false);
  }
}

async function doUninstall() {
  if (!canUninstall.value) return;
  uninstallBusy.value = true;
  uninstallError.value = '';
  try {
    await Uninstall(purgeData.value);
    // The whole UI is about to be unusable (no daemon, no socket). Reset
    // local state so the tab grid disappears and the install gate shows
    // up on the next App.vue refresh tick.
    confirmText.value = '';
    purgeData.value = false;
    uninstallExpanded.value = false;
    emit('changed');
  } catch (e: any) {
    const msg = e?.message || String(e);
    if (msg !== 'cancelled') uninstallError.value = msg;
  } finally {
    uninstallBusy.value = false;
    await loadInstallStatus();
  }
}

async function loadSettings() {
  try {
    blockEncrypted.value = (await GetSetting('block_encrypted_dns', 'true')) === 'true';
    fallbackDns.value = await GetSetting('fallback_dns', '');
  } catch (e: any) {
    error.value = e?.message || String(e);
  }
  settingsLoaded.value = true;
  await loadDisplayTimezone();
}

async function saveFallbackDns() {
  fallbackBusy.value = true;
  fallbackError.value = '';
  fallbackSaved.value = false;
  try {
    await SetSetting('fallback_dns', fallbackDns.value);
    // Re-read the canonical stored value (the daemon stores it verbatim;
    // this also confirms the write round-tripped) and refresh status so
    // the new Upstream list shows up.
    fallbackDns.value = await GetSetting('fallback_dns', '');
    fallbackSaved.value = true;
    await refreshStatus();
  } catch (e: any) {
    fallbackError.value = e?.message || String(e);
  } finally {
    fallbackBusy.value = false;
  }
}

async function refreshStatus() {
  try {
    sysStatus.value = await SystemDNSStatus();
    lastRefresh.value = new Date();
    if (!busy.value) error.value = '';
  } catch (e: any) {
    if (!busy.value) error.value = e?.message || String(e);
  }
  statusLoaded.value = true;
}

async function toggleEncrypted() {
  if (busy.value || !settingsLoaded.value) return; // the label's click isn't stopped by the disabled input
  busy.value = true;
  try {
    blockEncrypted.value = !blockEncrypted.value;
    await SetSetting('block_encrypted_dns', String(blockEncrypted.value));
    error.value = '';
    emit('changed');
  } catch (e: any) {
    error.value = e?.message || String(e);
    blockEncrypted.value = !blockEncrypted.value;
  } finally {
    busy.value = false;
  }
}

async function activate() {
  busy.value = true;
  error.value = '';
  try {
    sysStatus.value = await ActivateSystemDNS();
    lastRefresh.value = new Date();
    emit('changed');
  } catch (e: any) {
    error.value = e?.message || String(e);
  } finally {
    busy.value = false;
  }
}

async function deactivate() {
  busy.value = true;
  error.value = '';
  try {
    sysStatus.value = await DeactivateSystemDNS();
    lastRefresh.value = new Date();
    emit('changed');
  } catch (e: any) {
    error.value = e?.message || String(e);
  } finally {
    busy.value = false;
  }
}

onMounted(() => {
  loadSettings();
  refreshStatus();
  loadInstallStatus();
  loadGroups();
  // If we were mounted *because* the user clicked the banner (tab switch),
  // the prop is already set, so the watch above won't fire — handle it here.
  if (props.focusReinstallSeq) flashReinstall();
  // SystemDNSStatus runs networksetup + scutil subprocesses on the
  // daemon side — too expensive to call at 1.5s. 5s is still fast
  // enough to feel live; explicit user actions call refreshStatus()
  // directly so the user always sees immediate feedback.
  timer = window.setInterval(() => {
    refreshStatus();
    loadInstallStatus();
  }, 5000);
});
onUnmounted(() => {
  if (timer) window.clearInterval(timer);
  if (flashTimer) window.clearTimeout(flashTimer);
});
</script>

<template>
  <div class="panel">
    <h2>Settings</h2>
    <div class="row" style="gap: 4px; padding: 0; border-bottom: 1px solid var(--border); margin: 0 -2px 16px" data-tour="settings-tabs">
      <button v-for="t in TABS" :key="t.id" class="subtab" :class="{ active: view === t.id }" @click="view = t.id">{{ t.label }}</button>
    </div>
    <div v-if="error" class="error">{{ error }}</div>

    <div class="col" style="max-width: 820px; gap: 20px">

      <template v-if="view === 'dns'">
      <!-- Hijack panel -->
      <div data-tour="settings-hijack" class="col" style="gap: 10px; padding: 16px; background: var(--panel); border: 1px solid var(--border); border-radius: 8px">
        <div class="row" style="justify-content: space-between">
          <div class="col" style="gap: 2px">
            <strong>System DNS hijack</strong>
            <span class="muted" style="font-size: 11px">
              Refreshes every 5s ·
              {{ lastRefresh ? `last update ${fmtTime(lastRefresh)}` : '—' }}
            </span>
          </div>
          <span v-if="!statusLoaded" class="skeleton inline" style="width: 4.5em; height: 18px"></span>
          <span v-else-if="isAllActive" class="tag tag-route">ACTIVE</span>
          <span v-else-if="isPartial" class="tag tag-warn">PARTIAL ({{ hijackedCount }}/{{ perEntries.length }})</span>
          <span v-else class="tag tag-off">inactive</span>
        </div>

        <span class="muted" style="font-size: 12px">
          When active, every enabled service uses <code>127.0.0.1</code> as DNS
          so this firewall sees every query. Original settings are saved before
          activation and restored on deactivate.
        </span>
        <span class="muted" style="font-size: 11px; color: var(--warn)">
          ⚠ Limitation: VPN apps that push their own DNS via NetworkExtension
          (v2box, Tailscale, etc.) bypass this hijack while connected — those
          queries never reach the daemon, so <strong>no rules apply and no log
          entries appear for them</strong>. If your Logs tab is empty (or
          missing entries for domains you visited), set the VPN app's DNS
          upstream to <code>127.0.0.1</code> in the VPN's own settings.
        </span>

        <div v-if="!statusLoaded" class="skeleton-stack" style="margin-top: 8px; padding-top: 10px; border-top: 1px solid var(--border)">
          <span v-for="i in 3" :key="i" class="skeleton" style="width: 70%"></span>
        </div>
        <div v-else-if="sysStatus" class="col" style="gap: 6px; margin-top: 8px; padding-top: 10px; border-top: 1px solid var(--border)">
          <div class="row" style="gap: 12px"><span class="label muted" style="min-width: 140px">Upstream (validated)</span>
            <code v-if="sysStatus.upstream && sysStatus.upstream.length">{{ sysStatus.upstream.join('  •  ') }}</code>
            <span v-else class="muted" style="color: var(--warn)">none — daemon cannot resolve</span>
          </div>
          <div class="row" style="gap: 12px"><span class="label muted" style="min-width: 140px">Kernel sees</span>
            <code v-if="sysStatus.detectedResolvers && sysStatus.detectedResolvers.length">{{ sysStatus.detectedResolvers.join('  •  ') }}</code>
            <span v-else class="muted">—</span>
          </div>
          <div v-for="(ips, svc) in (sysStatus.perService || {})" :key="svc"
               class="row" style="gap: 12px">
            <span class="label muted" style="min-width: 140px">{{ svc }}</span>
            <code v-if="ips && ips.length">{{ ips.join('  •  ') }}</code>
            <span v-else class="muted">DHCP-supplied</span>
          </div>
        </div>

        <div class="row" style="margin-top: 8px; gap: 10px">
          <button class="primary" :disabled="busy || !statusLoaded || isAllActive" @click="activate">
            <span v-if="busy && !isAllActive" class="spinner"></span>{{ busy && !isAllActive ? 'Activating…' : 'Activate' }}
          </button>
          <button :disabled="busy || !statusLoaded || !isAnyActive" @click="deactivate">
            <span v-if="busy && isAllActive" class="spinner"></span>{{ busy && isAllActive ? 'Deactivating…' : 'Deactivate' }}
          </button>
        </div>
      </div>

      <!-- Encrypted DNS toggle -->
      <div data-tour="settings-doh" class="col" style="gap: 8px; padding: 14px; background: var(--panel); border: 1px solid var(--border); border-radius: 8px">
        <label class="row" style="justify-content: space-between">
          <div class="col" style="gap: 4px">
            <strong>Block encrypted DNS (DoH/DoT)</strong>
            <span class="muted" style="font-size: 12px">
              Drops TCP/853 (DoT) and TCP/443 to known DoH endpoints. Forces
              apps that use encrypted DNS — like Chrome's Secure DNS — to fall
              back to the system resolver, so this firewall can see them.
            </span>
            <span class="muted" style="font-size: 11px">
              Trade-off: your queries become visible to your ISP again.
            </span>
          </div>
          <label class="toggle" :class="{ stale: !settingsLoaded }" @click.prevent="toggleEncrypted">
            <input type="checkbox" :checked="blockEncrypted" :disabled="busy || !settingsLoaded" />
            <span class="track"></span>
          </label>
        </label>
      </div>

      <!-- Fallback DNS servers -->
      <div class="col" style="gap: 10px; padding: 14px; background: var(--panel); border: 1px solid var(--border); border-radius: 8px">
        <div class="col" style="gap: 4px">
          <strong>Fallback DNS servers</strong>
          <span class="muted" style="font-size: 12px; line-height: 1.5">
            Extra resolvers tried <em>only</em> when every network-local
            resolver (DHCP / VPN-pushed / your ISP) fails to resolve a name —
            SERVFAIL or timeout. The daemon ranks answers, so a local resolver
            that knows a name always wins; these are a safety net for names it
            can't resolve (e.g. a VPN whose DNS chokes on certain
            <code>.ir</code> CDN hosts).
          </span>
          <span class="muted" style="font-size: 11px; line-height: 1.5">
            One per line, or comma-separated. IPv4/IPv6, optional
            <code>:port</code> (default 53). Leave empty to use the built-in
            default (<code>1.1.1.1</code>, <code>8.8.8.8</code>).
          </span>
        </div>
        <textarea
          v-model="fallbackDns"
          :disabled="!settingsLoaded"
          :placeholder="settingsLoaded ? '1.1.1.1\n8.8.8.8' : 'Loading…'"
          @input="fallbackSaved = false; fallbackError = ''"
          spellcheck="false"
          rows="3"
          style="width: 100%; font-family: var(--mono, monospace); font-size: 12px; padding: 8px; background: var(--bg); color: var(--fg); border: 1px solid var(--border); border-radius: 6px; resize: vertical"
        ></textarea>
        <div class="row" style="gap: 10px; align-items: center">
          <button class="primary" :disabled="fallbackBusy || !settingsLoaded" @click="saveFallbackDns">
            {{ fallbackBusy ? 'Saving…' : 'Save' }}
          </button>
          <span v-if="fallbackSaved" class="muted" style="font-size: 11px; color: var(--success)">
            ✓ Saved — applied to the live upstream.
          </span>
          <span v-if="fallbackError" class="error" style="margin: 0">{{ fallbackError }}</span>
        </div>
      </div>
      </template>

      <template v-if="view === 'calls'">
      <CallSettings />
      </template>

      <template v-if="view === 'groups'">
      <GeoSettings />
      <SuggestSettings />
      </template>

      <template v-if="view === 'app'">
      <UpdateSettings />

      <!-- Display timezone -->
      <div class="col" style="gap: 10px; padding: 14px; background: var(--panel); border: 1px solid var(--border); border-radius: 8px">
        <div class="row" style="justify-content: space-between; align-items: flex-start; gap: 16px">
          <div class="col" style="gap: 4px; flex: 1">
            <strong>Timezone</strong>
            <span class="muted" style="font-size: 12px; line-height: 1.5">
              Zone used for every time shown in the app — logs, charts,
              health, subscriptions. Defaults to the system zone
              (<code>{{ systemTimezone }}</code>, {{ utcOffsetLabel(systemTimezone) }}) and
              follows it if it changes; choosing a zone here pins it.
            </span>
          </div>
          <span :class="displayTimezone ? 'tag tag-route' : 'tag tag-off'">
            {{ displayTimezone ? 'custom' : 'system' }}
          </span>
        </div>
        <div class="row" style="gap: 10px; align-items: center">
          <div style="min-width: 280px">
            <SearchSelect v-model="tzPick" :options="tzOptions" :disabled="tzBusy"
                          search-placeholder="search zones…" />
          </div>
          <button :disabled="tzBusy || !displayTimezone" @click="setTimezone('')">Use system</button>
          <span class="muted" style="font-size: 11px">now {{ fmtTime(new Date()) }}</span>
          <span v-if="tzError" class="error" style="margin: 0">{{ tzError }}</span>
        </div>
      </div>

      <!-- Backup & restore -->
      <div data-tour="settings-backup" class="col" style="gap: 10px; padding: 14px; background: var(--panel); border: 1px solid var(--border); border-radius: 8px">
        <div class="row" style="justify-content: space-between; align-items: flex-start; gap: 16px">
          <div class="col" style="gap: 4px; flex: 1">
            <strong>Backup &amp; restore</strong>
            <span class="muted" style="font-size: 12px; line-height: 1.5">
              Export your rules and custom groups to an encrypted file, or import
              one. Files are always encrypted with a passphrase you choose; you'll
              need that same passphrase to import. Importing only adds new entries —
              existing rules and groups are left untouched.
            </span>
          </div>
          <div class="row" style="gap: 6px; align-items: flex-start; flex-wrap: wrap; justify-content: flex-end">
            <button @click="openExportAll">Export everything…</button>
            <button @click="openExportChoose">Export by group…</button>
            <button class="primary" @click="importOpen = true">Import…</button>
          </div>
        </div>
      </div>
      </template>

      <template v-if="view === 'install'">
      <!-- Reinstall daemon (recovery) -->
      <div ref="reinstallCard" :class="{ 'reinstall-flash': reinstallFlash }"
           class="col" style="gap: 10px; padding: 14px; background: var(--panel); border: 1px solid var(--border); border-radius: 8px">
        <div class="row" style="justify-content: space-between; align-items: flex-start; gap: 16px">
          <div class="col" style="gap: 4px; flex: 1">
            <strong>Reinstall daemon</strong>
            <span class="muted" style="font-size: 12px; line-height: 1.5">
              Redeploys <code>/usr/local/bin/em-walld</code> from this app
              bundle and restarts the LaunchDaemon. Use this when you see
              an <em>"unknown method"</em> error — that means the daemon
              installed on disk is older than this app and doesn't know
              about newer features yet. Your rules DB is left alone.
            </span>
            <span class="muted" style="font-size: 11px; line-height: 1.5">
              The whole flow can take up to ~{{ REINSTALL_MAX_WAIT_MS / 1000 }} seconds:
              macOS asks for your password, the binary is overwritten, the
              old LaunchDaemon is booted out, and the new one is bootstrapped
              and kickstarted. Don't quit the app during it.
            </span>
            <span v-if="reinstallSucceeded" class="muted" style="font-size: 11px; color: var(--success)">
              ✓ Daemon redeployed and running.
            </span>
            <span v-if="reinstallError" class="error" style="margin: 4px 0 0 0">{{ reinstallError }}</span>
          </div>
          <div class="col" style="gap: 6px; align-items: flex-end">
            <button class="primary" :disabled="reinstallBusy" @click="reinstallDaemon">
              <template v-if="!reinstallBusy">Reinstall</template>
              <template v-else-if="reinstallStage === 'authorising'">Waiting for password…</template>
              <template v-else-if="reinstallStage === 'starting'">
                Starting daemon…<span v-if="reinstallSecondsLeft > 0"> ({{ reinstallSecondsLeft }}s)</span>
              </template>
              <template v-else>Reinstalling…</template>
            </button>
          </div>
        </div>
      </div>

      <!-- Uninstall (danger zone) -->
      <div data-tour="settings-uninstall" class="col" style="gap: 10px; padding: 14px; background: var(--panel); border: 1px solid rgba(255, 111, 111, 0.3); border-radius: 8px">
        <div class="row" style="justify-content: space-between; cursor: pointer" @click="uninstallExpanded = !uninstallExpanded">
          <strong style="color: var(--danger)">Uninstall em-wall</strong>
          <span class="muted" style="font-size: 11px">{{ uninstallExpanded ? '▾' : '▸' }}</span>
        </div>

        <template v-if="uninstallExpanded">
          <span class="muted" style="font-size: 12px; line-height: 1.55">
            Stops the daemon, removes <code>/usr/local/bin/em-walld</code>, the
            LaunchDaemon plist, and the pf anchor. Reverts the
            <code>anchor "em-wall"</code> line in <code>/etc/pf.conf</code>
            (a backup is written next to it). macOS will ask for your
            password.
          </span>
          <span class="muted" style="font-size: 11px; line-height: 1.5">
            <strong>Run this before dragging the app to Trash.</strong> The
            daemon binary and LaunchDaemon plist live outside the .app
            bundle, so deleting the app alone leaves a privileged process
            running with no UI to control it.
          </span>

          <!-- DNS hijack will be auto-deactivated; just a heads-up. -->
          <div v-if="dnsActiveHint"
               class="col" style="gap: 4px; padding: 10px 12px; background: rgba(255, 200, 110, 0.08); border: 1px solid rgba(255, 200, 110, 0.3); border-radius: 6px">
            <strong style="font-size: 12px">DNS hijack will be deactivated</strong>
            <span class="muted" style="font-size: 11px; line-height: 1.5">
              Every active network service currently has <code>127.0.0.1</code>
              as its DNS server. The uninstall will ask the daemon to restore
              the original DNS settings before removing it — your network
              shouldn't drop.
            </span>
          </div>

          <!-- What's about to disappear -->
          <div v-if="installStatus" class="col" style="gap: 3px; padding: 10px 12px; background: var(--bg-2, rgba(255,255,255,0.03)); border: 1px solid var(--border); border-radius: 6px">
            <div class="muted" style="font-size: 11px; text-transform: uppercase; letter-spacing: 0.5px">Will be removed</div>
            <div class="row" v-if="installStatus.binaryPresent" style="gap: 8px"><code>/usr/local/bin/em-walld</code></div>
            <div class="row" v-if="installStatus.plistPresent" style="gap: 8px"><code>/Library/LaunchDaemons/com.em-wall.daemon.plist</code></div>
            <div class="row" style="gap: 8px"><code>/etc/pf.anchors/em-wall</code></div>

            <div class="muted" style="font-size: 11px; text-transform: uppercase; letter-spacing: 0.5px; margin-top: 8px">User data</div>
            <div class="row" style="gap: 8px">
              <code>/usr/local/var/em-wall/rules.db</code>
              <span class="muted" style="font-size: 11px">
                ({{ installStatus.dbExists ? bytes(installStatus.dbSizeBytes) : 'absent' }})
              </span>
            </div>
            <div class="row" style="gap: 8px">
              <code>/usr/local/var/log/em-wall.log</code>
              <span class="muted" style="font-size: 11px">
                ({{ installStatus.logSizeBytes ? bytes(installStatus.logSizeBytes) : 'absent' }})
              </span>
            </div>
          </div>

          <!-- Purge toggle -->
          <label class="row" style="gap: 10px; align-items: flex-start">
            <input type="checkbox" v-model="purgeData" :disabled="uninstallBusy" style="margin-top: 3px" />
            <div class="col" style="gap: 2px">
              <span style="font-size: 13px"><strong>Also delete my rules and logs</strong></span>
              <span class="muted" style="font-size: 11px">
                Off by default — keeping the DB lets a future re-install
                pick up where you left off.
              </span>
            </div>
          </label>

          <!-- Typed-confirmation gate -->
          <div class="col" style="gap: 6px">
            <label class="muted" style="font-size: 11px">
              Type <code>{{ confirmRequired }}</code> to confirm:
            </label>
            <input type="text" v-model="confirmText"
                   :disabled="uninstallBusy"
                   :placeholder="confirmRequired"
                   style="padding: 6px 8px; background: var(--bg); border: 1px solid var(--border); border-radius: 4px; color: var(--text); font-size: 13px" />
          </div>

          <div v-if="uninstallError" class="error">{{ uninstallError }}</div>

          <div class="row" style="gap: 10px">
            <button :disabled="!canUninstall" @click="doUninstall"
                    style="background: var(--danger); color: white; border-color: var(--danger)">
              {{ uninstallBusy ? 'Uninstalling…' : (purgeData ? 'Uninstall and delete data' : 'Uninstall (keep data)') }}
            </button>
            <span class="muted" style="font-size: 11px">macOS will prompt for your password.</span>
          </div>
        </template>
      </div>
      </template>
    </div>

    <ExportDialog v-if="exportOpen"
                  :fixed="exportFixed"
                  :groups="knownGroups"
                  label="backup"
                  @close="closeExport"
                  @done="closeExport" />

    <ImportDialog v-if="importOpen"
                  @close="importOpen = false"
                  @done="onImportDone" />
  </div>
</template>

<style scoped>
.subtab {
  background: transparent;
  border: none;
  border-bottom: 2px solid transparent;
  border-radius: 0;
  padding: 8px 14px;
  color: var(--text-dim);
  font-size: 12px;
  cursor: pointer;
}
.subtab:hover { color: var(--text); }
.subtab.active {
  color: var(--text);
  border-bottom-color: var(--accent);
}
</style>
