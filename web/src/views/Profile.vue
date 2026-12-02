<template>
  <div class="page" style="max-width:900px">
    <n-card title="修改密码" size="small">
      <n-form label-placement="left" label-width="90">
        <n-form-item label="原密码"><n-input v-model:value="pw.old" type="password" show-password-on="click" /></n-form-item>
        <n-form-item label="新密码"><n-input v-model:value="pw.new" type="password" show-password-on="click" placeholder="至少 8 位" /></n-form-item>
        <n-button type="primary" @click="changePw">保存</n-button>
      </n-form>
    </n-card>
    <n-card title="登录会话" size="small" style="margin-top:14px">
      <span class="muted">怀疑账号泄露时，可让该账号在所有浏览器和设备上的登录立即失效。</span>
      <n-popconfirm @positive-click="logoutAll"><template #trigger><n-button type="warning" secondary style="margin-left:12px">退出所有设备</n-button></template>确认让所有设备上的登录失效？</n-popconfirm>
    </n-card>
    <n-card title="两步验证（MFA / TOTP）" size="small" style="margin-top:14px">
      <template v-if="auth.user?.mfa_enabled"><n-tag type="success" :bordered="false">已开启</n-tag><span class="muted" style="margin-left:8px">登录与高危操作需要动态口令。丢失设备请联系管理员重置。</span></template>
      <template v-else>
        <p class="muted" style="margin-top:0">强烈建议开启。使用 Google Authenticator、Microsoft Authenticator、阿里云 / 腾讯身份验证器扫码。</p>
        <n-button v-if="!setup" type="primary" @click="startMfa">开始绑定</n-button>
        <div v-else style="display:flex;gap:20px;align-items:flex-start">
          <img :src="qr" width="180" height="180" style="background:#fff;border-radius:6px;padding:6px" />
          <div style="flex:1">
            <div class="muted">无法扫码时手动输入密钥：</div><div class="mono" style="margin:4px 0 12px;word-break:break-all">{{ setup.secret }}</div>
            <n-input v-model:value="otp" maxlength="6" placeholder="输入 App 中的 6 位数字" style="width:200px" />
            <n-button type="primary" style="margin-left:8px" @click="enableMfa">验证并开启</n-button>
          </div>
        </div>
      </template>
    </n-card>
    <api-tokens style="margin-top:14px" />
  </div>
</template>
<script setup lang="ts">
import { reactive, ref } from 'vue'
import QRCode from 'qrcode'
import { NCard, NForm, NFormItem, NInput, NButton, NTag, NPopconfirm, useMessage } from 'naive-ui'
import { post, get } from '../api/http'
import { useRouter } from 'vue-router'
import { useAuth } from '../store'
import ApiTokens from '../components/settings/ApiTokens.vue'
const auth = useAuth(), msg = useMessage(), router = useRouter()
const pw = reactive({ old: '', new: '' }), setup = ref<any>(null), qr = ref(''), otp = ref('')
async function changePw() {
  try { const r = await post('/api/me/password', pw); auth.set(r.token); msg.success('密码已修改，其他设备上的登录已失效'); pw.old = pw.new = '' } catch (e: any) { msg.error(e.message) }
}
async function logoutAll() { await post('/api/me/logout-all'); auth.logout(); router.push('/login') }
async function startMfa() { setup.value = await post('/api/me/mfa/setup'); qr.value = await QRCode.toDataURL(setup.value.url, { margin: 1, width: 180 }) }
async function enableMfa() {
  try { await post('/api/me/mfa/enable', { otp: otp.value }); const r = await get('/api/me'); auth.set(auth.token, r.user); setup.value = null; msg.success('MFA 已开启') } catch (e: any) { msg.error(e.message) }
}
</script>
