<template>
  <div class="login-bg">
    <n-card class="login" :bordered="false">
      <div class="logo">
        <svg viewBox="0 0 32 32" width="40" height="40"><rect width="32" height="32" rx="8" fill="#18a058"/><path d="M8 20l5-8 4 6 3-4 4 6" stroke="white" stroke-width="2.5" fill="none" stroke-linecap="round" stroke-linejoin="round"/></svg>
        <div><div class="t">{{ site.name }}</div><div class="muted s">云服务器运维平台</div></div>
      </div>
      <n-form @submit.prevent="submit">
        <n-form-item label="用户名"><n-input v-model:value="f.username" placeholder="admin" :disabled="needOtp" /></n-form-item>
        <n-form-item label="密码"><n-input v-model:value="f.password" type="password" show-password-on="click" :disabled="needOtp" @keyup.enter="submit" /></n-form-item>
        <n-form-item v-if="needOtp" label="动态口令（MFA）"><n-input ref="otpRef" v-model:value="f.otp" maxlength="6" placeholder="6 位数字" @keyup.enter="submit" /></n-form-item>
        <n-button type="primary" block :loading="loading" attr-type="submit" @click="submit">登 录</n-button>
      </n-form>
    </n-card>
  </div>
</template>

<script setup lang="ts">
import { reactive, ref, nextTick } from 'vue'
import { useRouter } from 'vue-router'
import { NCard, NForm, NFormItem, NInput, NButton, useMessage } from 'naive-ui'
import { post } from '../api/http'
import { useAuth, useSite } from '../store'

const f = reactive({ username: '', password: '', otp: '' })
const needOtp = ref(false), loading = ref(false), otpRef = ref()
const msg = useMessage(), router = useRouter(), auth = useAuth(), site = useSite()

async function submit() {
  if (loading.value) return
  loading.value = true
  try {
    const r = await post('/api/login', f)
    if (r.mfa_required) { needOtp.value = true; await nextTick(); otpRef.value?.focus(); return }
    auth.set(r.token, r.user)
    router.push(r.user.role === 'auditor' ? '/audit' : '/dashboard')
  } catch (e: any) { msg.error(e.message) } finally { loading.value = false }
}
</script>

<style scoped>
.login-bg { height: 100%; display: flex; align-items: center; justify-content: center; background: radial-gradient(1200px 600px at 20% 10%, #12352a, #0d1117 60%); }
.login { width: 360px; padding: 8px 6px; }
.logo { display: flex; gap: 12px; align-items: center; margin-bottom: 22px; }
.t { font-size: 22px; font-weight: 700; }
.s { font-size: 13px; }
</style>
