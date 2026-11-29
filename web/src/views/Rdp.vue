<template>
  <div class="fullscreen">
    <div class="fs-top">
      <b>Web RDP</b><span>{{ name }}</span><span :style="{ color: state === '已连接' ? '#18a058' : '#f0a020' }">● {{ state }}</span>
      <div class="grow" />
      <button class="tb" @click="cad">Ctrl+Alt+Del</button>
      <button class="tb" @click="full">全屏</button>
      <button class="tb" @click="reconnect">重连</button>
    </div>
    <div ref="host" class="fs-body" tabindex="0" style="outline:none;display:flex;align-items:center;justify-content:center">
      <div v-if="err" class="err">{{ err }}</div>
    </div>
  </div>
</template>

<script setup lang="ts">
import { onMounted, onUnmounted, ref } from 'vue'
import { useRoute } from 'vue-router'
import Guacamole from 'guacamole-common-js'
import { get, post, wsURL } from '../api/http'

const route = useRoute()
const id = Number(route.params.id), cred = Number(route.query.cred || 0)
const host = ref<HTMLDivElement>(), name = ref(''), state = ref('连接中'), err = ref('')
let client: any, keyboard: any, display: HTMLElement | null = null

const stateNames: Record<number, string> = { 0: '空闲', 1: '连接中', 2: '等待中', 3: '已连接', 4: '断开中', 5: '已断开' }

async function connect() {
  err.value = ''; state.value = '连接中'
  try {
    const { ticket } = await post('/api/connect/rdp', { server_id: id, credential_id: cred })
    const tunnel = new Guacamole.WebSocketTunnel(wsURL('/ws/rdp'))
    client = new Guacamole.Client(tunnel)
    display = client.getDisplay().getElement()
    host.value!.appendChild(display!)
    client.onstatechange = (s: number) => { state.value = stateNames[s] || String(s) }
    client.onerror = (st: any) => { err.value = 'RDP 错误：' + (st?.message || st?.code) }
    const r = host.value!.getBoundingClientRect()
    const w = Math.floor(r.width), h = Math.floor(r.height)
    client.connect(`ticket=${ticket}&width=${w}&height=${h}&dpi=${Math.round(96 * (window.devicePixelRatio > 1 ? 1 : 1))}`)
    const mouse = new Guacamole.Mouse(display)
    mouse.onEach(['mousedown', 'mouseup', 'mousemove'], (e: any) => client.sendMouseState(e.state, true))
    keyboard = new Guacamole.Keyboard(host.value)
    keyboard.onkeydown = (k: number) => client.sendKeyEvent(1, k)
    keyboard.onkeyup = (k: number) => client.sendKeyEvent(0, k)
    host.value!.focus()
  } catch (e: any) { state.value = '失败'; err.value = e.message }
}
function onResize() {
  if (!client || !host.value) return
  const r = host.value.getBoundingClientRect()
  client.sendSize(Math.floor(r.width), Math.floor(r.height))
}
function cad() { if (!client) return; [0xffe3, 0xffe9, 0xffff].forEach(k => client.sendKeyEvent(1, k)); [0xffff, 0xffe9, 0xffe3].forEach(k => client.sendKeyEvent(0, k)) }
function full() { document.documentElement.requestFullscreen?.() }
function disconnect() { try { keyboard && (keyboard.onkeydown = keyboard.onkeyup = null); client?.disconnect() } catch {} if (display?.parentNode) display.parentNode.removeChild(display) }
function reconnect() { disconnect(); connect() }

onMounted(async () => {
  window.addEventListener('resize', onResize)
  try { const r = await get('/api/servers/' + id); name.value = r.server.name; document.title = 'RDP · ' + r.server.name } catch {}
  connect()
})
onUnmounted(() => { window.removeEventListener('resize', onResize); disconnect() })
</script>
<style scoped>
.tb { background: #2a2d34; color: #ddd; border: 1px solid #3a3d44; border-radius: 4px; padding: 3px 10px; cursor: pointer; font-size: 12px; }
.err { color: #f88; position: absolute; top: 20px; left: 20px; }
</style>
