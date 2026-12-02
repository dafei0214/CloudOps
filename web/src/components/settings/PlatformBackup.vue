<template>
  <n-card title="平台备份" size="small">
    <n-alert v-if="info.driver === 'postgres'" type="info" :bordered="false">当前使用 PostgreSQL，请用 pg_dump 定期备份数据库；主密钥同样需要单独备份。</n-alert>
    <template v-else>
      <n-form label-placement="left" label-width="120">
        <n-form-item label="自动备份">
          <n-select :value="hour" :options="hourOpts" style="width:160px" @update:value="(v: string) => emit('update:hour', v)" />
          <span class="muted" style="margin-left:12px">保留</span>
          <n-input-number :value="keep" :min="1" :max="365" style="width:110px;margin:0 6px" @update:value="(v: number | null) => emit('update:keep', String(v || 7))" /><span class="muted">份（随「保存设置」生效）</span>
        </n-form-item>
      </n-form>
      <n-alert type="warning" :bordered="false" style="margin-bottom:10px">
        备份文件是数据库快照（账号、服务器、审计和<b>加密后</b>的凭据），保存在平台的 <span class="mono">{{ info.dir }}</span>。
        <b>主密钥 master.key 不在备份内</b>，必须另行离线保存，否则备份里的凭据无法解密。建议定期下载到异地。
      </n-alert>
      <div class="toolbar"><div class="grow" /><n-button size="small" type="primary" :loading="busy" @click="backupNow">立即备份</n-button></div>
      <n-data-table :columns="cols" :data="info.files || []" size="small" />
      <div class="muted" style="font-size:12px;margin-top:8px">恢复：停止平台 → 解压备份（gunzip）并替换 <span class="mono">data/cloudops.db</span>（同时删除 cloudops.db-wal / -shm）→ 确认 master.key 与备份时一致 → 启动平台。</div>
    </template>
  </n-card>
</template>
<script setup lang="ts">
import { h, onMounted, ref } from 'vue'
import { NCard, NForm, NFormItem, NSelect, NInputNumber, NAlert, NButton, NDataTable, NSpace, NPopconfirm, useMessage } from 'naive-ui'
import { get, post, del, fmtBytes, fmtTime, saveAuthed } from '../../api/http'
defineProps<{ hour: string; keep: number }>()
const emit = defineEmits<{ (e: 'update:hour', v: string): void; (e: 'update:keep', v: string): void }>()
const msg = useMessage(), info = ref<any>({}), busy = ref(false)
const hourOpts = [{ label: '关闭', value: '' }, ...Array.from({ length: 24 }, (_, i) => ({ label: `每天 ${String(i).padStart(2, '0')}:00`, value: String(i) }))]
async function load() { info.value = await get('/api/backups') }
onMounted(load)
async function backupNow() { busy.value = true; try { const f = await post('/api/backups'); msg.success(`已生成 ${f.name}`); load() } catch (e: any) { msg.error(e.message) } busy.value = false }
async function download(n: string) { try { await saveAuthed('POST', `/api/backups/${n}/download`, n) } catch (e: any) { msg.error(e.message) } }
const cols = [
  { title: '文件', key: 'name', render: (r: any) => h('span', { class: 'mono' }, r.name) }, { title: '时间', key: 't', width: 170, render: (r: any) => fmtTime(r.created) },
  { title: '大小', key: 's', width: 100, render: (r: any) => fmtBytes(r.size) },
  { title: '', key: 'a', width: 130, render: (r: any) => h(NSpace, { size: 4 }, () => [h(NButton, { size: 'tiny', secondary: true, onClick: () => download(r.name) }, () => '下载'),
    h(NPopconfirm, { onPositiveClick: async () => { await del('/api/backups/' + r.name); load() } }, { trigger: () => h(NButton, { size: 'tiny', quaternary: true, type: 'error' }, () => '删除'), default: () => '确认删除该备份？' })]) },
]
</script>
