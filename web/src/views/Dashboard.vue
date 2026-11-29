<template>
  <div class="page">
    <n-grid :cols="6" :x-gap="12" :y-gap="12" responsive="screen" item-responsive>
      <n-gi span="6 m:1" v-for="s in stats" :key="s.k">
        <n-card size="small"><n-statistic :label="s.label"><span :style="{ color: s.color, fontSize: s.k === 'n' ? '18px' : undefined, whiteSpace: 'nowrap' }">{{ s.v }}</span></n-statistic></n-card>
      </n-gi>
    </n-grid>

    <div class="toolbar" style="margin-top:18px">
      <b>主机卡片墙</b><span class="muted">每 5 秒刷新</span><div class="grow" />
      <n-input v-model:value="q" placeholder="搜索名称 / IP" clearable size="small" style="width:200px" />
      <n-radio-group v-model:value="filter" size="small">
        <n-radio-button value="all">全部</n-radio-button><n-radio-button value="online">在线</n-radio-button>
        <n-radio-button value="offline">离线</n-radio-button><n-radio-button value="hot">高负载</n-radio-button>
      </n-radio-group>
    </div>

    <n-empty v-if="!cards.length" description="还没有服务器。到「服务器」页添加并安装 Agent。" style="margin:60px 0" />
    <div class="wall">
      <n-card v-for="c in cards" :key="c.id" size="small" hoverable class="hc" :class="{ off: !c.online }" @click="$router.push('/servers/' + c.id)">
        <div class="hc-h">
          <span class="dot" :class="c.online ? 'on' : 'offd'" />
          <b class="nm" :title="c.name">{{ c.name }}</b>
          <n-tag size="tiny" :bordered="false">{{ c.os_type === 'windows' ? 'Win' : 'Linux' }}</n-tag>
        </div>
        <div class="muted mono ip">{{ c.ip || '-' }} · {{ c.os || '' }}</div>
        <template v-if="c.online">
          <UsageBar label="CPU" :value="c.cpu" /><UsageBar label="内存" :value="c.mem" /><UsageBar label="磁盘" :value="c.disk" />
          <div class="net mono"><span>↓ {{ fmtBytes(c.net_in, true) }}</span><span>↑ {{ fmtBytes(c.net_out, true) }}</span></div>
        </template>
        <div v-else class="offtxt">离线</div>
        <div class="acts" @click.stop>
          <n-button v-if="auth.canOperate && c.os_type !== 'windows'" size="tiny" secondary @click="openSSH(c.id)">SSH</n-button>
          <n-button v-if="auth.canOperate && c.os_type === 'windows'" size="tiny" secondary @click="openRDP(c.id)">RDP</n-button>
          <n-button v-if="auth.canOperate && c.desktop" size="tiny" secondary type="primary" @click="openDesktop(c.id)">桌面</n-button>
        </div>
      </n-card>
    </div>

    <n-grid :cols="2" :x-gap="12" style="margin-top:18px" responsive="screen" item-responsive>
      <n-gi span="2 m:1">
        <n-card size="small" title="最近告警">
          <n-empty v-if="!d.alerts?.length" description="暂无告警" />
          <div v-for="a in d.alerts" :key="a.id" class="li">
            <n-tag size="small" :type="a.status === 'firing' ? 'error' : 'success'" :bordered="false">{{ a.status === 'firing' ? '告警中' : '已恢复' }}</n-tag>
            <span class="grow">{{ a.message }}</span><span class="muted">{{ fmtTime(a.created_at) }}</span>
          </div>
        </n-card>
      </n-gi>
      <n-gi span="2 m:1">
        <n-card size="small" title="最近会话">
          <n-empty v-if="!d.sessions?.length" description="暂无会话" />
          <div v-for="s in d.sessions" :key="s.id" class="li">
            <n-tag size="small" :bordered="false">{{ s.protocol.toUpperCase() }}</n-tag>
            <span class="grow">{{ s.username }} → {{ s.server_name }}</span>
            <span class="muted">{{ fmtTime(s.started_at) }}</span>
          </div>
        </n-card>
      </n-gi>
    </n-grid>
  </div>
</template>

<script setup lang="ts">
import { computed, onMounted, onUnmounted, ref } from 'vue'
import { NGrid, NGi, NCard, NStatistic, NTag, NEmpty, NInput, NRadioGroup, NRadioButton, NButton } from 'naive-ui'
import UsageBar from '../components/UsageBar.vue'
import { get, fmtBytes, fmtTime } from '../api/http'
import { openSSH, openRDP, openDesktop } from '../api/connect'
import { useAuth } from '../store'

const auth = useAuth()
const d = ref<any>({ cards: [] })
const q = ref(''), filter = ref('all')
let timer: any
async function load() { try { d.value = await get('/api/dashboard') } catch {} }
onMounted(() => { load(); timer = setInterval(load, 5000) })
onUnmounted(() => clearInterval(timer))

const stats = computed(() => [
  { k: 't', label: '服务器总数', v: d.value.total ?? 0 },
  { k: 'o', label: '在线', v: d.value.online ?? 0, color: '#18a058' },
  { k: 'f', label: '离线 / 未接入', v: `${d.value.offline ?? 0} / ${d.value.unregistered ?? 0}`, color: d.value.offline ? '#d03050' : undefined },
  { k: 'a', label: '告警中', v: d.value.firing ?? 0, color: d.value.firing ? '#d03050' : undefined },
  { k: 'e', label: '15 天内到期', v: d.value.expiring ?? 0, color: d.value.expiring ? '#f0a020' : undefined },
  { k: 'n', label: '总带宽 ↓/↑', v: `${fmtBytes(d.value.net_in || 0, true)} / ${fmtBytes(d.value.net_out || 0, true)}` },
])
const cards = computed(() => (d.value.cards || []).filter((c: any) => {
  if (q.value && !(c.name + c.ip).toLowerCase().includes(q.value.toLowerCase())) return false
  if (filter.value === 'online') return c.online
  if (filter.value === 'offline') return !c.online
  if (filter.value === 'hot') return c.online && (c.cpu > 80 || c.mem > 85 || c.disk > 85)
  return true
}))
</script>

<style scoped>
.wall { display: grid; grid-template-columns: repeat(auto-fill, minmax(230px, 1fr)); gap: 12px; }
.hc { cursor: pointer; }
.hc :deep(.n-card__content) { display: flex; flex-direction: column; gap: 7px; }
.hc.off { opacity: .6; }
.hc-h { display: flex; align-items: center; gap: 7px; }
.nm { flex: 1; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
.dot { width: 8px; height: 8px; border-radius: 50%; flex: none; }
.dot.on { background: #18a058; box-shadow: 0 0 6px #18a058; } .dot.offd { background: #888; }
.ip { font-size: 12px; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
.net { display: flex; justify-content: space-between; font-size: 12px; opacity: .8; }
.offtxt { height: 92px; display: flex; align-items: center; justify-content: center; opacity: .6; }
.acts { display: flex; gap: 6px; min-height: 22px; }
.li { display: flex; gap: 8px; align-items: center; padding: 5px 0; font-size: 13px; }
.li .grow { flex: 1; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
</style>
