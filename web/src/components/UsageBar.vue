<template>
  <div class="ub">
    <div class="ub-l"><span>{{ label }}</span><span class="mono">{{ value == null ? '-' : value.toFixed(1) + '%' }}</span></div>
    <div class="bar"><i :style="{ width: Math.min(100, value || 0) + '%', background: color }" /></div>
  </div>
</template>
<script setup lang="ts">
import { computed } from 'vue'
const p = defineProps<{ label: string; value: number | null }>()
const color = computed(() => (p.value || 0) >= 90 ? '#d03050' : (p.value || 0) >= 75 ? '#f0a020' : '#18a058')
</script>
<style scoped>
.ub { font-size: 12px; }
.ub-l { display: flex; justify-content: space-between; margin-bottom: 3px; opacity: .85; }
</style>
