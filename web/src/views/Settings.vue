<template>
  <div class="page" style="max-width:880px">
    <n-card size="small" title="基本设置" class="sec">
      <n-form label-placement="left" label-width="120">
        <n-form-item label="平台名称"><n-input v-model:value="f.site_name" maxlength="32" show-count style="width:320px" /></n-form-item>
        <n-form-item label="时区">
          <n-select v-model:value="f.timezone" :options="tzOpts" filterable tag style="width:360px" />
          <span class="muted" style="margin-left:8px">计划任务按此时区执行，页面上的执行时间也按此时区显示</span>
        </n-form-item>
        <n-form-item label="登录会话时长"><n-input-number v-model:value="sessionMin" :min="15" :max="10080" clearable :placeholder="String(defaultSession)" style="width:160px" />
          <span class="muted" style="margin-left:8px">分钟；留空使用部署配置（{{ defaultSession }} 分钟），对新登录生效</span></n-form-item>
      </n-form>
    </n-card>
    <n-card size="small" title="文件与备份" class="sec">
      <n-form label-placement="left" label-width="120">
        <n-form-item label="上传大小上限"><n-input-number v-model:value="uploadMax" :min="1" :max="102400" style="width:160px" /><span class="muted" style="margin-left:8px">MB / 文件（文件管理上传）</span></n-form-item>
        <n-form-item label="默认备份目录"><n-input-group><n-input-group-label>Linux</n-input-group-label><n-input v-model:value="f.backup_dir_linux" class="mono" style="width:260px" /></n-input-group></n-form-item>
        <n-form-item label=" "><n-input-group><n-input-group-label>Windows</n-input-group-label><n-input v-model:value="f.backup_dir_windows" class="mono" style="width:240px" /></n-input-group></n-form-item>
      </n-form>
    </n-card>
    <n-card size="small" title="数据保留" class="sec">
      <n-form label-placement="left" label-width="120">
        <n-form-item label="审计日志"><n-input-number v-model:value="auditKeep" :min="0" :max="3650" style="width:160px" /><span class="muted" style="margin-left:8px">天（操作日志、命令记录、执行历史）；0 表示永久保留</span></n-form-item>
        <n-form-item label="会话录像"><n-input-number v-model:value="recordKeep" :min="0" :max="3650" style="width:160px" /><span class="muted" style="margin-left:8px">天（SSH / RDP 录像文件）；0 表示永久保留</span></n-form-item>
      </n-form>
      <div class="muted" style="font-size:12px">每 6 小时清理一次超期数据。会话记录本身（谁在何时连接了哪台服务器）随审计日志保留；录像到期后只删除文件。等保等合规要求通常为日志保留 180 天以上。</div>
    </n-card>
    <platform-backup v-model:hour="f.self_backup_hour" :keep="Number(f.self_backup_keep) || 7" class="sec" @update:keep="(v: string) => (f.self_backup_keep = v)" />
    <n-card size="small" title="控制台访问 IP 白名单" class="sec">
      <n-alert type="info" :bordered="false" style="margin-bottom:12px">
        设置后，只有列表中的 IP 能打开控制台和调用 API（Agent 连接与安装脚本不受限制）。每行一个 IP 或网段，# 后为备注；留空表示不限制。
        你当前的 IP：<b class="mono">{{ yourIP }}</b> <n-button size="tiny" secondary style="margin-left:6px" @click="addMine">加入白名单</n-button>
      </n-alert>
      <n-input v-model:value="f.ip_allowlist" type="textarea" class="mono" :autosize="{ minRows: 4, maxRows: 12 }" placeholder="203.0.113.8      # 办公室出口&#10;10.0.0.0/8       # 内网 / VPN" />
      <div class="muted" style="font-size:12px;margin-top:8px">保存时会检查列表是否包含你当前的 IP，避免把自己锁在外面。若仍被误锁，可在平台服务器上设置环境变量 <span class="mono">CLOUDOPS_RESET_ALLOWLIST=1</span> 重启一次清空白名单。</div>
    </n-card>
    <n-card size="small" title="Agent 版本" class="sec">
      <div style="margin-bottom:8px">平台内置 Agent 版本 <b class="mono">{{ latest.version }}</b> · 服务器管理功能需 Agent {{ latest.min_ops_version }} 以上 · 可在「服务器」列表一键批量升级</div>
      <n-table size="small" :single-line="false">
        <thead><tr><th>安装包</th><th>大小</th><th>SHA-256</th></tr></thead>
        <tbody><tr v-for="b in latest.builds || []" :key="b.file"><td class="mono">{{ b.file }}</td><td>{{ fmtBytes(b.size) }}</td><td class="mono muted" style="font-size:11px">{{ b.sha256 }}</td></tr></tbody>
      </n-table>
    </n-card>
    <api-tokens all class="sec" />
    <div style="text-align:right"><n-button type="primary" :loading="saving" @click="save">保存设置</n-button></div>
  </div>
</template>

<script setup lang="ts">
import { computed, onMounted, reactive, ref } from 'vue'
import { NCard, NForm, NFormItem, NInput, NInputNumber, NInputGroup, NInputGroupLabel, NAlert, NButton, NTable, NSelect, useMessage } from 'naive-ui'
import { get, put, fmtBytes } from '../api/http'
import { useSite } from '../store'
import PlatformBackup from '../components/settings/PlatformBackup.vue'
import ApiTokens from '../components/settings/ApiTokens.vue'

const msg = useMessage(), site = useSite()
const f = reactive<any>({ site_name: '', ip_allowlist: '', backup_dir_linux: '', backup_dir_windows: '', timezone: '', self_backup_hour: '3', self_backup_keep: '7', audit_keep_days: '365', record_keep_days: '180' })
const hostTZ = ref('')
const tzOpts = computed(() => [{ label: `跟随平台服务器（${hostTZ.value}）`, value: '' },
  ...[['Asia/Shanghai', '北京时间'], ['Asia/Hong_Kong', '香港'], ['Asia/Singapore', '新加坡'], ['Asia/Tokyo', '东京'], ['Europe/London', '伦敦'],
    ['Europe/Berlin', '柏林'], ['America/New_York', '美国东部'], ['America/Chicago', '美国中部'], ['America/Los_Angeles', '美国西部'], ['UTC', '协调世界时']]
    .map(([v, n]) => ({ label: `${v}（${n}）`, value: v }))])
const auditKeep = ref<number | null>(365), recordKeep = ref<number | null>(180)
const sessionMin = ref<number | null>(null), uploadMax = ref(2048), defaultSession = ref(480), yourIP = ref(''), latest = ref<any>({}), saving = ref(false)
async function load() {
  const r = await get('/api/settings')
  Object.assign(f, r.settings)
  sessionMin.value = r.settings.session_minutes ? Number(r.settings.session_minutes) : null
  uploadMax.value = Number(r.settings.upload_max_mb) || 2048
  auditKeep.value = Number(r.settings.audit_keep_days ?? 365); recordKeep.value = Number(r.settings.record_keep_days ?? 180)
  defaultSession.value = r.default_session_minutes; yourIP.value = r.your_ip; hostTZ.value = r.host_timezone
  latest.value = await get('/api/agents/latest')
}
onMounted(() => load().catch(e => msg.error(e.message)))
function addMine() {
  if (f.ip_allowlist.split('\n').some((l: string) => l.split('#')[0].trim() === yourIP.value)) return msg.info('已在白名单中')
  f.ip_allowlist = (f.ip_allowlist.trim() ? f.ip_allowlist.trim() + '\n' : '') + yourIP.value + '    # 管理员'
}
async function save() {
  saving.value = true
  try {
    await put('/api/settings', { ...f, session_minutes: sessionMin.value ? String(sessionMin.value) : '', upload_max_mb: String(uploadMax.value), audit_keep_days: String(auditKeep.value ?? 0), record_keep_days: String(recordKeep.value ?? 0) })
    msg.success('设置已保存'); site.load()
  } catch (e: any) { msg.error(e.message) } finally { saving.value = false }
}
</script>

<style scoped>
.sec { margin-bottom: 14px; }
</style>
