<template>
  <div>
    <div class="toolbar">
      <n-input v-model:value="q" size="small" placeholder="搜索服务名 / 描述" clearable style="width:260px" />
      <n-radio-group v-model:value="st" size="small">
        <n-radio-button value="">全部</n-radio-button><n-radio-button value="on">运行中</n-radio-button>
        <n-radio-button value="off">已停止</n-radio-button><n-radio-button value="failed">失败</n-radio-button>
      </n-radio-group>
      <n-button size="small" :loading="loading" @click="load">刷新</n-button>
      <div class="grow" />
      <span class="muted" style="font-size:12px">{{ manager === 'windows' ? 'Windows 服务' : 'systemd 服务' }} · {{ list.length }} 个</span>
    </div>
    <n-alert v-if="error" type="warning" :bordered="false" style="margin-bottom:10px">{{ error }}</n-alert>
    <n-data-table :columns="cols" :data="rows" :row-key="(r: any) => r.name" size="small" :max-height="560" virtual-scroll :loading="loading && !list.length" />
  </div>
</template>

<script setup lang="ts">
import { computed, h, ref } from 'vue'
import { NButton, NInput, NRadioGroup, NRadioButton, NDataTable, NTag, NSpace, NPopconfirm, NAlert, useMessage } from 'naive-ui'
import { op } from '../../api/ops'

const props = defineProps<{ serverId: number }>()
const msg = useMessage()
const list = ref<any[]>([]), loading = ref(false), q = ref(''), st = ref(''), manager = ref(''), error = ref('')
const busy = ref<string>('')

async function load() {
  loading.value = true
  try { const r = await op(props.serverId, 'svc.list'); list.value = r.services || []; manager.value = r.manager; error.value = '' }
  catch (e: any) { error.value = e.message } finally { loading.value = false }
}
load()

const running = (s: any) => s.active === 'active' || s.active === 'running'
const rows = computed(() => list.value.filter(s => {
  if (st.value === 'on' && !running(s)) return false
  if (st.value === 'off' && (running(s) || s.active === 'failed')) return false
  if (st.value === 'failed' && s.active !== 'failed') return false
  const k = q.value.trim().toLowerCase()
  return !k || (s.name + ' ' + s.description).toLowerCase().includes(k)
}))
const actionNames: Record<string, string> = { start: '启动', stop: '停止', restart: '重启', enable: '设为开机启动', disable: '取消开机启动' }
async function act(s: any, action: string) {
  busy.value = s.name + action
  try { await op(props.serverId, 'svc.action', { name: s.name, action }); msg.success(`${s.name}：${actionNames[action]}成功`); load() }
  catch (e: any) { msg.error(e.message) } finally { busy.value = '' }
}
const autoStart = (e: string) => e === 'enabled' || e === 'auto'
const cols = [
  { title: '服务', key: 'name', width: 220, ellipsis: { tooltip: true as const }, render: (r: any) => h('b', { class: 'mono', style: 'font-size:13px' }, r.name) },
  { title: '描述', key: 'description', minWidth: 200, ellipsis: { tooltip: true as const } },
  { title: '状态', key: 'active', width: 110, render: (r: any) => h(NTag, { size: 'small', bordered: false, type: running(r) ? 'success' : r.active === 'failed' ? 'error' : 'default' },
      () => running(r) ? '运行中' : r.active === 'failed' ? '失败' : /pending|activating|deactivating/.test(r.active + r.sub) ? '切换中' : '已停止') },
  { title: '开机启动', key: 'enabled', width: 100, render: (r: any) => h('span', { class: autoStart(r.enabled) ? '' : 'muted' },
      ({ enabled: '是', auto: '自动', disabled: '否', manual: '手动', static: '静态', indirect: '间接', masked: '已屏蔽', generated: '生成' } as any)[r.enabled] || r.enabled || '-') },
  { title: '操作', key: 'act', width: 290, render: (r: any) => h(NSpace, { size: 2 }, () => [
    !running(r) ? h(NButton, { size: 'tiny', quaternary: true, type: 'primary', loading: busy.value === r.name + 'start', onClick: () => act(r, 'start') }, () => '启动') : null,
    running(r) ? h(NPopconfirm, { onPositiveClick: () => act(r, 'stop') }, { trigger: () => h(NButton, { size: 'tiny', quaternary: true, type: 'warning' }, () => '停止'), default: () => `停止 ${r.name}？依赖它的业务将中断。` }) : null,
    h(NPopconfirm, { onPositiveClick: () => act(r, 'restart') }, { trigger: () => h(NButton, { size: 'tiny', quaternary: true, loading: busy.value === r.name + 'restart' }, () => '重启'), default: () => `重启 ${r.name}？` }),
    !autoStart(r.enabled) && r.enabled !== 'static' ? h(NButton, { size: 'tiny', quaternary: true, onClick: () => act(r, 'enable') }, () => '开机启动') : null,
    autoStart(r.enabled) ? h(NButton, { size: 'tiny', quaternary: true, onClick: () => act(r, 'disable') }, () => '取消开机启动') : null,
  ]) },
]
</script>
