<template>
  <div class="fullscreen">
    <div class="fs-top">
      <b>桌面监看</b><span>{{ name }}</span><span :style="{ color: state === '已连接' ? '#18a058' : '#f0a020' }">● {{ state }}</span>
      <span class="badge" :class="control ? 'ctl' : 'view'">{{ control ? '控制模式' : '只看模式' }}</span>
      <span v-if="viewers.length" class="muted">观看者：{{ viewers.join('、') }}</span>
      <div class="grow" />
      <span class="muted">{{ fpsNow }} fps · {{ kb }} KB/帧</span>
      <select v-model="quality" class="tb" @change="applyCfg">
        <option value="low">流畅</option><option value="mid">标准</option><option value="high">高清</option>
      </select>
      <button class="tb" @click="toggleControl">{{ control ? '切换为只看' : '接管控制' }}</button>
      <template v-if="control">
        <button class="tb" @click="send({ t: 'cad' })">Ctrl+Alt+Del</button>
        <button class="tb" @click="sendText">发送文本</button>
      </template>
      <button class="tb" @click="shot">截图</button>
      <button class="tb" @click="full">全屏</button>
    </div>
    <div class="fs-body" style="display:flex;align-items:center;justify-content:center">
      <canvas ref="cv" tabindex="0" :style="{ cursor: control ? 'none' : 'default' }"
        @mousemove="mm" @mousedown.prevent="md($event, 'down')" @mouseup.prevent="md($event, 'up')" @wheel.prevent="wh" @contextmenu.prevent
        @keydown.prevent="kd($event, true)" @keyup.prevent="kd($event, false)" />
      <div v-if="err" class="err">{{ err }}</div>
    </div>
  </div>
</template>

<script setup lang="ts">
import { onMounted, onUnmounted, ref } from 'vue'
import { useRoute } from 'vue-router'
import { get, post, wsURL } from '../api/http'

const route = useRoute()
const id = Number(route.params.id)
const cv = ref<HTMLCanvasElement>(), name = ref(''), state = ref('连接中'), err = ref('')
const control = ref(false), viewers = ref<string[]>([]), quality = ref('mid')
const fpsNow = ref(0), kb = ref(0)
let ws: WebSocket | null = null, frames = 0, fpsTimer: any, lastMove = 0

async function connect() {
  err.value = ''; state.value = '连接中'
  try {
    const { ticket } = await post('/api/connect/desktop', { server_id: id, control: control.value })
    ws = new WebSocket(wsURL('/ws/desktop?ticket=' + ticket))
    ws.binaryType = 'blob'
    ws.onmessage = async e => {
      if (typeof e.data === 'string') {
        const m = JSON.parse(e.data)
        if (m.t === 'viewers') viewers.value = m.users
        if (m.t === 'error') err.value = m.msg
        return
      }
      state.value = '已连接'
      frames++; kb.value = Math.round(e.data.size / 1024)
      const bmp = await createImageBitmap(e.data)
      const c = cv.value!
      if (c.width !== bmp.width || c.height !== bmp.height) { c.width = bmp.width; c.height = bmp.height; fitCanvas() }
      c.getContext('2d')!.drawImage(bmp, 0, 0)
      bmp.close()
    }
    ws.onclose = (e: CloseEvent) => { state.value = e.reason || '已断开' }
  } catch (e: any) { state.value = '失败'; err.value = e.message; if (control.value) control.value = false }
}
function fitCanvas() {
  const c = cv.value!, box = c.parentElement!.getBoundingClientRect()
  const r = Math.min(box.width / c.width, box.height / c.height, 1.0001)
  c.style.width = c.width * r + 'px'; c.style.height = c.height * r + 'px'
}
function send(m: any) { if (control.value && ws?.readyState === 1) ws.send(JSON.stringify(m)) }
function rel(e: MouseEvent) { const r = cv.value!.getBoundingClientRect(); return { x: (e.clientX - r.left) / r.width, y: (e.clientY - r.top) / r.height } }
function mm(e: MouseEvent) { const now = performance.now(); if (now - lastMove < 30) return; lastMove = now; send({ t: 'move', ...rel(e) }) }
function md(e: MouseEvent, t: string) { cv.value!.focus(); send({ t, b: e.button, ...rel(e) }) }
function wh(e: WheelEvent) { send({ t: 'wheel', d: e.deltaY > 0 ? -120 : 120 }) }
function kd(e: KeyboardEvent, down: boolean) { send({ t: 'key', code: e.code, down }) }
function sendText() { const s = prompt('输入要发送到远程桌面的文本（支持中文）'); if (s) send({ t: 'text', text: s }) }
function applyCfg() {
  const q = { low: { fps: 6, q: 40, x: 0.6 }, mid: { fps: 10, q: 60, x: 1 }, high: { fps: 15, q: 80, x: 1 } }[quality.value]!
  if (ws?.readyState === 1) ws.send(JSON.stringify({ t: 'cfg', fps: q.fps, q: q.q, x: q.x }))
}
async function toggleControl() { control.value = !control.value; ws?.close(); await connect() }
function shot() { const a = document.createElement('a'); a.href = cv.value!.toDataURL('image/png'); a.download = `${name.value}-${Date.now()}.png`; a.click() }
function full() { document.documentElement.requestFullscreen?.() }

onMounted(async () => {
  window.addEventListener('resize', fitCanvas)
  fpsTimer = setInterval(() => { fpsNow.value = frames; frames = 0 }, 1000)
  try { const r = await get('/api/servers/' + id); name.value = r.server.name; document.title = '桌面 · ' + r.server.name } catch {}
  connect()
})
onUnmounted(() => { window.removeEventListener('resize', fitCanvas); clearInterval(fpsTimer); ws?.close() })
</script>
<style scoped>
.tb { background: #2a2d34; color: #ddd; border: 1px solid #3a3d44; border-radius: 4px; padding: 3px 10px; cursor: pointer; font-size: 12px; }
.badge { padding: 1px 8px; border-radius: 10px; font-size: 12px; }
.badge.view { background: #2d3a4d; color: #8cb4ff; } .badge.ctl { background: #4d2d2d; color: #ff9c9c; }
canvas { outline: none; background: #111; }
.err { color: #f88; position: absolute; top: 20px; left: 20px; right: 20px; }
</style>
