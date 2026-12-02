<template>
  <n-button :size="size" :secondary="secondary" @click="go">本地 RDP</n-button>
  <n-modal v-model:show="help" preset="card" title="用本机远程桌面客户端打开" style="width:560px">
    <p style="margin-top:0">「本地 RDP」用 Windows 自带的远程桌面连接（mstsc）打开服务器，画面和键盘体验更好。连接经平台中转（Agent 在线时走 Agent 隧道），服务器的 3389 端口无需对外开放，会话同样记入审计。</p>
    <p><b>首次使用需安装 CloudOps 客户端（仅 Windows，无需管理员权限）：</b></p>
    <ol style="padding-left:20px;line-height:1.8">
      <li><n-a :href="clientDownload" download>下载 cloudops-client.exe</n-a></li>
      <li>双击运行一次，或在命令行执行 <span class="mono">cloudops-client.exe install</span>，看到「已安装」提示即可</li>
      <li>回到这里点「已安装，打开」。浏览器询问是否打开 CloudOps 时选择允许</li>
    </ol>
    <p class="muted" style="font-size:12px">首次连接时客户端会询问是否信任本平台地址。账号密码只在连接期间临时存入 Windows 凭据管理器，远程桌面关闭后自动删除。</p>
    <template #footer><div style="text-align:right"><n-button @click="help = false">取消</n-button> <n-button type="primary" @click="installed">已安装，打开</n-button></div></template>
  </n-modal>
</template>

<script setup lang="ts">
import { ref } from 'vue'
import { NA, NButton, NModal, useMessage } from 'naive-ui'
import { openNativeRDP, clientDownload, clientInstalled, markClientInstalled } from '../api/connect'

const props = withDefaults(defineProps<{ serverId: number; credentialId?: number; size?: 'tiny' | 'small' | 'medium'; secondary?: boolean }>(), { size: 'medium', secondary: false })
const msg = useMessage(), help = ref(false)
async function go() {
  if (!clientInstalled()) { help.value = true; return }
  try {
    await openNativeRDP(props.serverId, props.credentialId)
    msg.info('正在打开远程桌面…若没有反应，请确认已安装 CloudOps 客户端', { duration: 6000 })
  } catch (e: any) { msg.error(e.message) }
}
function installed() { markClientInstalled(); help.value = false; go() }
</script>
