<template>
  <div class="page">
    <n-tabs type="line" animated>
      <n-tab-pane name="events" tab="告警事件">
        <div class="toolbar"><n-radio-group v-model:value="st" size="small" @update:value="loadEvents"><n-radio-button value="">全部</n-radio-button><n-radio-button value="firing">告警中</n-radio-button><n-radio-button value="unacked">未认领</n-radio-button><n-radio-button value="resolved">已恢复</n-radio-button></n-radio-group></div>
        <n-data-table :columns="evCols" :data="events" size="small" :pagination="{ pageSize: 30 }" />
      </n-tab-pane>
      <n-tab-pane name="rules" tab="告警规则">
        <div class="toolbar"><div class="grow" /><n-button v-if="auth.isAdmin" type="primary" size="small" @click="editRule({})">新建规则</n-button></div>
        <n-data-table :columns="ruleCols" :data="rules" size="small" />
      </n-tab-pane>
      <n-tab-pane name="silences" tab="静默窗口">
        <div class="toolbar"><span class="muted">维护窗口内的告警照常记录，但不发送通知（含恢复通知）。适用于发版、重启、机房维护。</span><div class="grow" /><n-button v-if="auth.isAdmin" type="primary" size="small" @click="editSil({})">新建静默</n-button></div>
        <n-data-table :columns="silCols" :data="silences" size="small" />
      </n-tab-pane>
      <n-tab-pane v-if="auth.isAdmin" name="channels" tab="通知渠道">
        <div class="toolbar"><div class="grow" /><n-button type="primary" size="small" @click="editCh({})">添加渠道</n-button></div>
        <n-data-table :columns="chCols" :data="channels" size="small" />
      </n-tab-pane>
    </n-tabs>

    <n-modal v-model:show="ruleDlg" preset="card" title="告警规则" style="width:560px">
      <n-form label-placement="left" label-width="90">
        <n-form-item label="名称"><n-input v-model:value="rule.name" /></n-form-item>
        <n-form-item label="指标"><n-select v-model:value="rule.metric" :options="metricOpts" /></n-form-item>
        <n-form-item v-if="watchMetric" :label="rule.metric === 'process' ? '进程' : '端口'">
          <n-input v-model:value="rule.target" :placeholder="rule.metric === 'process' ? 'nginx, mysqld, java -jar app.jar（多个用逗号分隔）' : '80, 443, 3306（多个用逗号分隔）'" />
        </n-form-item>
        <n-alert v-if="watchMetric" type="info" :bordered="false" style="margin-bottom:16px">{{ rule.metric === 'process' ? '按进程名精确匹配（不区分大小写，可省略 .exe）；含空格或路径时按命令行包含匹配。任一进程数为 0 即告警。' : '任一端口在本机没有 TCP 监听即告警。' }}Agent 每 30 秒检查一次，需 Agent v0.4 及以上。</n-alert>
        <n-form-item v-if="!watchMetric" label="条件"><n-select v-model:value="rule.op" :options="[{label:'大于',value:'>'},{label:'小于',value:'<'}]" style="width:100px" /><n-input-number v-model:value="rule.threshold" style="margin-left:8px;width:140px" /><span class="muted" style="margin-left:8px">{{ unit }}</span></n-form-item>
        <n-form-item label="持续"><n-input-number v-model:value="rule.duration" :min="0" style="width:140px" /><span class="muted" style="margin-left:8px">秒后触发</span></n-form-item>
        <n-form-item label="范围"><n-select v-model:value="ruleServers" :options="serverOpts" multiple clearable placeholder="全部服务器" /></n-form-item>
        <n-form-item label="通知"><n-select v-model:value="ruleChannels" :options="chOpts" multiple clearable placeholder="全部启用的渠道" /></n-form-item>
        <n-form-item label="启用"><n-switch v-model:value="rule.enabled" /></n-form-item>
      </n-form>
      <template #footer><div style="text-align:right"><n-button type="primary" @click="saveRule">保存</n-button></div></template>
    </n-modal>
    <n-modal v-model:show="silDlg" preset="card" title="新建静默窗口" style="width:560px">
      <n-form label-placement="left" label-width="90">
        <n-form-item label="原因"><n-input v-model:value="sil.reason" placeholder="如：v2.3 发版、数据库迁移" /></n-form-item>
        <n-form-item label="服务器"><n-select v-model:value="silServers" :options="serverOpts" multiple clearable filterable placeholder="全部服务器" /></n-form-item>
        <n-form-item label="规则"><n-select v-model:value="silRules" :options="ruleOpts" multiple clearable placeholder="全部规则" /></n-form-item>
        <n-form-item label="时长">
          <n-space vertical style="width:100%">
            <n-radio-group v-model:value="silPreset" size="small"><n-radio-button v-for="p in presets" :key="p.v" :value="p.v">{{ p.l }}</n-radio-button></n-radio-group>
            <n-date-picker v-if="silPreset === 0" v-model:value="silRange" type="datetimerange" style="width:100%" />
          </n-space>
        </n-form-item>
      </n-form>
      <template #footer><div style="text-align:right"><n-button type="primary" @click="saveSil">开始静默</n-button></div></template>
    </n-modal>
    <n-modal v-model:show="chDlg" preset="card" title="通知渠道" style="width:560px">
      <n-form label-placement="left" label-width="90">
        <n-form-item label="名称"><n-input v-model:value="ch.name" /></n-form-item>
        <n-form-item label="类型"><n-select v-model:value="ch.type" :options="[{label:'企业微信机器人',value:'wecom'},{label:'钉钉机器人',value:'dingtalk'},{label:'飞书机器人',value:'feishu'},{label:'通用 Webhook',value:'webhook'}]" /></n-form-item>
        <n-form-item label="Webhook"><n-input v-model:value="ch.url" placeholder="https://qyapi.weixin.qq.com/cgi-bin/webhook/send?key=..." /></n-form-item>
        <n-form-item label="启用"><n-switch v-model:value="ch.enabled" /></n-form-item>
      </n-form>
      <n-alert type="info" :bordered="false">钉钉机器人若开启「自定义关键词」，请同时添加「告警」「恢复」「CloudOps」三个关键词（告警、恢复和测试消息各含其中之一）。</n-alert>
      <template #footer><div style="text-align:right"><n-button type="primary" @click="saveCh">保存</n-button></div></template>
    </n-modal>
  </div>
</template>
<script setup lang="ts">
import { computed, h, onMounted, ref } from 'vue'
import { NTabs, NTabPane, NDataTable, NButton, NModal, NForm, NFormItem, NInput, NInputNumber, NSelect, NSwitch, NTag, NSpace, NRadioGroup, NRadioButton, NAlert, NPopconfirm, NDatePicker, useMessage, useDialog } from 'naive-ui'
import { get, post, put, del, fmtTime } from '../api/http'
import { useAuth } from '../store'
const auth = useAuth(), msg = useMessage(), dialog = useDialog()
const events = ref<any[]>([]), rules = ref<any[]>([]), channels = ref<any[]>([]), servers = ref<any[]>([]), st = ref('')
const ruleDlg = ref(false), rule = ref<any>({}), ruleServers = ref<number[]>([]), ruleChannels = ref<number[]>([])
const chDlg = ref(false), ch = ref<any>({})
const silences = ref<any[]>([]), silDlg = ref(false), sil = ref<any>({}), silServers = ref<number[]>([]), silRules = ref<number[]>([]), silPreset = ref(7200), silRange = ref<[number, number] | null>(null)
const presets = [{ l: '30 分钟', v: 1800 }, { l: '1 小时', v: 3600 }, { l: '2 小时', v: 7200 }, { l: '4 小时', v: 14400 }, { l: '今晚到明早 8 点', v: -1 }, { l: '自定义', v: 0 }]
const watchMetric = computed(() => rule.value.metric === 'process' || rule.value.metric === 'port')
const ruleOpts = computed(() => rules.value.map(r => ({ label: r.name, value: r.id })))
const nameOf = (list: any[], csv: string, all: string) => csv ? ids(csv).map(i => list.find(x => x.id === i)?.name || '#' + i).join('、') : all
const metricOpts = [{ label: 'CPU 使用率', value: 'cpu' }, { label: '内存使用率', value: 'mem' }, { label: '磁盘使用率（最高分区）', value: 'disk' }, { label: '1 分钟负载', value: 'load1' }, { label: '离线时长', value: 'offline' }, { label: '距到期天数', value: 'expire_days' }, { label: '进程未运行', value: 'process' }, { label: '端口未监听', value: 'port' }]
const mname = (m: string) => metricOpts.find(x => x.value === m)?.label || m
const unit = computed(() => ({ cpu: '%', mem: '%', disk: '%', offline: '分钟', expire_days: '天', load1: '' } as any)[rule.value.metric] ?? '')
const serverOpts = computed(() => servers.value.map(s => ({ label: s.name, value: s.id })))
const chOpts = computed(() => channels.value.map(c => ({ label: c.name, value: c.id })))
const ids = (s: string) => (s || '').split(',').filter(Boolean).map(Number)
async function loadEvents() { events.value = await get('/api/alert-events' + (st.value ? '?status=' + st.value : '')) }
async function load() {
  const p: Promise<any>[] = [get('/api/alert-rules'), get('/api/servers')]
  if (auth.isAdmin) p.push(get('/api/notify-channels'))
  const [r, s, c] = await Promise.all(p); rules.value = r; servers.value = s; channels.value = c || []
  loadEvents(); loadSil()
}
onMounted(load)
function editRule(r: any) { rule.value = { metric: 'cpu', op: '>', threshold: 90, duration: 300, enabled: true, target: '', ...r }; ruleServers.value = ids(r.server_ids); ruleChannels.value = ids(r.channel_ids); ruleDlg.value = true }
async function saveRule() {
  const b = { ...rule.value, server_ids: ruleServers.value.join(','), channel_ids: ruleChannels.value.join(',') }
  try { b.id ? await put('/api/alert-rules/' + b.id, b) : await post('/api/alert-rules', b); ruleDlg.value = false; load() } catch (e: any) { msg.error(e.message) }
}
async function loadSil() { silences.value = await get('/api/alert-silences') }
function editSil(x: any) { sil.value = { reason: x.reason || '' }; silServers.value = x.servers || []; silRules.value = x.rules || []; silPreset.value = 7200; silRange.value = null; silDlg.value = true }
async function saveSil() {
  const now = Date.now(); let start = now, end = now + silPreset.value * 1000
  if (silPreset.value === -1) { const d = new Date(); d.setDate(d.getDate() + (d.getHours() >= 8 ? 1 : 0)); d.setHours(8, 0, 0, 0); end = d.getTime() }
  if (silPreset.value === 0) { if (!silRange.value) return msg.warning('请选择时间范围'); [start, end] = silRange.value }
  try {
    await post('/api/alert-silences', { reason: sil.value.reason, server_ids: silServers.value.join(','), rule_ids: silRules.value.join(','), starts_at: new Date(start).toISOString(), ends_at: new Date(end).toISOString() })
    silDlg.value = false; msg.success('已开始静默'); loadSil()
  } catch (e: any) { msg.error(e.message) }
}
function ack(r: any) {
  let note = ''
  dialog.create({ title: '认领告警', content: () => h(NInput, { placeholder: '处理说明（可选）', onUpdateValue: (v: string) => (note = v) }), positiveText: '认领', negativeText: '取消',
    onPositiveClick: async () => { try { await post(`/api/alert-events/${r.id}/ack`, { note }); loadEvents() } catch (e: any) { msg.error(e.message) } } })
}
const silState = (r: any) => { const n = Date.now(), s = Date.parse(r.starts_at), e = Date.parse(r.ends_at); return e <= n ? 'ended' : s > n ? 'pending' : 'active' }
const silCols = [
  { title: '状态', key: 's', width: 80, render: (r: any) => { const st = silState(r); return h(NTag, { size: 'small', bordered: false, type: st === 'active' ? 'warning' : st === 'pending' ? 'info' : 'default' }, () => ({ active: '生效中', pending: '未开始', ended: '已结束' } as any)[st]) } },
  { title: '原因', key: 'reason' }, { title: '服务器', key: 'sv', render: (r: any) => nameOf(servers.value, r.server_ids, '全部') },
  { title: '规则', key: 'ru', render: (r: any) => nameOf(rules.value, r.rule_ids, '全部') },
  { title: '时间', key: 't', width: 330, render: (r: any) => `${fmtTime(r.starts_at)} → ${fmtTime(r.ends_at)}` }, { title: '创建人', key: 'created_by', width: 90 },
  { title: '操作', key: 'a', width: 90, render: (r: any) => auth.isAdmin && silState(r) !== 'ended' ? h(NButton, { size: 'tiny', quaternary: true, type: 'warning', onClick: async () => { await post(`/api/alert-silences/${r.id}/end`); loadSil() } }, () => '提前结束') : null },
]
function editCh(c: any) { ch.value = { type: 'wecom', enabled: true, ...c }; chDlg.value = true }
async function saveCh() { try { ch.value.id ? await put('/api/notify-channels/' + ch.value.id, ch.value) : await post('/api/notify-channels', ch.value); chDlg.value = false; load() } catch (e: any) { msg.error(e.message) } }
async function testCh(c: any) { try { await post(`/api/notify-channels/${c.id}/test`); msg.success('已发送测试消息') } catch (e: any) { msg.error(e.message) } }
const evCols = [
  { title: '状态', key: 's', width: 130, render: (r: any) => h(NSpace, { size: 4 }, () => [h(NTag, { size: 'small', bordered: false, type: r.status === 'firing' ? 'error' : 'success' }, () => r.status === 'firing' ? '告警中' : '已恢复'),
    r.silenced ? h(NTag, { size: 'small', bordered: false }, () => '静默') : null]) },
  { title: '服务器', key: 'server_name', width: 160 }, { title: '规则', key: 'rule_name', width: 140 }, { title: '内容', key: 'message' },
  { title: '触发时间', key: 't', width: 170, render: (r: any) => fmtTime(r.created_at) }, { title: '恢复时间', key: 'rt', width: 170, render: (r: any) => fmtTime(r.resolved_at) },
  { title: '认领', key: 'ack', width: 190, render: (r: any) => r.ack_by ? h('span', { title: r.ack_note }, `${r.ack_by} · ${fmtTime(r.ack_at).slice(5, 16)}${r.ack_note ? ' · ' + r.ack_note : ''}`)
    : r.status === 'firing' && auth.canOperate ? h(NSpace, { size: 4 }, () => [h(NButton, { size: 'tiny', secondary: true, type: 'primary', onClick: () => ack(r) }, () => '认领'),
      auth.isAdmin && r.rule_id ? h(NButton, { size: 'tiny', quaternary: true, onClick: () => editSil({ reason: '处理中：' + r.rule_name, servers: [r.server_id], rules: [r.rule_id] }) }, () => '静默') : null]) : null },
]
const ruleCols = [
  { title: '启用', key: 'e', width: 70, render: (r: any) => h(NTag, { size: 'small', bordered: false, type: r.enabled ? 'success' : 'default' }, () => r.enabled ? '启用' : '停用') },
  { title: '名称', key: 'name' }, { title: '条件', key: 'c', render: (r: any) => (r.metric === 'process' || r.metric === 'port') ? `${mname(r.metric)}：${r.target}${r.duration ? `，持续 ${r.duration}s` : ''}` : `${mname(r.metric)} ${r.op} ${r.threshold}${r.duration ? `，持续 ${r.duration}s` : ''}` },
  { title: '范围', key: 'sc', render: (r: any) => r.server_ids ? `${ids(r.server_ids).length} 台` : '全部' },
  { title: '操作', key: 'a', width: 140, render: (r: any) => auth.isAdmin ? h(NSpace, { size: 4 }, () => [h(NButton, { size: 'tiny', quaternary: true, onClick: () => editRule(r) }, () => '编辑'),
    h(NPopconfirm, { onPositiveClick: async () => { await del('/api/alert-rules/' + r.id); load() } }, { trigger: () => h(NButton, { size: 'tiny', quaternary: true, type: 'error' }, () => '删除'), default: () => '确认删除？' })]) : null },
]
const chCols = [
  { title: '名称', key: 'name' }, { title: '类型', key: 'type', width: 100 }, { title: 'Webhook', key: 'url', ellipsis: { tooltip: true as const } },
  { title: '启用', key: 'e', width: 70, render: (r: any) => r.enabled ? '是' : '否' },
  { title: '操作', key: 'a', width: 180, render: (r: any) => h(NSpace, { size: 4 }, () => [h(NButton, { size: 'tiny', secondary: true, onClick: () => testCh(r) }, () => '测试'), h(NButton, { size: 'tiny', quaternary: true, onClick: () => editCh(r) }, () => '编辑'),
    h(NPopconfirm, { onPositiveClick: async () => { await del('/api/notify-channels/' + r.id); load() } }, { trigger: () => h(NButton, { size: 'tiny', quaternary: true, type: 'error' }, () => '删除'), default: () => '确认删除？' })]) },
]
</script>
