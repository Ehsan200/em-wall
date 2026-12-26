<script lang="ts" setup>
import { computed, onMounted, onUnmounted, ref } from 'vue';
import { Calls, SetSetting } from '../../wailsjs/go/main/App';
import type { ipc } from '../../wailsjs/go/models';
import { startPoll } from '../poll';
import { fmtTime } from '../timezone';

// Settings → Calls: one switch per call service (daemon/calls.go). On means
// em-wall times both ways and sends the call's media direct while that is
// clearly faster; no rule changes.
const services = ref<ipc.CallServiceDTO[]>([]);
const checking = ref(false);
const loaded = ref(false);
const busy = ref('');
const error = ref('');
let stop: (() => void) | undefined;

const anyOn = computed(() => services.value.some((s) => s.enabled));

async function load(check = false) {
  try {
    const r = await Calls(check);
    services.value = r.services ?? [];
    checking.value = r.checking;
    error.value = '';
  } catch (e: any) {
    error.value = e?.message || String(e);
  }
  loaded.value = true;
}

async function toggle(s: ipc.CallServiceDTO) {
  if (busy.value) return;
  busy.value = s.service;
  try {
    await SetSetting(s.setting, String(!s.enabled));
    await load();
  } catch (e: any) {
    error.value = e?.message || String(e);
  } finally {
    busy.value = '';
  }
}

const company = (s: ipc.CallServiceDTO) => (s.service === 'teams' ? 'Microsoft' : 'Google');

function reason(s: ipc.CallServiceDTO): string {
  switch (s.reason) {
    case 'paused': return 'Your route rules are off, so everything goes direct.';
    case 'unrouted': return 'None of your rules send these calls through a proxy, so they go direct anyway.';
    case 'checking': return 'Measuring both ways…';
    case 'faster': return 'Direct is clearly faster.';
    case 'proxy-no-udp': return 'The proxy can’t carry live audio and video.';
    case 'slower': return 'Direct isn’t clearly faster.';
    case 'blocked': return 'Direct calls get no answer on this network.';
    case 'route-failed': return 'macOS didn’t accept the direct route. Logs → Daemon has the details.';
    case 'no-network': return 'There’s no network connection right now.';
  }
  return '';
}

const goesDirect = (s: ipc.CallServiceDTO) => s.direct || s.reason === 'paused' || s.reason === 'unrouted';
const measured = (s: ipc.CallServiceDTO) => s.directMs >= 0 || s.proxyMs >= 0;
const ms = (n: number) => (n < 0 ? 'no answer' : `${n} ms`);

onMounted(() => {
  load();
  stop = startPoll(() => load(), 2000);
});
onUnmounted(() => stop?.());
</script>

<template>
  <div data-tour="settings-calls" class="col card">
    <div class="col" style="gap: 4px">
      <strong>Send calls direct when it’s faster</strong>
      <span class="muted text">
        A call’s audio and video follow your rules, and the detour through a proxy can make them lag.
        Turn a service on and em-wall measures both ways, then sends the call direct while that’s
        clearly faster. Sign-in, chat and everything else keep following your rules.
      </span>
    </div>

    <div v-if="!loaded" class="skeleton-stack">
      <span v-for="i in 2" :key="i" class="skeleton" style="width: 60%"></span>
    </div>

    <div v-for="s in services" :key="s.service" class="service">
      <div class="col" style="gap: 5px; flex: 1; min-width: 0">
        <div class="row" style="gap: 8px">
          <strong style="font-size: 13px">{{ s.name }}</strong>
          <template v-if="s.enabled">
            <span v-if="goesDirect(s)" class="tag tag-allow">direct now</span>
            <span v-else class="tag tag-route">follows your rules</span>
          </template>
        </div>
        <span v-if="!s.enabled" class="muted text">Off. Calls follow your rules.</span>
        <template v-else>
          <span class="muted text">
            {{ reason(s) }}<template v-if="s.pending"> em-wall switches when the current call ends.</template>
          </span>
          <span v-if="measured(s)" class="muted times">
            Direct <b>{{ ms(s.directMs) }}</b>
            <span class="sep">·</span> Through {{ s.via || 'the proxy' }} <b>{{ ms(s.proxyMs) }}</b>
            <template v-if="s.checkedAt">
              <span class="sep">·</span> measured {{ fmtTime(s.checkedAt, { hour: '2-digit', minute: '2-digit' }) }}
            </template>
          </span>
        </template>
      </div>
      <label class="toggle" :class="{ stale: busy === s.service }" @click.prevent="toggle(s)">
        <input type="checkbox" :checked="s.enabled" :disabled="!!busy" :aria-label="`Send ${s.name} calls direct when it’s faster`" />
        <span class="track"></span>
      </label>
    </div>

    <div v-if="services.length" class="row" style="gap: 10px">
      <button :disabled="!anyOn || checking" @click="load(true)">
        <span v-if="checking" class="spinner"></span>{{ checking ? 'Measuring…' : 'Measure again' }}
      </button>
      <span class="muted" style="font-size: 11px">em-wall also measures every 5 minutes and when your network changes.</span>
    </div>

    <span v-if="services.length" class="text" style="color: var(--warn)">
      On a direct call, {{ services.map(company).join(' or ') }} sees your real IP address.
    </span>
    <span v-if="error" class="error" style="margin: 0">{{ error }}</span>
  </div>
</template>

<style scoped>
.card {
  gap: 14px; padding: 16px;
  background: var(--panel); border: 1px solid var(--border); border-radius: 8px;
}
.text { font-size: 12px; line-height: 1.5; }
.service {
  display: flex; align-items: flex-start; justify-content: space-between; gap: 16px;
  padding-top: 12px; border-top: 1px solid var(--border);
}
.times { font-size: 11px; font-variant-numeric: tabular-nums; }
.times b { color: var(--text); font-weight: 600; }
.sep { opacity: 0.5; margin: 0 5px; }
</style>
