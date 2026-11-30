<template>
  <div>
    <div class="toolbar">
      <n-button-group size="small">
        <n-button :disabled="!canUp" @click="go(parent)" title="上级目录">↑ 上级</n-button>
        <n-button @click="load()" :loading="loading">刷新</n-button>
      </n-button-group>
      <n-input v-model:value="input" size="small" class="mono" style="flex:1;min-width:240px" placeholder="输入路径后回车" @keyup.enter="go(input)">
        <template #prefix><span class="muted">路径</span></template>
      </n-input>
      <n-dropdown :options="newOpts" @select="onNew"><n-button size="small">新建 ▾</n-button></n-dropdown>
      <n-button size="small" type="primary" :disabled="!path" @click="pickFiles">上传</n-button>
      <input ref="fileInput" type="file" multiple style="display:none" @change="onPicked" />
      <n-checkbox v-if="os !== 'windows'" v-model:checked="hidden" size="small" @update:checked="load()">显示隐藏文件</n-checkbox>
    </div>

    <div class="crumbs mono">
      <a @click="go(os === 'windows' ? '' : '/')">{{ os === 'windows' ? '此电脑' : '/' }}</a>
      <template v-for="(c, i) in crumbs" :key="c.path"><span v-if="i > 0 || os === 'windows'" class="muted"> {{ sep }} </span><a @click="go(c.path)">{{ c.name }}</a></template>
      <span class="muted" style="margin-left:12px">{{ entries.length }} 项{{ truncated ? '（仅显示前 5000 项）' : '' }}</span>
    </div>

    <div v-if="checked.length" class="toolbar sel">
      <span>已选 {{ checked.length }} 项</span>
      <n-button size="tiny" secondary @click="openCompress(checked)">压缩</n-button>
      <n-popconfirm @positive-click="remove(checked)">
        <template #trigger><n-button size="tiny" type="error" secondary>删除</n-button></template>
        确认删除选中的 {{ checked.length }} 项？目录会连同内容一起删除，无法恢复。
      </n-popconfirm>
      <n-button size="tiny" quaternary @click="checked = []">取消选择</n-button>
    </div>

    <div v-for="u in uploads" :key="u.id" class="upload-row">
      <span class="mono">{{ u.name }}</span>
      <n-progress type="line" :percentage="u.pct" :status="u.error ? 'error' : u.done ? 'success' : 'default'" :height="8" style="flex:1" />
      <span :style="{ color: u.error ? '#d03050' : '' }" class="muted">{{ u.error || (u.done ? '完成' : fmtBytes(u.size)) }}</span>
    </div>

    <n-data-table :columns="cols" :data="entries" :row-key="(r: any) => r.path" v-model:checked-row-keys="checked" size="small"
      :max-height="560" virtual-scroll :loading="loading" :row-props="rowProps" />

    <!-- editor -->
    <n-modal v-model:show="ed.show" preset="card" :title="ed.path" style="width:min(1100px,94vw)" :mask-closable="false" :on-close="closeEditor" class="editor-modal">
      <template #header-extra>
        <n-space size="small" align="center">
          <n-select v-model:value="ed.encoding" size="tiny" :options="[{ label: 'UTF-8', value: 'utf-8' }, { label: 'GBK', value: 'gbk' }]" style="width:90px" />
          <n-tag v-if="ed.dirty" size="small" type="warning" :bordered="false">未保存</n-tag>
        </n-space>
      </template>
      <textarea ref="editorEl" v-model="ed.content" class="editor mono" spellcheck="false" @keydown="onEditorKey" @input="ed.dirty = true" />
      <template #footer>
        <div class="toolbar" style="margin:0"><span class="muted">{{ lineCount }} 行 · Ctrl+S 保存 · 保存前会检查文件是否被他人修改</span><div class="grow" />
          <n-button @click="closeEditor">关闭</n-button><n-button type="primary" :loading="ed.saving" @click="saveFile">保存</n-button></div>
      </template>
    </n-modal>

    <!-- name prompt: new folder / new file / rename -->
    <n-modal v-model:show="pr.show" preset="dialog" :title="pr.title" positive-text="确定" negative-text="取消" @positive-click="submitPrompt">
      <n-input v-model:value="pr.value" :placeholder="pr.placeholder" class="mono" @keyup.enter="submitPrompt(); pr.show = false" />
    </n-modal>

    <!-- permissions -->
    <n-modal v-model:show="pm.show" preset="card" title="修改权限" style="width:460px">
      <div class="mono muted" style="font-size:12px;margin:-8px 0 12px;word-break:break-all">{{ pm.path }}</div>
      <n-table size="small" :single-line="false" style="text-align:center">
        <thead><tr><th></th><th>读</th><th>写</th><th>执行</th></tr></thead>
        <tbody><tr v-for="(who, wi) in ['所有者', '用户组', '其他人']" :key="who"><td>{{ who }}</td>
          <td v-for="(bit, bi) in [4, 2, 1]" :key="bit"><n-checkbox :checked="(digit(wi) & bit) > 0" @update:checked="v => setBit(wi, bit, v)" /></td></tr></tbody>
      </n-table>
      <n-form label-placement="left" label-width="70" style="margin-top:12px">
        <n-form-item label="权限值"><n-input v-model:value="pm.mode" class="mono" style="width:120px" maxlength="4" /></n-form-item>
        <n-form-item label="所有者"><n-input v-model:value="pm.owner" class="mono" placeholder="如 www:www，留空不修改" /></n-form-item>
        <n-form-item v-if="pm.dir" label="应用到"><n-checkbox v-model:checked="pm.recursive">目录下所有文件和子目录</n-checkbox></n-form-item>
      </n-form>
      <template #footer><div style="text-align:right"><n-button type="primary" @click="saveChmod">保存</n-button></div></template>
    </n-modal>

    <!-- compress -->
    <n-modal v-model:show="cp.show" preset="dialog" title="压缩" positive-text="压缩" negative-text="取消" @positive-click="doCompress">
      <p class="muted" style="margin-top:0">{{ cp.paths.length }} 项将压缩到当前目录</p>
      <n-input-group><n-input v-model:value="cp.name" class="mono" /><n-select v-model:value="cp.ext" :options="[{ label: '.zip', value: '.zip' }, { label: '.tar.gz', value: '.tar.gz' }]" style="width:110px" /></n-input-group>
    </n-modal>

    <!-- extract -->
    <n-modal v-model:show="ex.show" preset="dialog" title="解压" positive-text="解压" negative-text="取消" @positive-click="doExtract">
      <p class="muted" style="margin-top:0">{{ ex.path }}</p>
      <n-input v-model:value="ex.dest" class="mono" placeholder="解压到目录" />
      <p class="muted" style="font-size:12px">目标目录不存在时自动创建；已存在的同名文件不会被覆盖。</p>
    </n-modal>

    <!-- overwrite on upload -->
    <n-modal v-model:show="ov.show" preset="dialog" type="warning" title="文件已存在" positive-text="覆盖" negative-text="跳过" @positive-click="ov.resolve(true)" @negative-click="ov.resolve(false)" @close="ov.resolve(false)">
      目标目录已有 <b class="mono">{{ ov.name }}</b>，是否覆盖？
    </n-modal>
  </div>
</template>

<script setup lang="ts">
import { computed, h, nextTick, reactive, ref } from 'vue'
import { NButton, NButtonGroup, NInput, NInputGroup, NDropdown, NCheckbox, NDataTable, NModal, NSpace, NSelect, NTag, NPopconfirm,
  NProgress, NTable, NForm, NFormItem, useMessage, useDialog } from 'naive-ui'
import { fmtBytes, fmtUnix } from '../../api/http'
import { op, download, upload, joinPath, baseName, archiveRe } from '../../api/ops'

const props = defineProps<{ serverId: number; osType: string }>()
const msg = useMessage(), dialog = useDialog()
const storeKey = `co_fm_${props.serverId}`
const startPath = (() => { try { return localStorage.getItem(storeKey) } catch { return null } })() ?? (props.osType === 'windows' ? '' : '/')

const path = ref(startPath), input = ref(startPath), parent = ref(''), sep = ref(props.osType === 'windows' ? '\\' : '/'), os = ref(props.osType)
const entries = ref<any[]>([]), loading = ref(false), hidden = ref(false), truncated = ref(false), checked = ref<string[]>([])
const fileInput = ref<HTMLInputElement>(), editorEl = ref<HTMLTextAreaElement>()
const uploads = ref<any[]>([])

const canUp = computed(() => path.value !== '' && (path.value !== '/' || os.value === 'windows'))
const crumbs = computed(() => {
  if (!path.value) return []
  const out: { name: string; path: string }[] = []
  if (os.value === 'windows') {
    const parts = path.value.split('\\').filter(Boolean)
    parts.forEach((p, i) => out.push({ name: p, path: parts.slice(0, i + 1).join('\\') + (i === 0 ? '\\' : '') }))
  } else {
    const parts = path.value.split('/').filter(Boolean)
    parts.forEach((p, i) => out.push({ name: p, path: '/' + parts.slice(0, i + 1).join('/') }))
  }
  return out
})

async function load(p = path.value) {
  loading.value = true
  try {
    const r = await op(props.serverId, 'fs.list', { path: p, hidden: hidden.value })
    entries.value = r.entries || []
    path.value = r.path || ''; input.value = path.value; parent.value = r.parent || ''
    sep.value = r.sep; os.value = r.os; truncated.value = !!r.truncated
    checked.value = []
    try { localStorage.setItem(storeKey, path.value) } catch {}
  } catch (e: any) {
    msg.error(e.message)
    input.value = path.value
  } finally { loading.value = false }
}
function go(p: string) { load(p) }
load()

const fileIcon = (r: any) => r.dir ? '📁' : archiveRe.test(r.name) ? '🗜️' : /\.(conf|cnf|ini|ya?ml|json|xml|env|toml|properties)$/i.test(r.name) ? '⚙️' : /\.(sh|ps1|bat|cmd|py|php|js|go)$/i.test(r.name) ? '📜' : /\.(log|txt|md)$/i.test(r.name) ? '📄' : '▫️'

function open(r: any) {
  if (r.dir) return go(r.path)
  if (r.size > 2 * 1024 * 1024) return dialog.info({ title: '文件较大', content: `${r.name}（${fmtBytes(r.size)}）超过 2 MB，不支持在线编辑，是否下载？`, positiveText: '下载', negativeText: '取消', onPositiveClick: () => dl(r) })
  openEditor(r.path)
}
const rowProps = (r: any) => ({ onDblclick: () => open(r) })

const cols = computed(() => {
  const c: any[] = [
    { type: 'selection', width: 36, disabled: () => false },
    { title: '名称', key: 'name', minWidth: 260, ellipsis: { tooltip: true as const }, sorter: (a: any, b: any) => a.name.localeCompare(b.name),
      render: (r: any) => h('a', { class: 'fname', onClick: () => open(r) }, [h('span', { class: 'ico' }, fileIcon(r)), r.name, r.link ? h('span', { class: 'muted', style: 'margin-left:6px;font-size:12px' }, '→ ' + r.target) : null]) },
    { title: '大小', key: 'size', width: 100, sorter: (a: any, b: any) => a.size - b.size, render: (r: any) => r.dir ? '-' : fmtBytes(r.size) },
  ]
  if (os.value !== 'windows') {
    c.push({ title: '权限', key: 'perm', width: 150, render: (r: any) => r.path === r.name ? '-' : h('a', { class: 'mono', style: 'font-size:12px;cursor:pointer', onClick: () => openChmod(r) }, `${r.mode} ${r.perm}`) })
    c.push({ title: '所有者', key: 'owner', width: 110, render: (r: any) => r.owner ? `${r.owner}:${r.group}` : '-' })
  }
  c.push({ title: '修改时间', key: 'mtime', width: 170, sorter: (a: any, b: any) => a.mtime - b.mtime, render: (r: any) => r.mtime ? h('span', { class: 'nowrap' }, fmtUnix(r.mtime)) : '-' })
  c.push({ title: '操作', key: 'act', width: 260, render: (r: any) => !path.value ? null : h(NSpace, { size: 2, wrap: false }, () => [
    !r.dir ? h(NButton, { size: 'tiny', quaternary: true, onClick: () => open(r) }, () => '编辑') : null,
    !r.dir ? h(NButton, { size: 'tiny', quaternary: true, onClick: () => dl(r) }, () => '下载') : null,
    h(NButton, { size: 'tiny', quaternary: true, onClick: () => prompt('重命名', r.name, '', v => rename(r, v)) }, () => '重命名'),
    !r.dir && archiveRe.test(r.name) ? h(NButton, { size: 'tiny', quaternary: true, onClick: () => openExtract(r) }, () => '解压') : h(NButton, { size: 'tiny', quaternary: true, onClick: () => openCompress([r.path]) }, () => '压缩'),
    h(NPopconfirm, { onPositiveClick: () => remove([r.path]) }, { trigger: () => h(NButton, { size: 'tiny', quaternary: true, type: 'error' }, () => '删除'), default: () => `删除 ${r.name}？${r.dir ? '目录内容一并删除，' : ''}无法恢复。` }),
  ]) })
  return c
})

// ---- editor ----
const ed = reactive({ show: false, path: '', content: '', encoding: 'utf-8', version: '', dirty: false, saving: false })
const lineCount = computed(() => ed.content.split('\n').length)
async function openEditor(p: string) {
  try {
    const r = await op(props.serverId, 'fs.read', { path: p })
    Object.assign(ed, { show: true, path: r.path, content: r.content, encoding: r.encoding, version: r.version, dirty: false })
    nextTick(() => editorEl.value?.focus())
  } catch (e: any) { msg.error(e.message) }
}
async function saveFile() {
  ed.saving = true
  try {
    const r = await op(props.serverId, 'fs.write', { path: ed.path, content: ed.content, encoding: ed.encoding, version: ed.version })
    ed.version = r.version; ed.dirty = false
    msg.success('已保存')
    load()
  } catch (e: any) { msg.error(e.message) } finally { ed.saving = false }
}
function closeEditor() {
  if (!ed.dirty) { ed.show = false; return true }
  dialog.warning({ title: '放弃修改？', content: '文件有未保存的修改。', positiveText: '放弃', negativeText: '继续编辑', onPositiveClick: () => { ed.dirty = false; ed.show = false } })
  return false
}
function onEditorKey(e: KeyboardEvent) {
  if ((e.ctrlKey || e.metaKey) && e.key === 's') { e.preventDefault(); saveFile(); return }
  if (e.key === 'Tab') { // insert a tab instead of leaving the textarea
    e.preventDefault()
    const t = e.target as HTMLTextAreaElement, s = t.selectionStart
    ed.content = ed.content.slice(0, s) + '\t' + ed.content.slice(t.selectionEnd)
    ed.dirty = true
    nextTick(() => { t.selectionStart = t.selectionEnd = s + 1 })
  }
}

// ---- prompts ----
const pr = reactive({ show: false, title: '', value: '', placeholder: '', cb: (_v: string) => {} })
function prompt(title: string, value: string, placeholder: string, cb: (v: string) => void) { Object.assign(pr, { show: true, title, value, placeholder, cb }) }
function submitPrompt() { const v = pr.value.trim(); if (v) pr.cb(v); return true }
const newOpts = [{ label: '新建文件夹', key: 'dir' }, { label: '新建文件', key: 'file' }]
function onNew(k: string) {
  if (!path.value) return msg.warning('请先进入一个目录')
  prompt(k === 'dir' ? '新建文件夹' : '新建文件', '', k === 'dir' ? '文件夹名称' : '文件名，如 index.html', v => k === 'dir' ? mkdir(v) : touch(v))
}
const bad = (n: string) => /[\\/]/.test(n) || n === '.' || n === '..'
async function mkdir(n: string) { if (bad(n)) return msg.error('名称不能包含路径分隔符'); try { await op(props.serverId, 'fs.mkdir', { path: joinPath(path.value, n, sep.value) }); load() } catch (e: any) { msg.error(e.message) } }
async function touch(n: string) {
  if (bad(n)) return msg.error('名称不能包含路径分隔符')
  try { const p = joinPath(path.value, n, sep.value); await op(props.serverId, 'fs.touch', { path: p }); await load(); openEditor(p) } catch (e: any) { msg.error(e.message) }
}
async function rename(r: any, n: string) {
  if (n === r.name) return
  if (bad(n)) return msg.error('名称不能包含路径分隔符')
  try { await op(props.serverId, 'fs.rename', { from: r.path, to: joinPath(path.value, n, sep.value) }); load() } catch (e: any) { msg.error(e.message) }
}
async function remove(paths: string[]) {
  try { await op(props.serverId, 'fs.delete', { paths }); msg.success(`已删除 ${paths.length} 项`); load() } catch (e: any) { msg.error(e.message); load() }
}
async function dl(r: any) { try { await download(props.serverId, r.path) } catch (e: any) { msg.error(e.message) } }

// ---- permissions ----
const pm = reactive({ show: false, path: '', mode: '0644', owner: '', dir: false, recursive: false, origOwner: '' })
function openChmod(r: any) { Object.assign(pm, { show: true, path: r.path, mode: r.perm, owner: r.owner ? `${r.owner}:${r.group}` : '', origOwner: r.owner ? `${r.owner}:${r.group}` : '', dir: r.dir, recursive: false }) }
const digit = (i: number) => parseInt(pm.mode.padStart(4, '0')[i + 1] || '0', 8)
function setBit(i: number, bit: number, on: boolean) {
  const d = pm.mode.padStart(4, '0').split('')
  let v = parseInt(d[i + 1], 8) || 0
  v = on ? v | bit : v & ~bit
  d[i + 1] = String(v)
  pm.mode = d.join('')
}
async function saveChmod() {
  try {
    const r = await op(props.serverId, 'fs.chmod', { path: pm.path, mode: pm.mode, owner: pm.owner !== pm.origOwner ? pm.owner : '', recursive: pm.recursive })
    msg.success(`已修改 ${r.changed} 项`); pm.show = false; load()
  } catch (e: any) { msg.error(e.message) }
}

// ---- compress / extract ----
const cp = reactive({ show: false, paths: [] as string[], name: '', ext: '.zip' })
function openCompress(paths: string[]) {
  const base = paths.length === 1 ? baseName(paths[0]) : baseName(path.value) || 'archive'
  Object.assign(cp, { show: true, paths: [...paths], name: base, ext: os.value === 'windows' ? '.zip' : '.tar.gz' })
}
async function doCompress() {
  const dest = joinPath(path.value, cp.name + cp.ext, sep.value)
  const m = msg.loading('正在压缩…', { duration: 0 })
  try { const r = await op(props.serverId, 'fs.compress', { paths: cp.paths, dest }); msg.success(`已压缩 ${r.files} 个文件，${fmtBytes(r.size)}`); load() }
  catch (e: any) { msg.error(e.message) } finally { m.destroy() }
}
const ex = reactive({ show: false, path: '', dest: '' })
function openExtract(r: any) { Object.assign(ex, { show: true, path: r.path, dest: joinPath(path.value, r.name.replace(archiveRe, ''), sep.value) }) }
async function doExtract() {
  const m = msg.loading('正在解压…', { duration: 0 })
  try { const r = await op(props.serverId, 'fs.extract', { path: ex.path, dest: ex.dest }); msg.success(`已解压 ${r.files} 个文件${r.skipped ? `，跳过 ${r.skipped} 个链接/特殊文件` : ''}`); load() }
  catch (e: any) { msg.error(e.message) } finally { m.destroy() }
}

// ---- upload ----
const ov = reactive({ show: false, name: '', resolve: (_b: boolean) => {} })
function askOverwrite(name: string) { return new Promise<boolean>(res => Object.assign(ov, { show: true, name, resolve: (b: boolean) => { ov.show = false; res(b) } })) }
function pickFiles() { fileInput.value!.value = ''; fileInput.value!.click() }
let uid = 0
async function onPicked(e: Event) {
  const files = Array.from((e.target as HTMLInputElement).files || [])
  const dir = path.value
  for (const f of files) {
    const exists = entries.value.some(x => x.name === f.name)
    const overwrite = exists ? await askOverwrite(f.name) : false
    if (exists && !overwrite) continue
    const u = reactive({ id: ++uid, name: f.name, size: f.size, pct: 0, done: false, error: '' })
    uploads.value.push(u)
    try { await upload(props.serverId, joinPath(dir, f.name, sep.value), f, overwrite, p => u.pct = p); u.pct = 100; u.done = true }
    catch (err: any) { u.error = err.message }
  }
  load()
  setTimeout(() => { uploads.value = uploads.value.filter(u => u.error) }, 4000)
}
</script>

<style scoped>
.crumbs { font-size: 13px; margin: -4px 0 10px; }
.crumbs a { cursor: pointer; }
.crumbs a:hover { text-decoration: underline; }
.sel { background: rgba(24,160,88,.08); padding: 6px 10px; border-radius: 6px; margin-bottom: 10px; font-size: 13px; }
.upload-row { display: flex; align-items: center; gap: 10px; font-size: 12px; margin-bottom: 6px; }
:deep(.fname) { cursor: pointer; display: inline-flex; align-items: center; gap: 6px; }
:deep(.ico) { width: 18px; text-align: center; }
.editor { width: 100%; height: 62vh; resize: vertical; box-sizing: border-box; border: 1px solid rgba(128,128,128,.3); border-radius: 6px;
  padding: 10px 12px; font-size: 13px; line-height: 1.55; tab-size: 4; background: transparent; color: inherit; outline: none; white-space: pre; overflow: auto; }
</style>
