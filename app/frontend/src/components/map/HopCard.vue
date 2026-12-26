<script lang="ts" setup>
import type { Pin } from './scene';
import { ROLE_LABEL, hopCity } from './types';

// What we know about the servers at one spot, and how sure we are.
defineProps<{ pin: Pin; apps: string[] }>();
defineEmits<{ (e: 'close'): void }>();

const STATE: Record<string, string> = { ok: 'Working', flaky: 'Unstable: it keeps dropping connections', down: 'Not answering' };
</script>

<template>
  <div class="card" role="dialog" :aria-label="pin.title">
    <button class="x" aria-label="Close" @click="$emit('close')">✕</button>
    <div v-for="(s, i) in pin.stops.slice(0, 6)" :key="i" class="hop">
      <div class="line">
        <strong :title="s.hop.label">{{ s.hop.label || '—' }}</strong>
        <span class="role">{{ ROLE_LABEL[s.hop.role] || s.hop.role }}</span>
      </div>
      <dl>
        <template v-if="s.hop.state"><dt>Health</dt><dd :class="s.hop.state">{{ STATE[s.hop.state] || s.hop.state }}{{ s.hop.ms ? ` · ${s.hop.ms} ms` : '' }}</dd></template>
        <template v-if="hopCity(s.hop)"><dt>Place</dt><dd>{{ hopCity(s.hop) }}<template v-if="s.hop.city && s.hop.countryName">, {{ s.hop.countryName }}</template></dd></template>
        <template v-if="s.hop.host && s.hop.host !== s.hop.label"><dt>Host</dt><dd><code>{{ s.hop.host }}</code></dd></template>
        <template v-if="s.hop.ip && s.hop.ip !== s.hop.label"><dt>IP</dt><dd><code>{{ s.hop.ip }}</code></dd></template>
        <template v-if="s.hop.org || s.hop.asn"><dt>Network</dt><dd>{{ s.hop.org || 'Unknown' }}<template v-if="s.hop.asn"> · AS{{ s.hop.asn }}</template></dd></template>
      </dl>
      <p v-if="s.hop.precision === 'country'">Only the country is known, so it sits at the country's centre.</p>
      <p v-if="s.hop.uncertain">
        Best guess: xray picks a node for each connection, and this one was picked most in the last 30 seconds.
        <template v-if="s.hop.alternatives?.length">Also used: {{ s.hop.alternatives.join(', ') }}.</template>
      </p>
    </div>
    <p v-if="pin.stops.length > 6">and {{ pin.stops.length - 6 }} more</p>
    <p v-if="apps.length" class="used">Used by {{ apps.slice(0, 5).join(', ') }}{{ apps.length > 5 ? ` and ${apps.length - 5} more` : '' }}</p>
  </div>
</template>

<style scoped>
.card {
  position: absolute; left: 0; top: 0; z-index: 3;
  width: 280px; max-height: 340px; overflow: auto;
  padding: 10px 12px;
  background: var(--panel); border: 1px solid #3a3a49; border-radius: 10px;
  box-shadow: 0 10px 30px rgba(0, 0, 0, 0.45);
  font-size: 12px; cursor: default; user-select: text;
}
.x { position: absolute; right: 6px; top: 6px; width: 24px; height: 24px; padding: 0; border: 0; background: none; color: var(--text-dim); }
.hop + .hop { margin-top: 10px; padding-top: 10px; border-top: 1px solid var(--border); }
.line { display: flex; gap: 8px; align-items: baseline; padding-right: 24px; }
.line strong { min-width: 0; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
.role { flex: none; color: var(--text-dim); }
dl { display: grid; grid-template-columns: 58px minmax(0, 1fr); gap: 3px 8px; margin: 5px 0 0; }
dt { color: var(--text-dim); }
dd { margin: 0; overflow-wrap: anywhere; }
dd.ok { color: var(--success); } dd.flaky { color: var(--warn); } dd.down { color: var(--danger); }
code { font-size: 11px; }
p { margin: 6px 0 0; color: var(--text-dim); line-height: 1.4; }
.used { padding-top: 8px; border-top: 1px solid var(--border); color: var(--text); }
</style>
