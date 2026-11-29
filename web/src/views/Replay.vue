<template>
  <div class="fullscreen">
    <div class="fs-top">
      <b>会话回放</b><span>#{{ id }}</span><span class="muted">{{ pos.toFixed(1) }}s / {{ total.toFixed(1) }}s</span>
      <div class="grow" />
      <select v-model.number="speed" class="tb"><option :value="1">1x</option><option :value="2">2x</option><option :value="4">4x</option><option :value="16">16x</option></select>
      <button class="tb" @click="toggle">{{ playing ? '暂停' : '播放' }}</button>
      <button class="tb" @click="restart">从头播放</button>
    </div>
    <div class="fs-body"><div ref="el" style="position:absolute;inset:6px" /><div v-if="err" style="color:#f88;padding:20px">{{ err }}</div></div>
  </div>
</template>

<script setup lang="ts">
import { onMounted, onUnmounted, ref } from 'vue'
import { useRoute } from 'vue-router'
import { Terminal } from '@xterm/xterm'
import '@xterm/xterm/css/xterm.css'
import { useAuth } from '../store'

const id = Number(useRoute().params.id), auth = useAuth()
const el = ref<HTMLDivElement>(), err = ref(''), pos = ref(0), total = ref(0), speed = ref(1), playing = ref(false)
let term: Terminal, events: [number, string, string][] = [], idx = 0, timer: any

async function load() {
  const r = await fetch(`/api/sessions/${id}/recording`, { headers: { Authorization: 'Bearer ' + auth.token } })
  if (!r.ok) { err.value = '无法加载录像：' + (await r.text()); return }
  const lines = (await r.text()).split('\n').filter(Boolean)
  const hdr = JSON.parse(lines[0])
  term = new Terminal({ cols: hdr.width || 120, rows: hdr.height || 32, fontSize: 14, theme: { background: '#000' }, disableStdin: true })
  term.open(el.value!)
  events = lines.slice(1).map(l => JSON.parse(l))
  total.value = events.length ? events[events.length - 1][0] : 0
  play()
}
function step() {
  if (!playing.value) return
  if (idx >= events.length) { playing.value = false; return }
  const [t, kind, data] = events[idx]
  if (kind === 'o') term.write(data)
  pos.value = t; idx++
  const next = idx < events.length ? Math.min((events[idx][0] - t) / speed.value, 2) : 0
  timer = setTimeout(step, next * 1000)
}
function play() { playing.value = true; step() }
function toggle() { playing.value ? (playing.value = false, clearTimeout(timer)) : play() }
function restart() { clearTimeout(timer); term.reset(); idx = 0; pos.value = 0; play() }
onMounted(load)
onUnmounted(() => { clearTimeout(timer); term?.dispose() })
</script>
<style scoped>
.tb { background: #2a2d34; color: #ddd; border: 1px solid #3a3d44; border-radius: 4px; padding: 3px 10px; cursor: pointer; font-size: 12px; }
</style>
