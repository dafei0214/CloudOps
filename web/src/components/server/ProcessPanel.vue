<template>
  <div>
    <div class="toolbar">
      <n-input v-model:value="q" size="small" placeholder="搜索 PID / 名称 / 用户 / 命令" clearable style="width:280px" />
      <n-button size="small" :loading="loading" @click="load">刷新</n-button>
      <n-checkbox v-model:checked="auto" size="small">每 10 秒刷新</n-checkbox>
      <div class="grow" />
      <span class="muted" style="font-size:12px">共 {{ list.length }} 个进程 · CPU% 为单核百分比（与 top 一致）</span>
    </div>
    <n-data-table :columns="cols" :data="rows" :row-key="(r: any) => r.pid" size="small" :max-height="560" virtual-scroll :loading="loading && !list.length" />
  </div>
</template>

<script setup lang="ts">
import { computed, h, onUnmounted, ref } from 'vue'
import { NButton, NInput, NCheckbox, NDataTable, NPopconfirm, NSpace, useMessage } from 'naive-ui'
import { fmtBytes, fmtUnix } from '../../api/http'
import { op } from '../../api/ops'

const props = defineProps<{ serverId: number }>()
const msg = useMessage()
const list = ref<any[]>([]), loading = ref(false), q = ref(''), auto = ref(false)

async function load() {
  loading.value = true
  try { list.value = (await op(props.serverId, 'proc.list')).processes || [] } catch (e: any) { msg.error(e.message) } finally { loading.value = false }
}
load()
const timer = setInterval(() => { if (auto.value && !document.hidden && !loading.value) load() }, 10000)
onUnmounted(() => clearInterval(timer))

const rows = computed(() => {
  const k = q.value.trim().toLowerCase()
  return !k ? list.value : list.value.filter(p => [p.pid, p.name, p.user, p.cmd].join(' ').toLowerCase().includes(k))
})
async function kill(p: any, force: boolean) {
  try { await op(props.serverId, 'proc.kill', { pid: p.pid, force }); msg.success(`已向 ${p.name}（${p.pid}）发送${force ? '强制结束' : '结束'}信号`); setTimeout(load, 800) }
  catch (e: any) { msg.error(e.message) }
}
const cols = [
  { title: 'PID', key: 'pid', width: 80, sorter: (a: any, b: any) => a.pid - b.pid, render: (r: any) => h('span', { class: 'mono' }, r.pid) },
  { title: '名称', key: 'name', width: 160, ellipsis: { tooltip: true as const }, render: (r: any) => h('b', r.name) },
  { title: '用户', key: 'user', width: 110, ellipsis: { tooltip: true as const } },
  { title: 'CPU%', key: 'cpu', width: 80, sorter: (a: any, b: any) => a.cpu - b.cpu, render: (r: any) => h('span', { style: r.cpu > 50 ? 'color:#d03050;font-weight:600' : '' }, r.cpu.toFixed(1)) },
  { title: '内存%', key: 'mem', width: 80, sorter: (a: any, b: any) => a.mem - b.mem, render: (r: any) => r.mem.toFixed(1) },
  { title: '常驻内存', key: 'rss', width: 100, sorter: (a: any, b: any) => a.rss - b.rss, render: (r: any) => fmtBytes(r.rss) },
  { title: '线程', key: 'threads', width: 60 },
  { title: '启动时间', key: 'started', width: 170, render: (r: any) => h('span', { class: 'nowrap' }, fmtUnix(r.started)) },
  { title: '命令行', key: 'cmd', minWidth: 240, ellipsis: { tooltip: true as const }, render: (r: any) => h('span', { class: 'mono muted', style: 'font-size:12px' }, r.cmd || '-') },
  { title: '操作', key: 'act', width: 140, render: (r: any) => h(NSpace, { size: 2 }, () => [
    h(NPopconfirm, { onPositiveClick: () => kill(r, false) }, { trigger: () => h(NButton, { size: 'tiny', quaternary: true, type: 'warning' }, () => '结束'), default: () => `结束 ${r.name}（PID ${r.pid}）？` }),
    h(NPopconfirm, { onPositiveClick: () => kill(r, true) }, { trigger: () => h(NButton, { size: 'tiny', quaternary: true, type: 'error' }, () => '强制'), default: () => `强制结束 ${r.name}（${r.pid}）？进程无法保存数据。` }),
  ]) },
]
</script>
