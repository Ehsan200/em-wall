<script lang="ts" setup>
import { ref, computed } from 'vue';
import { SyncGroupPatterns, GroupsSyncTagPatterns, IgnoreGroupPatterns } from '../../wailsjs/go/main/App';
import type { ipc } from '../../wailsjs/go/models';
import GroupIcon from './GroupIcon.vue';

// Review a group's new domains one by one: sync the ones you want, ignore
// the rest. Ignored domains stop showing as "+N new", and Sync / Sync all
// skip them; they can be restored here later.
//   kind 'rules' — curated/custom drift (missingPatterns): Sync creates rules
//                  with the group's existing action and interface.
//   kind 'tag'   — geosite drift (tagNew): Add puts them in the definition.
const props = defineProps<{
  group: ipc.GroupDTO;
  kind: 'rules' | 'tag';
}>();
const emit = defineEmits<{ (e: 'done', msg: string): void; (e: 'close'): void }>();

const pending = computed<string[]>(() =>
  (props.kind === 'tag' ? props.group.tagNew : props.group.missingPatterns) || []);
const ignored = ref<string[]>([...(props.group.ignoredPatterns || [])]);

const picked = ref<Set<string>>(new Set(pending.value));
const restorePick = ref<Set<string>>(new Set());
const busy = ref(false);
const error = ref('');

function toggle(set: Set<string>, p: string) {
  set.has(p) ? set.delete(p) : set.add(p);
}
const allPicked = computed(() => pending.value.length > 0 && picked.value.size === pending.value.length);
function toggleAll() {
  picked.value = allPicked.value ? new Set() : new Set(pending.value);
}
const selected = computed(() => pending.value.filter(p => picked.value.has(p)));

async function run(fn: () => Promise<string>) {
  if (busy.value) return;
  busy.value = true;
  error.value = '';
  try {
    emit('done', await fn());
  } catch (e: any) {
    error.value = e?.message || String(e);
  } finally {
    busy.value = false;
  }
}

function syncSelected() {
  run(async () => {
    const pats = selected.value;
    if (props.kind === 'tag') {
      await GroupsSyncTagPatterns(props.group.key, pats);
      return `Added ${pats.length} domain(s) to ${props.group.displayName}.`;
    }
    const r = await SyncGroupPatterns(props.group.key, pats, false);
    return `Added ${r.created?.length || 0} new domain rule(s) to ${props.group.displayName}.`;
  });
}

function ignoreSelected() {
  run(async () => {
    const pats = selected.value;
    await IgnoreGroupPatterns(props.group.key, pats, false);
    return `Ignored ${pats.length} domain(s) of ${props.group.displayName}. Restore them from Review.`;
  });
}

function restoreSelected() {
  run(async () => {
    const pats = ignored.value.filter(p => restorePick.value.has(p));
    await IgnoreGroupPatterns(props.group.key, pats, true);
    return `${pats.length} domain(s) of ${props.group.displayName} are on offer again.`;
  });
}
</script>

<template>
  <div class="overlay" @click.self="emit('close')">
    <div class="dialog">
      <div class="row" style="gap: 8px; align-items: center; margin-bottom: 4px">
        <GroupIcon :group-key="group.key" :size="22" />
        <h3 style="margin: 0">Review new domains — {{ group.displayName }}</h3>
      </div>
      <p class="muted" style="font-size: 11px; margin: 0 0 12px; line-height: 1.5">
        <template v-if="kind === 'rules'">
          Synced domains get rules with this group's current action and interface.
        </template>
        <template v-else>
          geosite:{{ group.sourceTag?.toLowerCase() }} now lists these. Added domains join the
          group's definition; rules don't change until you Sync.
        </template>
        Ignored domains stop showing as new and Sync all skips them.
      </p>

      <div v-if="pending.length" class="list">
        <label class="item head">
          <input type="checkbox" :checked="allPicked"
                 :indeterminate.prop="picked.size > 0 && !allPicked" @change="toggleAll" />
          <span class="muted">{{ selected.length }} of {{ pending.length }} selected</span>
        </label>
        <label v-for="p in pending" :key="p" class="item">
          <input type="checkbox" :checked="picked.has(p)" @change="toggle(picked, p)" />
          <code>{{ p }}</code>
        </label>
      </div>
      <div v-else class="muted" style="font-size: 12px; padding: 6px 0">No new domains to review.</div>

      <div v-if="ignored.length" style="margin-top: 14px">
        <div class="lbl">Ignored ({{ ignored.length }})</div>
        <div class="list">
          <label v-for="p in ignored" :key="p" class="item dim">
            <input type="checkbox" :checked="restorePick.has(p)" @change="toggle(restorePick, p)" />
            <code>{{ p }}</code>
          </label>
        </div>
      </div>

      <div v-if="error" class="err">{{ error }}</div>

      <div class="row" style="gap: 8px; justify-content: flex-end; margin-top: 12px; flex-wrap: wrap">
        <button @click="emit('close')">Close</button>
        <button v-if="ignored.length" :disabled="busy || !restorePick.size" @click="restoreSelected"
                title="Offer the checked ignored domains for sync again">
          Restore {{ restorePick.size || '' }}
        </button>
        <button v-if="pending.length" :disabled="busy || !selected.length" @click="ignoreSelected"
                title="Don't offer the checked domains again">
          Ignore {{ selected.length || '' }}
        </button>
        <button v-if="pending.length" class="primary" :disabled="busy || !selected.length" @click="syncSelected">
          {{ busy ? 'Working…' : (kind === 'tag' ? 'Add' : 'Sync') + ' ' + (selected.length || '') }}
        </button>
      </div>
    </div>
  </div>
</template>

<style scoped>
.overlay {
  position: fixed; inset: 0; z-index: 50;
  background: rgba(0, 0, 0, 0.5);
  display: flex; align-items: center; justify-content: center;
}
.dialog {
  background: var(--panel); border: 1px solid var(--border); border-radius: 10px;
  padding: 18px; width: 480px; max-width: calc(100vw - 40px);
  max-height: calc(100vh - 60px); overflow: auto;
  box-shadow: 0 12px 40px rgba(0, 0, 0, 0.4);
}
.lbl { font-size: 11px; color: var(--text-dim); margin-bottom: 4px; }
.list {
  display: flex; flex-direction: column; max-height: 240px; overflow: auto;
  border: 1px solid var(--border); border-radius: 6px; background: var(--panel-2);
}
.item {
  display: flex; align-items: center; gap: 8px; padding: 4px 8px; font-size: 12px; cursor: pointer;
  border-bottom: 1px solid var(--border);
}
.item:last-child { border-bottom: none; }
.item.head { position: sticky; top: 0; background: var(--panel-2); font-size: 11px; }
.item.dim code { opacity: 0.6; }
.err {
  margin-top: 10px;
  background: rgba(255, 111, 111, 0.12); color: var(--danger);
  border-radius: 6px; padding: 6px 8px; font-size: 12px;
}
</style>
