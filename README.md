# CloudOps · 云服务器运维平台

面向几十台规模、Linux / Windows 混合云服务器的轻量级自托管运维平台。在一个 Web 控制台里完成**实时监控、账号托管、一键免登录（SSH / RDP / 宝塔）、Windows 桌面监看与接管、审计录像和告警**。

- 后端：Go 单体服务（一个二进制，内嵌 Web 控制台）
- 前端：Vue 3 + TypeScript + Naive UI + xterm.js + ECharts + guacamole-common-js
- Agent：Go，同一套代码编译 Linux（amd64 / arm64 / 386）和 Windows（amd64 / 386）
- 协议：RDP 走 Apache Guacamole `guacd`；SSH 由服务端直连代理；桌面监看走自研 Agent

整体规划、架构和技术选型见[设计文档](https://claude.ai/artifact/88V1LroJ4uTcwE7cFqFzh6)，设计与代码的对照见 [docs/design.md](docs/design.md)。

| 总览大屏 | 服务器详情 |
| --- | --- |
| ![](docs/screenshots/dashboard.png) | ![](docs/screenshots/server-detail.png) |
| **Web SSH（高危命令拦截）** | **Web RDP（guacd）** |
| ![](docs/screenshots/web-ssh.png) | ![](docs/screenshots/web-rdp.png) |

---

## 功能

| 模块 | 能力 |
| --- | --- |
| 总览大屏 | 在线 / 离线 / 告警 / 到期统计、主机卡片墙（CPU / 内存 / 磁盘 / 带宽实时条）、最近告警与会话，5 秒刷新 |
| 实时监控 | Agent 每 5 秒上报 CPU、负载、内存、Swap、各分区、磁盘 IO、网卡流量、TCP 连接、进程 Top10、服务状态；实时 1 小时曲线 + 24h / 7d / 30d 历史 |
| 资产管理 | 服务器台账（云厂商、区域、配置、到期日、负责人、分组、标签），一行命令安装 Agent 并自动注册与采集系统信息 |
| 应用系统 | 登记宝塔面板、Web 系统、数据库等应用及其所在服务器 |
| 账号保险箱 | SSH 密码 / 私钥、RDP、宝塔账号与 API 密钥、数据库、业务系统账号；AES-256-GCM 信封加密；查看明文需二次验证并审计；连通性测试；SSH / RDP 账号**自动改密** |
| 一键免登录 | **Web SSH**（xterm.js）、**Web RDP**（guacd）、**宝塔面板**（API 生成一次性临时登录链接）；凭据只在服务端解密，浏览器拿不到明文 |
| Agent 隧道 | SSH / RDP 可经 Agent 反向隧道连接被管机的本机端口，**被管服务器无需对平台开放 22 / 3389**；每台可选「自动 / 仅隧道 / 直连」 |
| Windows 桌面监看 | Agent 在用户会话里采集控制台画面，**不挤掉已登录用户**；只看 / 接管两种模式（接管需二次验证）；多人同看；Ctrl+Alt+Del、发送中文文本、画质调节、截图 |
| 批量命令 | 通过 Agent 在多台服务器并发执行 Shell / PowerShell，结果逐台展示 |
| 告警中心 | 离线、CPU、内存、磁盘、负载、到期天数规则，持续时长判定，自动恢复；企业微信 / 钉钉 / 飞书 / Webhook 通知 |
| 审计 | 登录、凭据查看、连接、执行、配置变更全部记录；SSH 命令记录 + 高危命令拦截（如 `rm -rf /`、`mkfs`）+ 会话录像回放；RDP 会话录像（guacd） |
| 用户权限 | 超级管理员 / 运维工程师 / 只读观察者 / 审计员；运维人员可按服务器授权；TOTP 两步验证；登录失败锁定 |

## 架构

```
浏览器 / 控制台 ──HTTPS/WSS──▶ Caddy ──▶ CloudOps Server (Go) ──▶ PostgreSQL 或 SQLite
                                         │  ├─ SSH 代理 ──────────────▶ Linux sshd :22
                                         │  ├─ guacd ─────────────────▶ Windows RDP :3389
                                         │  └─ 宝塔 API ──────────────▶ 宝塔面板
                                         ▲
             cloudops-agent（Linux / Windows）主动外连：监控上报、命令、桌面画面
```

被管服务器**不需要开放任何入站端口**：Agent 主动连接平台，SSH / RDP 默认经 Agent 隧道转到被管机的 `127.0.0.1:22 / 3389`（Agent 离线时回退为直连 IP）。

## 快速开始（Docker Compose）

准备一台 Linux 服务器（建议 4 核 8G），把域名解析到它，然后：

```bash
git clone https://github.com/dafei0214/CloudOps.git && cd CloudOps
cp deploy/.env.example .env
vi .env              # 填 CLOUDOPS_DOMAIN、CLOUDOPS_PUBLIC_URL、CLOUDOPS_ADMIN_PASSWORD
docker compose up -d --build
```

打开 `https://你的域名`，用管理员账号登录，然后：

1. **个人设置 → 两步验证**：先给管理员开启 MFA。
2. **服务器 → 安装 Agent**：复制命令到目标服务器执行。
   - Linux（root）：`curl -fsSL "https://ops.example.com/install.sh?token=…" | sudo bash`
   - Windows（管理员 PowerShell）：`powershell -ExecutionPolicy Bypass -Command "iwr -useb 'https://ops.example.com/install.ps1?token=…' | iex"`
3. **账号保险箱**：录入 SSH / RDP 账号，绑定到服务器；之后在服务器列表点「SSH」「RDP」「桌面」即可一键进入。
4. **应用系统**：登记宝塔面板，再到保险箱给它添加「宝塔 API 密钥」。
5. **告警中心 → 通知渠道**：添加企业微信 / 钉钉 / 飞书机器人。默认已内置 5 条告警规则。

如果没设置 `CLOUDOPS_ADMIN_PASSWORD`，首次启动会生成随机密码并打印在日志里：`docker compose logs server | grep "initial admin"`。

### 不用 Docker

```bash
make            # 需要 Go 1.26+、Node 22+；产物在 dist/
sudo mkdir -p /opt/cloudops/data/agents
sudo cp dist/cloudops-server /opt/cloudops/ && sudo cp dist/agents/* /opt/cloudops/data/agents/
sudo cp deploy/cloudops-server.service /etc/systemd/system/ && sudo systemctl enable --now cloudops-server
```

需要 Web RDP 时另行运行 guacd（`docker run -d -p 127.0.0.1:4822:4822 guacamole/guacd:1.6.0` 或系统包），并设置 `CLOUDOPS_GUACD=127.0.0.1:4822`。

## 宝塔面板免登录配置

1. 宝塔 → 面板设置 → **API 接口**：开启，**IP 白名单只填平台服务器 IP**，复制接口密钥。
2. CloudOps → 应用系统：类型选「宝塔面板」，地址填 `https://面板IP:端口`（不含安全入口）。
3. 账号保险箱：添加「宝塔 API 密钥」，关联该应用，点「连通性测试」。
4. 之后点「免登录进入」：平台调用面板的**临时访问授权**接口，拿到一次性、1 小时内有效的登录链接并在新标签页打开。

> 临时授权接口的路径可能随宝塔版本变化。如果测试通过但免登录失败，在面板「安全设置 → 临时访问授权」里手动创建一次，用浏览器开发者工具抓取请求路径，补到 `server/internal/gateway/bt.go` 的 `candidates` 中。

## Windows 桌面监看说明

- Agent 以 LocalSystem 服务运行在 Session 0。请求桌面时，它在**当前活动会话**里以 SYSTEM 身份拉起 `cloudops-agent desktop` 助手进程（与 RustDesk / MeshCentral 思路相同），因此登录界面和 UAC 弹窗也能看到。
- 采集用 GDI，适配没有显卡的云服务器；只编码有变化的画面，静止时几乎不占带宽。
- 「只看」不会注入任何输入；「接管控制」需要二次验证，全部写入审计。
- 被控端有人在使用时，请提前告知对方。
- Agent 安装包建议做**代码签名**，否则可能被 Windows Defender 或云安全产品拦截。

## 安全要点

平台已内置：会话令牌可吊销（改密、禁用、「退出所有设备」立即失效）、登录按 IP 限速 + 按账号锁定、MFA 与高危操作二次验证、SSH 主机指纹首次记录后校验（防中间人）、一次性连接 ticket、注册码哈希存储且原子消费、Agent 密钥常量时间比对、仅信任反向代理的 `X-Forwarded-For`、CSP 等安全响应头。部署时还需注意：

- 主密钥在 `data/master.key`，**务必单独离线备份**：丢失主密钥 = 所有托管凭据无法解密。数据库备份里只有密文。
- 控制台只对外暴露 443；建议在 Caddyfile 中限制来源 IP，或只通过 VPN 访问。
- 所有用户开启 MFA；查看明文、删除、改密、接管桌面需要 10 分钟内的二次验证。
- 已接入 Agent 的服务器可在安全组中**关闭 22 / 3389 的公网入站**，平台经 Agent 隧道访问；宝塔 API 只对平台 IP 放行。
- 服务器重装后 SSH 指纹会变化，连接会被拒绝：确认无误后在「编辑服务器」中清除指纹即可。

## 本地开发

```bash
# 终端 1：后端（:8080）
cd server && CLOUDOPS_ADMIN_PASSWORD=Admin@12345 go run ./cmd/cloudops-server
# 终端 2：前端热更新（:5173，代理到 :8080）
cd web && npm install && npm run dev
# 本机跑一个 Agent
cd server && go run ./cmd/cloudops-agent register --server http://127.0.0.1:8080 --token <控制台生成的注册码>
CLOUDOPS_AGENT_CONFIG=/etc/cloudops/agent.json go run ./cmd/cloudops-agent run
# 测试
cd server && go test ./...
```

## 目录结构

```
server/
  cmd/cloudops-server   平台服务端入口
  cmd/cloudops-agent    Agent 入口（register / install / run / desktop）
  internal/api          HTTP 路由、鉴权、各业务接口
  internal/hub          Agent 连接管理、实时指标、命令 RPC、桌面流转发
  internal/gateway      SSH 代理与录像、guacd 协议、宝塔 API
  internal/vault        凭据信封加密
  internal/auth         密码、会话令牌、一次性 ticket、TOTP
  internal/alert        告警引擎与通知
  internal/agent        Agent 实现（采集、执行、systemd / Windows 服务、桌面采集）
  web/                  内嵌的前端产物
web/                    Vue 3 控制台源码
deploy/                 Caddyfile、.env 示例、systemd 单元
docs/                   设计文档
```

## 当前版本的边界与后续计划

当前版本（v0.1）已实现设计文档中的 M1、M2 和 M3 的核心部分。与设计文档相比的差异和待办：

- **桌面监看编码**：目前是 GDI 采集 + JPEG 帧 + WebSocket 中继，部署最简单，带宽略高；计划升级为 DXGI 采集 + H.264 + WebRTC（设计 §6.2）。目前只采集主显示器。
- **监控存储**：历史曲线存在业务库（30 秒降采样，默认保留 30 天）。规模扩大后可接 VictoriaMetrics。
- **Windows 控制台客户端（Tauri）**：设计中标为可选，尚未开发；Web 控制台已覆盖全部操作。
- **命令审计**：基于输入行解析，Tab 补全或历史命令的改动可能记录不全；完整输出始终有录像。
- **RDP 录像**：已由 guacd 保存，暂未提供网页回放（可用 `guacenc` 转为视频）。
- **业务系统免登录**：Web 系统目前只打开入口地址，表单代填 / SSO 待做。
- Web SFTP 文件管理、计划任务、拨测（HTTP / TCP / 证书）尚未实现。
