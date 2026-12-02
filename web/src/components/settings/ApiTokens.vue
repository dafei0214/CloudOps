<template>
  <n-card :title="all ? 'API 令牌（全部用户）' : 'API 令牌'" size="small">
    <p class="muted" style="margin-top:0">
      {{ all ? '所有用户创建的 API 令牌。离职、泄露或不再使用时可在此吊销。' : '供脚本、CI 或其他系统调用 CloudOps API，权限与你的账号相同。请求头：' }}
      <span v-if="!all" class="mono">Authorization: Bearer cop_…</span>
      <template v-if="!all">。令牌不能执行需要二次验证的操作，也不能管理账号与令牌。</template>
    </p>
    <div v-if="!all" class="toolbar"><div class="grow" /><n-button size="small" type="primary" @click="openNew">创建令牌</n-button></div>
    <n-data-table :columns="cols" :data="list" size="small" />
    <n-modal v-model:show="dlg" preset="card" title="创建 API 令牌" style="width:520px">
      <template v-if="!created">
        <n-form label-placement="left" label-width="90">
          <n-form-item label="名称"><n-input v-model:value="f.name" placeholder="如：Jenkins 发布、Grafana 只读" /></n-form-item>
          <n-form-item label="权限"><n-radio-group v-model:value="f.read_only"><n-radio-button :value="true">只读</n-radio-button><n-radio-button :value="false">读写</n-radio-button></n-radio-group></n-form-item>
          <n-form-item label="有效期"><n-select v-model:value="f.days" :options="dayOpts" style="width:160px" /></n-form-item>
          <n-form-item label="来源 IP"><n-input v-model:value="f.allow_ips" type="textarea" :rows="2" class="mono" placeholder="可选，每行一个 IP 或网段；留空不限制" /></n-form-item>
        </n-form>
      </template>
      <template v-else>
        <n-alert type="warning" :bordered="false" style="margin-bottom:10px">令牌只显示这一次，请立即复制保存。丢失后只能删除重建。</n-alert>
        <n-input-group><n-input :value="created" readonly class="mono" /><n-button type="primary" @click="copy">复制</n-button></n-input-group>
      </template>
      <template #footer><div style="text-align:right"><n-button v-if="!created" type="primary" @click="create">创建</n-button><n-button v-else @click="dlg = false">完成</n-button></div></template>
    </n-modal>
  </n-card>
</template>
<script setup lang="ts">
import { h, onMounted, ref } from 'vue'
import { NCard, NDataTable, NButton, NModal, NForm, NFormItem, NInput, NInputGroup, NRadioGroup, NRadioButton, NSelect, NAlert, NTag, NPopconfirm, useMessage } from 'naive-ui'
import { get, post, del, fmtTime } from '../../api/http'
const props = defineProps<{ all?: boolean }>()
const msg = useMessage()
const list = ref<any[]>([]), dlg = ref(false), f = ref<any>({}), created = ref('')
const dayOpts = [{ label: '30 天', value: 30 }, { label: '90 天', value: 90 }, { label: '1 年', value: 365 }, { label: '永不过期', value: 0 }]
const base = props.all ? '/api/api-tokens' : '/api/me/tokens'
async function load() { list.value = await get(base) }
onMounted(load)
function openNew() { f.value = { name: '', read_only: true, days: 90, allow_ips: '' }; created.value = ''; dlg.value = true }
async function create() { try { const r = await post('/api/me/tokens', f.value); created.value = r.token; load() } catch (e: any) { msg.error(e.message) } }
async function copy() { await navigator.clipboard.writeText(created.value); msg.success('已复制') }
const expired = (r: any) => r.expires_at && Date.parse(r.expires_at) < Date.now()
const cols = [
  ...(props.all ? [{ title: '用户', key: 'username', width: 90 }] : []),
  { title: '名称', key: 'name' }, { title: '令牌', key: 'prefix', width: 120, render: (r: any) => h('span', { class: 'mono' }, r.prefix + '…') },
  { title: '权限', key: 'ro', width: 70, render: (r: any) => h(NTag, { size: 'small', bordered: false, type: r.read_only ? 'info' : 'warning' }, () => r.read_only ? '只读' : '读写') },
  { title: '过期', key: 'exp', width: 110, render: (r: any) => r.expires_at ? h('span', { class: expired(r) ? 'muted' : '' }, (expired(r) ? '已过期 ' : '') + fmtTime(r.expires_at).slice(0, 10)) : '永不' },
  { title: '最近使用', key: 'used', width: 200, render: (r: any) => r.last_used_at ? `${fmtTime(r.last_used_at)} · ${r.last_used_ip}` : '从未使用' },
  { title: '', key: 'a', width: 60, render: (r: any) => h(NPopconfirm, { onPositiveClick: async () => { await del(`${base}/${r.id}`); load() } }, { trigger: () => h(NButton, { size: 'tiny', quaternary: true, type: 'error' }, () => '删除'), default: () => '删除后使用该令牌的程序将立即失效，确认？' }) },
]
</script>
