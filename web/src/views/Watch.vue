<template>
  <div class="fullscreen">
    <div class="fs-top">
      <b>会话监看</b><span>{{ title }}</span><span :style="{ color: state === '监看中' ? '#18a058' : '#f0a020' }">● {{ state }}</span>
      <div class="grow" /><span class="muted">只读：你的输入不会发送到服务器 · 监看行为已记录审计</span>
      <button v-if="auth.isAdmin && state === '监看中'" class="tb danger" @click="kill">阻断会话</button>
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
import { post, wsURL } from '../api/http'
import { useAuth } from '../store'

const auth = useAuth(), route = useRoute()
const id = Number(route.params.id)
const el = ref<HTMLDivElement>(), title = ref(''), state = ref('连接中')
let term: Terminal, fit: FitAddon, ws: WebSocket | null = null

async function connect() {
  try {
    const { ticket, session } = await post(`/api/sessions/${id}/watch`)
    title.value = `${session.username} → ${session.server_name}（会话 #${id}）`
    document.title = '监看 · ' + session.server_name
    ws = new WebSocket(wsURL('/ws/watch?ticket=' + ticket))
    ws.binaryType = 'arraybuffer'
    ws.onopen = () => { state.value = '监看中' }
    ws.onmessage = e => term.write(typeof e.data === 'string' ? e.data : new Uint8Array(e.data))
    ws.onclose = () => { state.value = '已结束' }
  } catch (e: any) { state.value = '失败'; term.write('\x1b[31m' + e.message + '\x1b[0m\r\n') }
}
async function kill() {
  const reason = window.prompt('中断原因（会显示给对方，可留空）', '')
  if (reason === null) return
  try { await post(`/api/sessions/${id}/kill`, { reason }) } catch (e: any) { term.write('\r\n\x1b[31m' + e.message + '\x1b[0m\r\n') }
}
function onResize() { fit.fit() }
onMounted(() => {
  term = new Terminal({ disableStdin: true, cursorBlink: false, fontSize: 14, fontFamily: 'Menlo, Consolas, "DejaVu Sans Mono", monospace', theme: { background: '#000000' }, scrollback: 5000 })
  fit = new FitAddon(); term.loadAddon(fit); term.open(el.value!); fit.fit()
  window.addEventListener('resize', onResize)
  connect()
})
onUnmounted(() => { window.removeEventListener('resize', onResize); ws?.close(); term?.dispose() })
</script>
<style scoped>
.tb { background: #2a2d34; color: #ddd; border: 1px solid #3a3d44; border-radius: 4px; padding: 3px 10px; cursor: pointer; font-size: 12px; }
.danger { background: #5c1f24; border-color: #8a2c33; color: #ffd6d9; }
</style>
