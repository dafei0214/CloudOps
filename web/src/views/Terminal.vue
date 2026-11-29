<template>
  <div class="fullscreen">
    <div class="fs-top">
      <b>Web SSH</b><span>{{ name }}</span><span :style="{ color: state === '已连接' ? '#18a058' : '#f0a020' }">● {{ state }}</span>
      <div class="grow" /><span class="muted">会话全程录像并记录命令</span>
      <button class="tb" @click="reconnect">重连</button>
    </div>
    <div class="fs-body"><div ref="el" style="position:absolute;inset:6px" /></div>
  </div>
</template>

<script setup lang="ts">
import { onMounted, onUnmounted, ref } from 'vue'
import { useRoute } from 'vue-router'
import { Terminal } from '@xterm/xterm'
import { FitAddon } from '@xterm/addon-fit'
import '@xterm/xterm/css/xterm.css'
import { get, post, wsURL } from '../api/http'

const route = useRoute()
const id = Number(route.params.id), cred = Number(route.query.cred || 0)
const el = ref<HTMLDivElement>(), name = ref(''), state = ref('连接中')
let term: Terminal, fit: FitAddon, ws: WebSocket | null = null

async function connect() {
  state.value = '连接中'
  try {
    const { ticket } = await post('/api/connect/ssh', { server_id: id, credential_id: cred })
    ws = new WebSocket(wsURL('/ws/ssh?ticket=' + ticket))
    ws.binaryType = 'arraybuffer'
    ws.onopen = () => { state.value = '已连接'; sendSize(); term.focus() }
    ws.onmessage = e => term.write(typeof e.data === 'string' ? e.data : new Uint8Array(e.data))
    ws.onclose = () => { state.value = '已断开'; term.write('\r\n\x1b[31m[连接已关闭]\x1b[0m\r\n') }
  } catch (e: any) { state.value = '失败'; term.write('\x1b[31m' + e.message + '\x1b[0m\r\n') }
}
function sendSize() { ws?.readyState === 1 && ws.send(JSON.stringify({ t: 'resize', cols: term.cols, rows: term.rows })) }
function reconnect() { ws?.close(); term.reset(); connect() }
function onResize() { fit.fit(); sendSize() }

onMounted(async () => {
  term = new Terminal({ cursorBlink: true, fontSize: 14, fontFamily: 'Menlo, Consolas, "DejaVu Sans Mono", monospace', theme: { background: '#000000' }, scrollback: 5000 })
  fit = new FitAddon(); term.loadAddon(fit); term.open(el.value!); fit.fit()
  term.onData(d => ws?.readyState === 1 && ws.send(JSON.stringify({ t: 'data', d })))
  window.addEventListener('resize', onResize)
  try { const r = await get('/api/servers/' + id); name.value = r.server.name; document.title = 'SSH · ' + r.server.name } catch {}
  connect()
})
onUnmounted(() => { window.removeEventListener('resize', onResize); ws?.close(); term?.dispose() })
</script>
<style scoped>
.tb { background: #2a2d34; color: #ddd; border: 1px solid #3a3d44; border-radius: 4px; padding: 3px 10px; cursor: pointer; font-size: 12px; }
</style>
