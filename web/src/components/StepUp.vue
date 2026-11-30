<template>
  <n-modal v-model:show="show" preset="dialog" title="二次验证" :mask-closable="false" positive-text="验证" negative-text="取消"
    @positive-click="submit" @negative-click="cancel" @close="cancel">
    <p class="muted" style="margin-top:0">该操作属于高危操作（查看明文、改密、接管桌面，或修改服务器上的文件、进程、服务、防火墙等），需要重新验证身份，10 分钟内有效。</p>
    <n-input v-if="auth.user?.mfa_enabled" v-model:value="otp" placeholder="6 位动态口令" maxlength="6" @keyup.enter="submit" />
    <n-input v-else v-model:value="pw" type="password" show-password-on="click" placeholder="当前登录密码" @keyup.enter="submit" />
  </n-modal>
</template>

<script setup lang="ts">
import { ref } from 'vue'
import { NModal, NInput, useMessage } from 'naive-ui'
import { onStepUp, api } from '../api/http'
import { useAuth } from '../store'

const auth = useAuth()
const msg = useMessage()
const show = ref(false)
const otp = ref(''), pw = ref('')
let resolver: ((ok: boolean) => void) | null = null

onStepUp(() => new Promise<boolean>(res => { otp.value = ''; pw.value = ''; resolver = res; show.value = true }))

async function submit() {
  try {
    const r = await api<{ token: string }>('POST', '/api/me/stepup', { otp: otp.value, password: pw.value }, false)
    auth.set(r.token)
    show.value = false
    resolver?.(true); resolver = null
    return true
  } catch (e: any) { msg.error(e.message); return false }
}
function cancel() { show.value = false; resolver?.(false); resolver = null }
</script>
