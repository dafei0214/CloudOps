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
import { ref, watch } from 'vue'
import { darkTheme, zhCN, dateZhCN, NConfigProvider, NMessageProvider, NDialogProvider, NGlobalStyle } from 'naive-ui'
import Layout from './components/Layout.vue'
import StepUp from './components/StepUp.vue'

const saved = (() => { try { return localStorage.getItem('co_dark') } catch { return null } })()
const dark = ref(saved === null ? true : saved === '1')
watch(dark, v => { try { localStorage.setItem('co_dark', v ? '1' : '0') } catch {} })
const overrides = { common: { primaryColor: '#18a058', primaryColorHover: '#36ad6a', borderRadius: '6px' } }
</script>
