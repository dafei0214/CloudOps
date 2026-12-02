import { createRouter, createWebHashHistory } from 'vue-router'
import { useAuth } from './store'

export const router = createRouter({
  history: createWebHashHistory(),
  routes: [
    { path: '/login', component: () => import('./views/Login.vue'), meta: { bare: true } },
    { path: '/terminal/:id', component: () => import('./views/Terminal.vue'), meta: { bare: true } },
    { path: '/rdp/:id', component: () => import('./views/Rdp.vue'), meta: { bare: true } },
    { path: '/desktop/:id', component: () => import('./views/Desktop.vue'), meta: { bare: true } },
    { path: '/watch/:id', component: () => import('./views/Watch.vue'), meta: { bare: true } },
    { path: '/replay/:id', component: () => import('./views/Replay.vue'), meta: { bare: true } },
    { path: '/', redirect: '/dashboard' },
    { path: '/dashboard', component: () => import('./views/Dashboard.vue'), meta: { title: '总览大屏' } },
    { path: '/servers', component: () => import('./views/Servers.vue'), meta: { title: '服务器' } },
    { path: '/servers/:id', component: () => import('./views/ServerDetail.vue'), meta: { title: '服务器详情' } },
    { path: '/apps', component: () => import('./views/Apps.vue'), meta: { title: '应用系统' } },
    { path: '/vault', component: () => import('./views/Vault.vue'), meta: { title: '账号保险箱' } },
    { path: '/access', component: () => import('./views/AccessRequests.vue'), meta: { title: '访问申请' } },
    { path: '/batch', component: () => import('./views/Batch.vue'), meta: { title: '批量执行' } },
    { path: '/alerts', component: () => import('./views/Alerts.vue'), meta: { title: '告警中心' } },
    { path: '/probes', component: () => import('./views/Probes.vue'), meta: { title: '站点监控' } },
    { path: '/cron', component: () => import('./views/CronTasks.vue'), meta: { title: '计划任务' } },
    { path: '/settings', component: () => import('./views/Settings.vue'), meta: { title: '系统设置' } },
    { path: '/audit', component: () => import('./views/Audit.vue'), meta: { title: '会话与审计' } },
    { path: '/users', component: () => import('./views/Users.vue'), meta: { title: '用户与权限' } },
    { path: '/profile', component: () => import('./views/Profile.vue'), meta: { title: '个人设置' } },
  ],
})

router.beforeEach((to) => {
  const auth = useAuth()
  if (to.path !== '/login' && !auth.token) return '/login'
  if (to.path === '/dashboard' && auth.user?.role === 'auditor') return '/audit'
})
