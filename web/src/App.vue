<template>
  <n-config-provider :theme="dark ? darkTheme : null" :locale="zhCN" :date-locale="dateZhCN" :theme-overrides="overrides">
    <n-message-provider>
      <n-dialog-provider>
        <n-global-style />
        <StepUp />
        <router-view v-if="$route.meta.bare" />
        <Layout v-else v-model:dark="dark" />
      </n-dialog-provider>
    </n-message-provider>
  </n-config-provider>
</template>

<script setup lang="ts">
import { onMounted, ref, watch } from 'vue'
import { darkTheme, zhCN, dateZhCN, NConfigProvider, NMessageProvider, NDialogProvider, NGlobalStyle } from 'naive-ui'
import Layout from './components/Layout.vue'
import StepUp from './components/StepUp.vue'
import { useAuth, useSite } from './store'
import { get } from './api/http'

const saved = (() => { try { return localStorage.getItem('co_dark') } catch { return null } })()
const dark = ref(saved === null ? true : saved === '1')
watch(dark, v => { try { localStorage.setItem('co_dark', v ? '1' : '0') } catch {} })
const auth = useAuth(), site = useSite()
onMounted(() => {
  site.load()
  // refresh role / permissions granted since the last login
  if (auth.token) get('/api/me').then(r => auth.set(auth.token, r.user)).catch(() => {})
})
const overrides = { common: { primaryColor: '#18a058', primaryColorHover: '#36ad6a', borderRadius: '6px' } }
</script>
