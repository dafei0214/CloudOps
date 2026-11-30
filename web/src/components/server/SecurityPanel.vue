<template>
  <div>
    <n-card size="small" :bordered="true" class="sec">
      <template #header>
        <n-space align="center" size="small">
          <b>防火墙</b>
          <n-tag size="small" :bordered="false" type="info">{{ backendName }}</n-tag>
          <n-tag v-if="fw.backend && fw.backend !== 'none'" size="small" :bordered="false" :type="fw.running ? 'success' : 'warning'">{{ fw.running ? '已启用' : '未启用' }}</n-tag>
          <n-tag v-if="fw.backend === 'iptables'" size="small" :bordered="false" type="warning">非持久化</n-tag>
        </n-space>
      </template>
      <template #header-extra>
        <n-space size="small">
          <n-button size="small" type="primary" :disabled="fw.backend === 'none'" @click="openRule('port')">放行端口</n-button>
          <n-button size="small" :disabled="fw.backend === 'none'" @click="openRule('ip')">IP 规则</n-button>
          <n-button size="small" :loading="fwLoading" @click="loadFw">刷新</n-button>
        </n-space>
      </template>
      <div v-if="fw.note" class="muted note">{{ fw.note }}</div>
      <div v-if="fw.profiles" class="muted note">配置文件：<span v-for="(on, n) in fw.profiles" :key="n" style="margin-right:10px">{{ n }} {{ on ? '✓ 启用' : '✗ 关闭' }}</span></div>
      <n-data-table :columns="ruleCols" :data="fw.rules || []" :row-key="(r: any) => r.id" size="small" :max-height="320" :loading="fwLoading && !fw.backend" />
    </n-card>

    <n-card size="small" class="sec">
      <template #header><b>登录日志</b> <span class="muted" style="font-size:12px;font-weight:normal;margin-left:8px">{{ isWin ? 'RDP / 网络登录（安全日志 4624 / 4625）' : 'SSH 登录（sshd）' }}</span></template>
      <template #header-extra>
        <n-space size="small" align="center">
          <n-radio-group v-model:value="days" size="small" @update:value="loadLogins"><n-radio-button :value="1">24 小时</n-radio-button><n-radio-button :value="7">7 天</n-radio-button><n-radio-button :value="30">30 天</n-radio-button></n-radio-group>
          <n-button size="small" :loading="lgLoading" @click="loadLogins">刷新</n-button>
        </n-space>
      </template>
      <n-alert v-if="lgError" type="warning" :bordered="false">{{ lgError }}</n-alert>
      <template v-else>
        <n-grid :cols="4" :x-gap="12" style="margin-bottom:12px">
          <n-gi><n-statistic label="登录成功" :value="lg.success ?? '-'" /></n-gi>
          <n-gi><n-statistic label="登录失败"><span :style="{ color: lg.failed > 20 ? '#d03050' : '' }">{{ lg.failed ?? '-' }}</span></n-statistic></n-gi>
          <n-gi><n-statistic label="来源 IP" :value="lg.unique_ips ?? '-'" /></n-gi>
          <n-gi><n-statistic label="日志来源"><span style="font-size:13px" class="mono">{{ lg.source || '-' }}</span></n-statistic></n-gi>
        </n-grid>
        <n-grid :cols="5" :x-gap="12" responsive="screen" item-responsive>
          <n-gi span="5 l:2">
            <div class="sub">失败最多的来源 IP</div>
            <n-data-table :columns="topCols" :data="lg.top_failed || []" size="small" :max-height="330" />
          </n-gi>
          <n-gi span="5 l:3">
            <div class="sub">最近登录记录</div>
            <n-data-table :columns="evCols" :data="lg.events || []" size="small" :max-height="330" virtual-scroll />
          </n-gi>
        </n-grid>
      </template>
    </n-card>

    <n-modal v-model:show="rule.show" preset="card" :title="rule.kind === 'port' ? '放行端口' : 'IP 规则'" style="width:480px">
      <n-form label-placement="left" label-width="80">
        <template v-if="rule.kind === 'port'">
          <n-form-item label="端口"><n-input v-model:value="rule.port" class="mono" placeholder="如 8080 或 8000-8100" /></n-form-item>
          <n-form-item label="协议"><n-radio-group v-model:value="rule.proto"><n-radio-button value="tcp">TCP</n-radio-button><n-radio-button value="udp">UDP</n-radio-button><n-radio-button value="tcp/udp">TCP+UDP</n-radio-button></n-radio-group></n-form-item>
          <n-form-item label="来源"><n-input v-model:value="rule.source" class="mono" placeholder="留空 = 所有来源；填 IP/网段则仅允许它访问" /></n-form-item>
        </template>
        <template v-else>
          <n-form-item label="IP / 网段"><n-input v-model:value="rule.source" class="mono" placeholder="如 203.0.113.9 或 203.0.113.0/24" /></n-form-item>
          <n-form-item label="动作"><n-radio-group v-model:value="rule.action"><n-radio-button value="deny">封禁</n-radio-button><n-radio-button value="allow">放行（白名单）</n-radio-button></n-radio-group></n-form-item>
        </template>
      </n-form>
      <div class="muted" style="font-size:12px">规则写入 {{ backendName }}{{ fw.backend === 'iptables' ? '，服务器重启后失效' : '，立即生效并持久保存' }}。平台与你当前的 IP 不会被封禁。</div>
      <template #footer><div style="text-align:right"><n-button type="primary" :loading="rule.saving" @click="saveRule">添加</n-button></div></template>
    </n-modal>
  </div>
</template>

<script setup lang="ts">
import { computed, h, reactive, ref } from 'vue'
import { NCard, NSpace, NTag, NButton, NDataTable, NAlert, NGrid, NGi, NStatistic, NRadioGroup, NRadioButton, NModal, NForm, NFormItem, NInput, NPopconfirm, useMessage } from 'naive-ui'
import { fmtUnix } from '../../api/http'
import { op } from '../../api/ops'

const props = defineProps<{ serverId: number; osType: string }>()
const msg = useMessage()
const isWin = computed(() => props.osType === 'windows')
const fw = ref<any>({}), fwLoading = ref(false)
const lg = ref<any>({}), lgLoading = ref(false), lgError = ref(''), days = ref(7)

const backendName = computed(() => ({ firewalld: 'firewalld', ufw: 'ufw', iptables: 'iptables', windows: 'Windows 防火墙', none: '未检测到防火墙' } as any)[fw.value.backend] || '检测中…')

async function loadFw() {
  fwLoading.value = true
  try { fw.value = await op(props.serverId, 'fw.status') } catch (e: any) { msg.error(e.message) } finally { fwLoading.value = false }
}
async function loadLogins() {
  lgLoading.value = true
  try { lg.value = await op(props.serverId, 'sec.logins', { days: days.value }); lgError.value = '' } catch (e: any) { lgError.value = e.message } finally { lgLoading.value = false }
}
loadFw(); loadLogins()

const rule = reactive({ show: false, kind: 'port', action: 'allow', port: '', proto: 'tcp', source: '', saving: false })
function openRule(kind: string) { Object.assign(rule, { show: true, kind, action: kind === 'port' ? 'allow' : 'deny', port: '', proto: 'tcp', source: '' }) }
async function saveRule() {
  rule.saving = true
  try {
    await op(props.serverId, 'fw.rule', { op: 'add', kind: rule.kind, action: rule.action, port: rule.port, proto: rule.proto, source: rule.source })
    msg.success('规则已添加'); rule.show = false; loadFw()
  } catch (e: any) { msg.error(e.message) } finally { rule.saving = false }
}
async function delRule(r: any) {
  try { await op(props.serverId, 'fw.rule', { op: 'delete', id: r.id }); msg.success('规则已删除'); loadFw() } catch (e: any) { msg.error(e.message) }
}
async function ban(ip: string) {
  try { await op(props.serverId, 'fw.rule', { op: 'add', kind: 'ip', action: 'deny', source: ip }); msg.success(`已封禁 ${ip}`); loadFw() } catch (e: any) { msg.error(e.message) }
}
const banned = (ip: string) => (fw.value.rules || []).some((r: any) => r.kind === 'ip' && r.action === 'deny' && r.source === ip)

const kindName: Record<string, string> = { port: '端口', ip: 'IP', service: '服务', other: '其他' }
const ruleCols = [
  { title: '类型', key: 'kind', width: 70, render: (r: any) => kindName[r.kind] || r.kind },
  { title: '动作', key: 'action', width: 70, render: (r: any) => h(NTag, { size: 'small', bordered: false, type: r.action === 'deny' ? 'error' : 'success' }, () => r.action === 'deny' ? '拒绝' : '放行') },
  { title: '端口 / 协议', key: 'port', width: 150, render: (r: any) => r.port ? h('span', { class: 'mono' }, r.port + (r.proto ? '/' + r.proto : '')) : '-' },
  { title: '来源', key: 'source', width: 170, render: (r: any) => h('span', { class: 'mono' }, (r.source || '任意') + (r.v6 ? ' (v6)' : '')) },
  { title: '规则', key: 'raw', minWidth: 260, ellipsis: { tooltip: true as const }, render: (r: any) => h('span', { class: 'mono muted', style: 'font-size:12px' }, [r.managed ? h(NTag, { size: 'tiny', bordered: false, type: 'info', style: 'margin-right:6px' }, () => 'CloudOps') : null, r.raw]) },
  { title: '操作', key: 'act', width: 80, render: (r: any) => r.deletable ? h(NPopconfirm, { onPositiveClick: () => delRule(r) }, { trigger: () => h(NButton, { size: 'tiny', quaternary: true, type: 'error' }, () => '删除'), default: () => '删除该防火墙规则？' }) : h('span', { class: 'muted', style: 'font-size:12px' }, '系统') },
]
const topCols = [
  { title: 'IP', key: 'ip', render: (r: any) => h('span', { class: 'mono' }, r.ip) },
  { title: '失败次数', key: 'count', width: 80, render: (r: any) => h('b', { style: r.count >= 10 ? 'color:#d03050' : '' }, r.count) },
  { title: '尝试用户', key: 'users', ellipsis: { tooltip: true as const }, render: (r: any) => (r.users || []).join(', ') },
  { title: '', key: 'act', width: 70, render: (r: any) => banned(r.ip) ? h('span', { class: 'muted', style: 'font-size:12px' }, '已封禁')
      : h(NPopconfirm, { onPositiveClick: () => ban(r.ip) }, { trigger: () => h(NButton, { size: 'tiny', type: 'error', secondary: true }, () => '封禁'), default: () => `在防火墙中封禁 ${r.ip}？` }) },
]
const evCols = [
  { title: '时间', key: 'time', width: 170, render: (r: any) => h('span', { class: 'nowrap' }, fmtUnix(r.time)) },
  { title: '结果', key: 'ok', width: 64, render: (r: any) => h(NTag, { size: 'tiny', bordered: false, type: r.ok ? 'success' : 'error' }, () => r.ok ? '成功' : '失败') },
  { title: '用户', key: 'user', width: 110, ellipsis: { tooltip: true as const } },
  { title: '来源', key: 'ip', width: 150, render: (r: any) => h('span', { class: 'mono' }, r.ip) },
  { title: '方式', key: 'method', render: (r: any) => ({ password: '密码', publickey: '密钥', rdp: '远程桌面', network: '网络', 'keyboard-interactive/pam': '交互式' } as any)[r.method] || r.method },
]
</script>

<style scoped>
.sec { margin-bottom: 12px; }
.note { font-size: 12px; margin-bottom: 8px; }
.sub { font-size: 13px; font-weight: 600; margin-bottom: 6px; }
</style>
