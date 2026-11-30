<template>
  <div>
    <div class="toolbar">
      <n-button size="small" :loading="loading" @click="load">刷新</n-button>
      <span v-if="info.version" class="muted" style="font-size:12px">Docker {{ info.version }} · {{ list.length }} 个容器 · 运行中 {{ list.filter(c => c.state === 'running').length }}</span>
    </div>
    <n-empty v-if="info.installed === false" description="该服务器未安装 Docker" style="padding:40px 0" />
    <n-alert v-else-if="info.running === false" type="warning" title="Docker 未运行" :bordered="false">{{ info.error }}</n-alert>
    <n-data-table v-else :columns="cols" :data="list" :row-key="(r: any) => r.id" size="small" :loading="loading && !list.length" :scroll-x="1160" />

    <n-modal v-model:show="logs.show" preset="card" :title="'容器日志：' + logs.name" style="width:min(1100px,94vw)">
      <template #header-extra>
        <n-space size="small"><n-select v-model:value="logs.tail" size="tiny" :options="[200, 500, 2000].map(v => ({ label: '最近 ' + v + ' 行', value: v }))" style="width:120px" @update:value="loadLogs" />
          <n-button size="tiny" @click="loadLogs">刷新</n-button></n-space>
      </template>
      <pre ref="logEl" class="out mono logs">{{ logs.text || (logs.loading ? '加载中…' : '（无日志）') }}</pre>
    </n-modal>
  </div>
</template>

<script setup lang="ts">
import { h, nextTick, reactive, ref } from 'vue'
import { NButton, NDataTable, NTag, NSpace, NEmpty, NAlert, NModal, NSelect, NPopconfirm, useMessage } from 'naive-ui'
import { op } from '../../api/ops'

const props = defineProps<{ serverId: number }>()
const msg = useMessage()
const info = ref<any>({}), list = ref<any[]>([]), loading = ref(false), busy = ref('')
const logs = reactive({ show: false, id: '', name: '', tail: 200, text: '', loading: false }), logEl = ref<HTMLElement>()

async function load() {
  loading.value = true
  try { info.value = await op(props.serverId, 'docker.ps'); list.value = info.value.containers || [] } catch (e: any) { msg.error(e.message) } finally { loading.value = false }
}
load()
const names: Record<string, string> = { start: '启动', stop: '停止', restart: '重启', pause: '暂停', unpause: '恢复' }
async function act(c: any, action: string) {
  busy.value = c.id + action
  try { await op(props.serverId, 'docker.action', { id: c.id, action }); msg.success(`${c.name}：${names[action]}成功`); load() }
  catch (e: any) { msg.error(e.message) } finally { busy.value = '' }
}
async function openLogs(c: any) { Object.assign(logs, { show: true, id: c.id, name: c.name, text: '' }); loadLogs() }
async function loadLogs() {
  logs.loading = true
  try { logs.text = (await op(props.serverId, 'docker.logs', { id: logs.id, tail: logs.tail })).logs; nextTick(() => { if (logEl.value) logEl.value.scrollTop = logEl.value.scrollHeight }) }
  catch (e: any) { msg.error(e.message) } finally { logs.loading = false }
}
const stateTag = (s: string) => ({ running: ['success', '运行中'], exited: ['default', '已停止'], paused: ['warning', '已暂停'], restarting: ['warning', '重启中'], dead: ['error', '异常'], created: ['default', '已创建'] } as any)[s] || ['default', s]
const cols = [
  { title: '容器', key: 'name', width: 160, fixed: 'left' as const, render: (r: any) => h('div', [h('b', r.name), h('div', { class: 'mono muted', style: 'font-size:11px' }, r.id)]) },
  { title: '镜像', key: 'image', minWidth: 150, ellipsis: { tooltip: true as const }, render: (r: any) => h('span', { class: 'mono', style: 'font-size:12px' }, r.image) },
  { title: '状态', key: 'state', width: 130, render: (r: any) => h('div', [h(NTag, { size: 'small', bordered: false, type: stateTag(r.state)[0] }, () => stateTag(r.state)[1]), h('div', { class: 'muted', style: 'font-size:11px' }, r.status)]) },
  { title: '端口', key: 'ports', width: 170, ellipsis: { tooltip: true as const }, render: (r: any) => h('span', { class: 'mono', style: 'font-size:12px' }, r.ports || '-') },
  { title: 'CPU', key: 'cpu', width: 70, render: (r: any) => r.cpu || '-' },
  { title: '内存', key: 'mem', width: 150, render: (r: any) => r.mem ? `${r.mem}（${r.mem_perc}）` : '-' },
  { title: '网络 I/O', key: 'net_io', width: 130, render: (r: any) => r.net_io || '-' },
  { title: '操作', key: 'act', width: 200, render: (r: any) => h(NSpace, { size: 2 }, () => [
    r.state !== 'running' && r.state !== 'paused' ? h(NButton, { size: 'tiny', quaternary: true, type: 'primary', loading: busy.value === r.id + 'start', onClick: () => act(r, 'start') }, () => '启动') : null,
    r.state === 'running' ? h(NPopconfirm, { onPositiveClick: () => act(r, 'stop') }, { trigger: () => h(NButton, { size: 'tiny', quaternary: true, type: 'warning' }, () => '停止'), default: () => `停止容器 ${r.name}？` }) : null,
    r.state === 'running' || r.state === 'paused' ? h(NPopconfirm, { onPositiveClick: () => act(r, 'restart') }, { trigger: () => h(NButton, { size: 'tiny', quaternary: true }, () => '重启'), default: () => `重启容器 ${r.name}？` }) : null,
    r.state === 'running' ? h(NButton, { size: 'tiny', quaternary: true, onClick: () => act(r, 'pause') }, () => '暂停') : null,
    r.state === 'paused' ? h(NButton, { size: 'tiny', quaternary: true, onClick: () => act(r, 'unpause') }, () => '恢复') : null,
    h(NButton, { size: 'tiny', quaternary: true, onClick: () => openLogs(r) }, () => '日志'),
  ]) },
]
</script>

<style scoped>
.logs { max-height: 64vh; min-height: 200px; font-size: 12px; line-height: 1.5; }
</style>
