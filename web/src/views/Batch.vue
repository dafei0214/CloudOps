<template>
  <div class="page">
    <n-grid :cols="3" :x-gap="12" responsive="screen" item-responsive>
      <n-gi span="3 m:1">
        <n-card size="small" :title="`选择服务器（已选 ${ids.length}）`">
          <n-input v-model:value="filter" size="small" clearable placeholder="按名称 / IP 过滤" style="margin-bottom:8px" />
          <div class="srv-list">
            <n-checkbox-group v-model:value="ids">
              <div v-for="s in shown" :key="s.id" style="padding:3px 0">
                <n-checkbox :value="s.id" :disabled="!s.live.online"><span :class="{ muted: !s.live.online }">{{ s.name }}</span> <span class="muted">{{ s.os_type }}{{ s.live.online ? '' : ' · 离线' }}</span></n-checkbox>
              </div>
            </n-checkbox-group>
          </div>
          <div class="toolbar" style="margin-top:8px;flex-wrap:wrap">
            <n-button size="tiny" @click="pick('linux')">全选 Linux</n-button><n-button size="tiny" @click="pick('windows')">全选 Windows</n-button>
            <n-select v-if="groups.length" size="tiny" style="width:120px" placeholder="按分组" :options="groups" :value="null" @update:value="pickGroup" />
            <n-button size="tiny" @click="ids = []">清空</n-button>
          </div>
        </n-card>
      </n-gi>
      <n-gi span="3 m:2">
        <n-card size="small">
          <n-tabs v-model:value="tab" type="line" size="small">
            <n-tab-pane name="cmd" tab="命令">
              <n-input v-model:value="cmd" type="textarea" :rows="6" class="mono" placeholder="Linux 用 sh 执行，Windows 用 PowerShell 执行。例如：df -h / uptime" />
              <div class="toolbar" style="margin-top:8px"><span class="muted">超时</span><n-input-number v-model:value="timeout" :min="5" :max="3600" size="small" style="width:110px" /><span class="muted">秒</span><div class="grow" />
                <n-button size="small" :disabled="!cmd" @click="saveAsScript">存为脚本</n-button>
                <n-button type="primary" :loading="running" :disabled="!ids.length || !cmd" @click="runCmd">在 {{ ids.length }} 台上执行</n-button></div>
            </n-tab-pane>
            <n-tab-pane name="script" tab="脚本库">
              <div class="toolbar"><n-input v-model:value="sfilter" size="small" clearable placeholder="搜索脚本" style="width:200px" /><div class="grow" /><n-button size="small" type="primary" @click="editScript({})">新建脚本</n-button></div>
              <n-data-table :columns="scriptCols" :data="scriptsShown" size="small" :max-height="260" :row-props="(r: any) => ({ style: 'cursor:pointer', onClick: () => selectScript(r) })" :row-class-name="(r: any) => r.id === cur?.id ? 'row-sel' : ''" />
              <div v-if="cur" class="script-run">
                <div class="toolbar"><b>{{ cur.name }}</b><n-tag size="small" :bordered="false">{{ cur.os }}</n-tag><span class="muted">{{ cur.description }}</span></div>
                <pre class="out mono" style="max-height:160px">{{ cur.content }}</pre>
                <n-form v-if="curParams.length" inline label-placement="left" size="small" style="margin-top:8px">
                  <n-form-item v-for="p in curParams" :key="p" :label="p"><n-input v-model:value="params[p]" style="width:180px" /></n-form-item>
                </n-form>
                <div class="toolbar" style="margin-top:8px"><span class="muted">参数原样替换到脚本中；仅在 {{ cur.os }} 服务器上执行</span><div class="grow" />
                  <n-button type="primary" :loading="running" :disabled="!ids.length" @click="runScript">在 {{ ids.length }} 台上执行</n-button></div>
              </div>
            </n-tab-pane>
            <n-tab-pane name="file" tab="文件分发">
              <n-form label-placement="left" label-width="90" size="small">
                <n-form-item label="文件">
                  <input ref="fileEl" type="file" style="display:none" @change="onFile" />
                  <n-button size="small" @click="fileEl?.click()">选择文件</n-button>
                  <span style="margin-left:10px">{{ file ? `${file.name}（${fmtBytes(file.size)}）` : '' }}</span>
                </n-form-item>
                <n-form-item label="目标路径"><n-input v-model:value="dpath" class="mono" placeholder="/opt/app/app.jar 或 C:\app\app.exe（完整文件路径）" /></n-form-item>
                <n-form-item label="覆盖"><n-switch v-model:value="overwrite" /><span class="muted" style="margin-left:8px">目标已存在时覆盖（写入临时文件后原子替换）</span></n-form-item>
                <n-form-item label="分发后执行"><n-input v-model:value="after" class="mono" placeholder="可选，如：chmod +x /opt/app/run.sh && systemctl restart app" /></n-form-item>
              </n-form>
              <div class="toolbar"><n-progress v-if="pct > 0 && pct < 100" type="line" :percentage="pct" style="width:240px" /><span v-if="pct === 100 && running" class="muted">上传完成，正在分发到各服务器…</span><div class="grow" />
                <n-button type="primary" :loading="running" :disabled="!ids.length || !file || !dpath" @click="runDist">分发到 {{ ids.length }} 台</n-button></div>
            </n-tab-pane>
            <n-tab-pane name="history" tab="执行历史">
              <div class="toolbar"><n-radio-group v-model:value="hkind" size="small" @update:value="loadHist(1)"><n-radio-button value="">全部</n-radio-button><n-radio-button value="command">命令</n-radio-button><n-radio-button value="script">脚本</n-radio-button><n-radio-button value="file">文件分发</n-radio-button></n-radio-group></div>
              <n-data-table remote :columns="histCols" :data="hist" size="small" :pagination="hpage" @update:page="loadHist" />
            </n-tab-pane>
          </n-tabs>
        </n-card>
        <template v-if="results.length">
          <div class="toolbar" style="margin-top:10px"><b>执行结果</b><span class="muted">{{ resTitle }}</span><n-tag size="small" type="success" :bordered="false">成功 {{ results.length - failedN }}</n-tag><n-tag v-if="failedN" size="small" type="error" :bordered="false">失败 {{ failedN }}</n-tag><div class="grow" />
            <n-checkbox v-model:checked="onlyFailed">只看失败</n-checkbox></div>
          <n-card v-for="r in resultsShown" :key="r.server_id" size="small" style="margin-top:8px">
            <template #header><b>{{ r.server_name || sname(r.server_id) }}</b> <n-tag size="small" :type="!r.error && r.exit_code === 0 ? 'success' : 'error'" :bordered="false">exit {{ r.exit_code }}</n-tag> <span class="muted" style="font-size:12px">{{ (r.ms / 1000).toFixed(1) }}s</span></template>
            <pre class="out mono">{{ r.output }}{{ r.error ? '\n[error] ' + r.error : '' }}</pre>
          </n-card>
        </template>
      </n-gi>
    </n-grid>

    <n-modal v-model:show="sdlg" preset="card" title="脚本" style="width:680px">
      <n-form label-placement="left" label-width="80">
        <n-form-item label="名称"><n-input v-model:value="sc.name" /></n-form-item>
        <n-form-item label="分类"><n-auto-complete v-model:value="sc.category" :options="cats" placeholder="如：排查、维护、部署" /></n-form-item>
        <n-form-item label="系统"><n-radio-group v-model:value="sc.os"><n-radio-button value="linux">Linux（sh）</n-radio-button><n-radio-button value="windows">Windows（PowerShell）</n-radio-button></n-radio-group></n-form-item>
        <n-form-item label="说明"><n-input v-model:value="sc.description" /></n-form-item>
        <n-form-item label="内容"><n-input v-model:value="sc.content" type="textarea" :rows="10" class="mono" :placeholder="paramHint" /></n-form-item>
        <n-form-item label="超时"><n-input-number v-model:value="sc.timeout" :min="5" :max="3600" style="width:140px" /><span class="muted" style="margin-left:8px">秒</span></n-form-item>
      </n-form>
      <template #footer><div style="text-align:right"><n-button type="primary" @click="saveScript">保存</n-button></div></template>
    </n-modal>
    <n-modal v-model:show="rdlg" preset="card" :title="rec?.title" style="width:860px">
      <div v-if="rec" class="toolbar"><span class="muted">{{ rec.username }} · {{ fmtTime(rec.created_at) }} · 耗时 {{ (rec.duration_ms / 1000).toFixed(1) }}s</span></div>
      <pre v-if="rec?.command" class="out mono" style="max-height:120px">{{ rec.command }}</pre>
      <n-card v-for="r in recResults" :key="r.server_id" size="small" style="margin-top:8px">
        <template #header><b>{{ r.server_name || sname(r.server_id) }}</b> <n-tag size="small" :type="!r.error && r.exit_code === 0 ? 'success' : 'error'" :bordered="false">exit {{ r.exit_code }}</n-tag></template>
        <pre class="out mono">{{ r.output }}{{ r.error ? '\n[error] ' + r.error : '' }}</pre>
      </n-card>
    </n-modal>
  </div>
</template>
<script setup lang="ts">
import { computed, h, onMounted, reactive, ref } from 'vue'
import { NGrid, NGi, NCard, NCheckboxGroup, NCheckbox, NInput, NInputNumber, NButton, NTag, NTabs, NTabPane, NDataTable, NForm, NFormItem, NSwitch, NProgress, NRadioGroup, NRadioButton, NModal, NSelect, NAutoComplete, NSpace, NPopconfirm, useMessage, useDialog } from 'naive-ui'
import { get, post, put, del, fmtBytes, fmtTime } from '../api/http'
import { uploadTo } from '../api/ops'
const msg = useMessage(), dialog = useDialog()
const servers = ref<any[]>([]), groupList = ref<any[]>([]), ids = ref<number[]>([]), filter = ref(''), tab = ref('cmd')
const cmd = ref(''), timeout = ref(60), running = ref(false), results = ref<any[]>([]), resTitle = ref(''), onlyFailed = ref(false)
const scripts = ref<any[]>([]), sfilter = ref(''), cur = ref<any>(null), params = reactive<Record<string, string>>({}), sdlg = ref(false), sc = ref<any>({})
const fileEl = ref<HTMLInputElement>(), file = ref<File | null>(null), dpath = ref(''), overwrite = ref(true), after = ref(''), pct = ref(0)
const hist = ref<any[]>([]), hkind = ref(''), hpage = reactive({ page: 1, pageSize: 20, itemCount: 0 }), rdlg = ref(false), rec = ref<any>(null)
const paramHint = '用 {{参数名}} 声明参数，执行时填写，例如：\ndu -sh {{dir}}/*'
const shown = computed(() => servers.value.filter(s => !filter.value || (s.name + s.public_ip + s.private_ip).toLowerCase().includes(filter.value.toLowerCase())))
const groups = computed(() => groupList.value.map(g => ({ label: g.name, value: g.id })))
const sname = (id: number) => servers.value.find(s => s.id === id)?.name || '#' + id
const failedN = computed(() => results.value.filter(r => r.error || r.exit_code !== 0).length)
const resultsShown = computed(() => onlyFailed.value ? results.value.filter(r => r.error || r.exit_code !== 0) : results.value)
const scriptsShown = computed(() => scripts.value.filter(s => !sfilter.value || (s.name + s.category + s.description).includes(sfilter.value)))
const curParams = computed(() => (cur.value?.params || '').split(',').filter(Boolean))
const cats = computed(() => [...new Set(scripts.value.map(s => s.category).filter(Boolean))].map(c => ({ label: c, value: c })))
const recResults = computed(() => { try { return JSON.parse(rec.value?.results || '[]') } catch { return [] } })
function pick(os: string) { ids.value = servers.value.filter(s => s.live.online && s.os_type === os).map(s => s.id) }
function pickGroup(g: number) { ids.value = servers.value.filter(s => s.live.online && s.group_id === g).map(s => s.id) }
async function loadScripts() { scripts.value = await get('/api/scripts') }
onMounted(async () => {
  const [s, g] = await Promise.all([get('/api/servers'), get('/api/groups')]); servers.value = s; groupList.value = g
  loadScripts(); loadHist(1)
})
function confirm(text: string, fn: () => Promise<void>) {
  dialog.warning({ title: '确认执行', content: text + '，操作会记录审计。', positiveText: '执行', negativeText: '取消', onPositiveClick: async () => { running.value = true; try { await fn() } catch (e: any) { msg.error(e.message) } running.value = false; loadHist(1) } })
}
function runCmd() { confirm(`将在 ${ids.value.length} 台服务器上执行该命令`, async () => { results.value = await post(`/api/servers/${ids.value[0]}/exec`, { command: cmd.value, timeout: timeout.value, server_ids: ids.value }); resTitle.value = cmd.value.split('\n')[0] }) }
function selectScript(r: any) { cur.value = r; for (const k of Object.keys(params)) delete params[k] }
function runScript() {
  confirm(`将在 ${ids.value.length} 台服务器上执行脚本「${cur.value.name}」`, async () => { const r = await post(`/api/scripts/${cur.value.id}/run`, { server_ids: ids.value, params }); results.value = r.results; resTitle.value = cur.value.name })
}
function editScript(r: any) { sc.value = { os: 'linux', timeout: 60, ...r }; sdlg.value = true }
function saveAsScript() { editScript({ content: cmd.value, timeout: timeout.value }) }
async function saveScript() {
  try { const r = sc.value.id ? await put('/api/scripts/' + sc.value.id, sc.value) : await post('/api/scripts', sc.value); sdlg.value = false; await loadScripts(); cur.value = scripts.value.find(s => s.id === r.id); tab.value = 'script' } catch (e: any) { msg.error(e.message) }
}
function onFile(e: Event) { file.value = (e.target as HTMLInputElement).files?.[0] || null; if (file.value && dpath.value && /[\\/]$/.test(dpath.value)) dpath.value += file.value.name }
function runDist() {
  confirm(`将把 ${file.value!.name} 分发到 ${ids.value.length} 台服务器的 ${dpath.value}${after.value ? '，并执行分发后命令' : ''}`, async () => {
    pct.value = 0
    const q = new URLSearchParams({ server_ids: ids.value.join(','), path: dpath.value, name: file.value!.name, overwrite: overwrite.value ? '1' : '0', after: after.value })
    try { const r = await uploadTo('/api/distribute?' + q, file.value!, p => (pct.value = p)); results.value = r.results; resTitle.value = `${file.value!.name} → ${dpath.value}` } finally { pct.value = 0 }
  })
}
async function loadHist(p: number) {
  hpage.page = p
  const r = await get(`/api/exec-records?page=${p}&size=${hpage.pageSize}${hkind.value ? '&kind=' + hkind.value : ''}`); hist.value = r.items; hpage.itemCount = r.total
}
async function openRec(r: any) { rec.value = await get('/api/exec-records/' + r.id); rdlg.value = true }
const kindName: any = { command: '命令', script: '脚本', file: '文件分发' }
const scriptCols = [
  { title: '名称', key: 'name' }, { title: '分类', key: 'category', width: 80 }, { title: '系统', key: 'os', width: 80 },
  { title: '参数', key: 'params', width: 110, render: (r: any) => r.params || '-' },
  { title: '', key: 'a', width: 110, render: (r: any) => h(NSpace, { size: 4 }, () => [h(NButton, { size: 'tiny', quaternary: true, onClick: (e: Event) => { e.stopPropagation(); editScript(r) } }, () => '编辑'),
    h(NPopconfirm, { onPositiveClick: async () => { await del('/api/scripts/' + r.id); if (cur.value?.id === r.id) cur.value = null; loadScripts() } }, { trigger: () => h(NButton, { size: 'tiny', quaternary: true, type: 'error', onClick: (e: Event) => e.stopPropagation() }, () => '删除'), default: () => '确认删除该脚本？' })]) },
]
const histCols = [
  { title: '时间', key: 't', width: 160, render: (r: any) => fmtTime(r.created_at) }, { title: '类型', key: 'k', width: 80, render: (r: any) => kindName[r.kind] },
  { title: '内容', key: 'title', ellipsis: { tooltip: true as const } }, { title: '执行人', key: 'username', width: 90 },
  { title: '结果', key: 'r', width: 130, render: (r: any) => h(NTag, { size: 'small', bordered: false, type: r.failed ? 'error' : 'success' }, () => r.failed ? `${r.failed}/${r.total} 失败` : `${r.total} 台成功`) },
  { title: '', key: 'a', width: 60, render: (r: any) => h(NButton, { size: 'tiny', quaternary: true, onClick: () => openRec(r) }, () => '详情') },
]
</script>
<style scoped>
.srv-list { max-height: 520px; overflow: auto }
.script-run { margin-top: 12px; border-top: 1px solid var(--n-border-color, rgba(128,128,128,.2)); padding-top: 10px }
:deep(.row-sel td) { background: rgba(24, 160, 88, .12) !important }
</style>
