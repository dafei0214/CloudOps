<template>
  <n-layout has-sider style="height:100%">
    <n-layout-sider bordered :width="208" :collapsed-width="64" collapse-mode="width" :collapsed="collapsed" show-trigger @collapse="collapsed=true" @expand="collapsed=false">
      <div class="brand" @click="$router.push('/dashboard')">
        <svg viewBox="0 0 32 32" width="28" height="28"><rect width="32" height="32" rx="8" fill="#18a058"/><path d="M8 20l5-8 4 6 3-4 4 6" stroke="white" stroke-width="2.5" fill="none" stroke-linecap="round" stroke-linejoin="round"/></svg>
        <span v-if="!collapsed" class="site">{{ site.name }}</span>
      </div>
      <n-menu :options="menu" :value="active" :collapsed="collapsed" :collapsed-width="64" @update:value="go" />
    </n-layout-sider>
    <n-layout>
      <n-layout-header bordered class="header">
        <span class="title">{{ $route.meta.title }}</span>
        <div style="flex:1" />
        <n-button quaternary circle @click="emit('update:dark', !dark)" :title="dark ? '浅色' : '深色'">{{ dark ? '☀' : '☾' }}</n-button>
        <n-dropdown :options="userMenu" @select="onUser">
          <n-button quaternary>{{ auth.user?.display_name || auth.user?.username }} · {{ roleNames[auth.user?.role || ''] }}</n-button>
        </n-dropdown>
      </n-layout-header>
      <n-layout-content :native-scrollbar="false" style="height:calc(100% - 56px)">
        <router-view :key="$route.fullPath" />
      </n-layout-content>
    </n-layout>
  </n-layout>
</template>

<script setup lang="ts">
import { computed, h, onMounted, onUnmounted, ref } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import { NLayout, NLayoutSider, NLayoutHeader, NLayoutContent, NMenu, NButton, NDropdown, NBadge } from 'naive-ui'
import { get } from '../api/http'
import { useAuth, useSite, roleNames } from '../store'

defineProps<{ dark: boolean }>()
const emit = defineEmits(['update:dark'])
const auth = useAuth(), site = useSite()
const route = useRoute(), router = useRouter()
const collapsed = ref(false)
const pending = ref(0)
let timer = 0
async function poll() { if (auth.user?.role === 'admin') try { pending.value = (await get('/api/access-requests/pending-count')).pending } catch {} }
onMounted(() => { poll(); timer = window.setInterval(poll, 60000); window.addEventListener('co-access-changed', poll) })
onUnmounted(() => { clearInterval(timer); window.removeEventListener('co-access-changed', poll) })

const menu = computed(() => {
  const m: any[] = []
  const r = auth.user?.role
  if (r !== 'auditor') m.push({ label: '总览大屏', key: '/dashboard' }, { label: '服务器', key: '/servers' }, { label: '应用系统', key: '/apps' }, { label: '站点监控', key: '/probes' })
  if (r === 'admin' || r === 'operator') m.push({ label: '账号保险箱', key: '/vault' })
  if (r === 'admin') m.push({ label: '批量执行', key: '/batch' })
  if (r === 'admin' || r === 'auditor') m.push({ label: '计划任务', key: '/cron' })
  if (r !== 'auditor') m.push({ label: '告警中心', key: '/alerts' })
  if (r) m.push({ label: () => h('span', ['访问申请', pending.value ? h(NBadge, { value: pending.value, style: 'margin-left:8px' }) : null]), key: '/access' })
  if (r === 'admin' || r === 'auditor') m.push({ label: '会话与审计', key: '/audit' })
  if (r === 'admin') m.push({ label: '用户与权限', key: '/users' }, { label: '系统设置', key: '/settings' })
  return m
})
const active = computed(() => '/' + (route.path.split('/')[1] || 'dashboard'))
function go(k: string) { router.push(k) }
const userMenu = [{ label: '个人设置 / MFA', key: 'profile' }, { label: '退出登录', key: 'logout' }]
function onUser(k: string) {
  if (k === 'logout') { auth.logout(); router.push('/login') } else router.push('/profile')
}
</script>

<style scoped>
.brand { height: 56px; display: flex; align-items: center; gap: 10px; padding: 0 18px; font-weight: 700; font-size: 17px; cursor: pointer; }
.site { overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
.header { height: 56px; display: flex; align-items: center; padding: 0 16px 0 24px; gap: 6px; }
.title { font-size: 16px; font-weight: 600; }
</style>
