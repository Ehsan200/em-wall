<script lang="ts">
// Module scope: one fetch per group key across every icon instance (the
// map draws one per flow).
const cache = new Map<string, Promise<string>>();
</script>

<script lang="ts" setup>
import { ref, watch, onMounted } from 'vue';
import { GroupIcon as FetchGroupIcon } from '../../wailsjs/go/main/App';

const props = defineProps<{
  groupKey: string;
  size?: number;
}>();

const dataUrl = ref<string>('');

async function load(key: string) {
  if (!key) return;
  let p = cache.get(key);
  if (!p) {
    p = (async () => {
      const r = await FetchGroupIcon(key);
      return `data:${r.mime};base64,${r.data}`;
    })();
    cache.set(key, p);
  }
  try {
    dataUrl.value = await p;
  } catch {
    cache.delete(key);
  }
}

onMounted(() => load(props.groupKey));
watch(() => props.groupKey, (k) => load(k));
</script>

<template>
  <img
    v-if="dataUrl"
    :src="dataUrl"
    :width="size || 24"
    :height="size || 24"
    style="border-radius: 22%; flex-shrink: 0; object-fit: cover; background: var(--panel-2)"
  />
  <span v-else :style="{ width: (size || 24) + 'px', height: (size || 24) + 'px' }" class="placeholder"></span>
</template>

<style scoped>
/* While the icon loads: a quiet badge of the same shape, so rows don't jump. */
.placeholder {
  display: inline-block; border-radius: 22%;
  background: linear-gradient(135deg, var(--panel-2), var(--border));
  box-shadow: inset 0 0 0 1px rgba(255, 255, 255, 0.06);
}
</style>
