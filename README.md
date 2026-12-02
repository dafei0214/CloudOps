# CloudOps · 云服务器运维平台

面向几十台规模、Linux / Windows 混合云服务器的轻量级自托管运维平台。在一个 Web 控制台里完成**实时监控、账号托管、一键免登录（SSH / RDP / 宝塔）、Windows 桌面监看与接管、审计录像和告警**；并借鉴宝塔面板，提供跨服务器的**文件 / 进程 / 服务 / Docker / 防火墙管理、计划任务与备份、站点监控**——不用逐台登录宝塔。

- 后端：Go 单体服务（一个二进制，内嵌 Web 控制台）
- 前端：Vue 3 + TypeScript + Naive UI + xterm.js + ECharts + guacamole-common-js
- Agent：Go，同一套代码编译 Linux（amd64 / arm64 / 386）和 Windows（amd64 / 386）
- 协议：RDP 走 Apache Guacamole `guacd`；SSH 由服务端直连代理；桌面监看走自研 Agent

整体规划、架构和技术选型见[设计文档](https://claude.ai/artifact/88V1LroJ4uTcwE7cFqFzh6)，设计与代码的对照见 [docs/design.md](docs/design.md)。
界面逐页说明见[高保真原型](https://claude.ai/artifact/8d1zPeRcnXU54Jd9fhXNab)（截图与生成脚本在 [docs/prototype](docs/prototype)），部署与日常操作见[运维操作手册](https://claude.ai/artifact/4mrFR5UtU7hccQM4ixEDUP)（离线版 [Word](docs/manual/CloudOps-运维操作手册.docx) / [PDF](docs/manual/CloudOps-运维操作手册.pdf)）。

| 总览大屏 | 服务器详情 |
| --- | --- |
| ![](docs/screenshots/dashboard.png) | ![](docs/screenshots/server-detail.png) |
| **Web SSH（高危命令拦截）** | **Web RDP（guacd）** |
| ![](docs/screenshots/web-ssh.png) | ![](docs/screenshots/web-rdp.png) |
| **文件管理（在线编辑、上传下载、压缩解压）** | **安全：防火墙规则 + SSH 登录日志一键封禁** |
| ![](docs/screenshots/files.png) | ![](docs/screenshots/security.png) |
| **计划任务（脚本、目录 / MySQL 备份、访问 URL）** | **站点监控（HTTP / TCP、SSL 证书到期）** |
| ![](docs/screenshots/cron.png) | ![](docs/screenshots/probes.png) |
| **在线会话（实时监看、一键阻断）** | **批量执行：脚本库、文件分发、执行历史** |
| ![](docs/screenshots/live-sessions.png) | ![](docs/screenshots/batch-scripts.png) |
| **临时访问申请与审批** | **告警认领与静默窗口** |
| ![](docs/screenshots/access-admin.png) | ![](docs/screenshots/alerts-ack.png) |

---

## 功能

| 模块 | 能力 |
| --- | --- |
| 总览大屏 | 在线 / 离线 / 告警 / 到期统计、主机卡片墙（CPU / 内存 / 磁盘 / 带宽实时条）、最近告警与会话，5 秒刷新 |
| 实时监控 | Agent 每 5 秒上报 CPU、负载、内存、Swap、各分区、磁盘 IO、网卡流量、TCP 连接、进程 Top10、服务状态；实时 1 小时曲线 + 24h / 7d / 30d 历史；历史曲线（1 小时–30 天）按时间段聚合为平均值，并单独画出 **CPU 峰值**，长时间范围也不会漏掉短时尖峰 |
| 资产管理 | 服务器台账（云厂商、区域、配置、到期日、负责人、分组、标签），一行命令安装 Agent 并自动注册与采集系统信息 |
| 应用系统 | 登记宝塔面板、Web 系统、数据库等应用及其所在服务器 |
| 账号保险箱 | SSH 密码 / 私钥、RDP、宝塔账号与 API 密钥、数据库、业务系统账号；AES-256-GCM 信封加密；查看明文需二次验证并审计；连通性测试；SSH / RDP 账号**自动改密** |
| 一键免登录 | **Web SSH**（xterm.js）、**Web RDP**（guacd）、**本地 RDP**（Windows 客户端 `cloudops-client.exe` 调起 mstsc，经平台中继，可多屏 / 剪贴板 / 本地驱动器）、**宝塔面板**（API 生成一次性临时登录链接）；凭据只在服务端解密，浏览器拿不到明文 |
| Agent 隧道 | SSH / RDP 可经 Agent 反向隧道连接被管机的本机端口，**被管服务器无需对平台开放 22 / 3389**；每台可选「自动 / 仅隧道 / 直连」 |
| Windows 桌面监看 | Agent 在用户会话里采集控制台画面，**不挤掉已登录用户**；只看 / 接管两种模式（接管需二次验证）；多人同看；Ctrl+Alt+Del、发送中文文本、画质调节、截图 |
| 批量执行 | 多台服务器并发执行 Shell / PowerShell；**脚本库**（分类、`{{参数}}` 占位、按系统过滤，内置常用排查 / 维护脚本）；**文件分发**（一次上传推送到多台的同一路径，自动建目录，可附带分发后命令）；**执行历史**（每台的退出码与输出留存，可回看） |
| 服务器管理（宝塔式） | 服务器详情页的「文件 / 进程 / 服务 / Docker / 安全」标签，Linux 与 Windows 通用：**文件**浏览、在线编辑（自动识别 GBK，保存前检查是否被他人修改）、上传下载（大文件流式传输）、新建 / 重命名 / 删除（系统目录受保护）、权限与所有者、zip / tar.gz 压缩解压；**进程**列表与结束进程；**服务**启停、重启、开机启动（systemd / Windows 服务）；**Docker** 容器启停、资源占用与日志；**防火墙**（firewalld / ufw / iptables / Windows 防火墙）放行端口、按 IP 封禁或放行；**登录日志**（SSH / RDP）统计失败最多的来源 IP，一键封禁 |
| 计划任务 | 宝塔式周期选择（每天 / 每周 / 每月 / 每 N 分钟…或 cron 表达式），任务类型：Shell 脚本（多台并发）、备份目录、备份 MySQL（mysqldump，密码不进进程列表）、访问 URL；按份数自动清理旧备份；执行记录与完整输出；失败告警；可设置执行时区 |
| 站点监控 | HTTP / HTTPS / TCP 可用性，期望状态码与页面关键字，响应时间曲线与 24 小时可用率；**SSL 证书到期提醒**（证书无效时给出具体原因）；连续 2 次失败告警、恢复通知 |
| 告警中心 | 离线、CPU、内存、磁盘、负载、到期天数规则，持续时长判定，自动恢复；站点不可用、证书到期、计划任务失败也会通知；企业微信 / 钉钉 / 飞书 / Webhook；**进程未运行**、**端口未监听**告警（Agent 每 30 秒检查）；**静默窗口**（发版 / 维护期间照常记录但不通知）；告警**认领**并填写处理说明 |
| 审计 | 登录、凭据查看、连接、执行、配置变更全部记录；SSH 命令记录 + 高危命令拦截（如 `rm -rf /`、`mkfs`）+ 会话录像回放；RDP 会话录像（guacd）；会话记录与操作日志**服务端分页**、按日期 / 用户 / 服务器 / IP / 命令筛选，**导出 CSV**；**数据保留**：审计日志默认 365 天、会话录像默认 180 天，可在系统设置调整（0 为永久） |
| 在线会话 | 实时列出正在进行的 SSH / RDP / 本地 RDP / 桌面会话；审计员可**实时只读监看** SSH 终端（含最近输出回放）；管理员可**一键阻断**并填写原因，对方立即看到中断提示；监看与阻断均写入审计 |
| 用户权限 | 超级管理员 / 运维工程师 / 只读观察者 / 审计员；运维人员可按服务器授权，并可单独授予「高权限运维」（服务器管理）；TOTP 两步验证；登录失败锁定 |
| 临时访问审批 | 运维人员按服务器申请 1–72 小时访问并写明原因，管理员批准（可调整时长）或驳回，通知渠道同步提醒；到期或被收回时权限立即失效，**正在进行的会话自动结束**；管理员不能审批自己的申请 |
| API 令牌 | 个人访问令牌（`Authorization: Bearer cop_…`）供脚本 / CI / 监控系统调用，可设只读、有效期与来源 IP；只存哈希；令牌无法做需要二次验证的操作，也不能管理账号与令牌；管理员可查看和吊销全部令牌 |
| 系统设置 | 平台名称、时区、会话时长、上传大小上限、默认备份目录、**控制台访问 IP 白名单** |
| 平台自备份 | 每天定时生成数据库一致性快照（gzip，默认保留 7 份），也可手动备份、下载（需二次验证）；PostgreSQL 部署请用 pg_dump |
| Agent 一键升级 | 服务器列表一键批量升级所有旧版 Agent（SHA-256 校验后自动替换并重启），也可在单台详情页升级 |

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

## 升级到 v0.4

1. 更新平台后数据库自动迁移，脚本库会写入几个示例脚本。
2. 在「服务器」中一键升级 Agent 到 0.4.0：**进程 / 端口告警**依赖新版 Agent，旧版 Agent 上这类规则不会触发。
3. 平台自备份默认每天 03:00 开启（SQLite 部署），备份在 `data/backups/`；请另外离线保存 `data/master.key`。
4. 「用户与权限」里给运维人员的长期授权不受影响；临时访问审批产生的授权单独管理，不会被「设置授权」覆盖。

## 从 v0.1 / v0.2 升级到 v0.3

1. 按原方式更新平台（`git pull && docker compose up -d --build`），数据库会自动迁移。
2. 打开「服务器」：在线的旧版 Agent 会标记「旧」，点右上角 **「升级 Agent（N 台）」** 一次升级全部。平台下发安装包与 SHA-256，Agent 校验后替换自身并由 systemd / Windows 服务管理器拉起，约 10 秒后重新上线。旧版 Agent 不认识新协议，平台会改用它支持的命令通道执行升级脚本，无需登录服务器。
3. 文件、进程、服务、Docker、安全标签需要 Agent 0.3.0 以上；未升级时这些标签会提示升级。
4. 运维工程师默认不能使用服务器管理，需要在「用户与权限」里单独打开「高权限运维」。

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

## 本地 RDP 客户端（Windows）

1. 服务器详情页或保险箱 RDP 账号旁点击「本地 RDP」，首次会提示下载 `cloudops-client.exe`，双击运行一次即完成注册（写入当前用户的 `cloudops://` 协议，无需管理员权限）。
2. 之后点击即调起系统自带的远程桌面连接（mstsc）。客户端在本机 `127.x.x.x` 随机端口开一个中继，经平台 WebSocket（必要时再经 Agent 隧道）连到目标机，**被管机无需对外开放 3389**。
3. 每次连接使用一次性 ticket 换取 12 小时有效的中继令牌；关闭远程桌面窗口即吊销。管理员在「在线会话」中阻断后，令牌立即失效。
4. 首次打开某个平台地址时会询问是否信任；信任列表保存在 `%APPDATA%\CloudOps\client.json`。

> 取舍：为了让 mstsc 免输密码，RDP 密码会在连接期间写入本机 Windows 凭据管理器（`TERMSRV/<中继地址>`），断开后删除。对密码不能落到办公电脑的服务器，请继续使用 Web RDP。

## 安全要点

平台已内置：会话令牌可吊销（改密、禁用、「退出所有设备」立即失效）、登录按 IP 限速 + 按账号锁定、MFA 与高危操作二次验证、SSH 主机指纹首次记录后校验（防中间人）、一次性连接 ticket、注册码哈希存储且原子消费、Agent 密钥常量时间比对、仅信任反向代理的 `X-Forwarded-For`、CSP 等安全响应头。部署时还需注意：

- 主密钥在 `data/master.key`，**务必单独离线备份**：丢失主密钥 = 所有托管凭据无法解密。数据库备份里只有密文。
- 控制台只对外暴露 443；建议在 Caddyfile 中限制来源 IP，或只通过 VPN 访问。
- 所有用户开启 MFA；查看明文、删除、改密、接管桌面，以及**服务器管理中的所有写操作**（改文件、结束进程、启停服务、改防火墙、升级 Agent）都需要 10 分钟内的二次验证，并写入审计。
- 服务器管理等同 root / 管理员权限：只授予需要的运维人员「高权限运维」。
- 「系统设置 → 控制台访问 IP 白名单」可把控制台限制为办公网 / VPN 出口；Agent 连接不受影响。保存时会拒绝不包含你当前 IP 的列表；万一被锁，在平台服务器上以 `CLOUDOPS_RESET_ALLOWLIST=1` 启动一次即可清空。
- 防火墙规则永远不会封禁平台自身和当前操作者的 IP；通过直连 SSH / RDP 管理的服务器，其 22 / 3389 放行规则不能在平台上删除（切换为 Agent 隧道后可以）。
- 已接入 Agent 的服务器可在安全组中**关闭 22 / 3389 的公网入站**，平台经 Agent 隧道访问；宝塔 API 只对平台 IP 放行。
- API 令牌等同账号本人：优先创建只读令牌、设置有效期并限制来源 IP；离职或泄露时在「系统设置 → API 令牌」吊销。改密码和「退出所有设备」不会吊销 API 令牌，禁用账号会让其全部失效。
- 平台备份包含全部账号、服务器与审计数据（凭据为密文），下载需二次验证；备份与 master.key 应分开保存。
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
  internal/cron         计划任务调度与执行记录
  internal/probe        站点监控（HTTP / TCP / SSL）
  internal/settings     系统设置与控制台 IP 白名单
  internal/agent        Agent 实现（采集、执行、文件 / 进程 / 服务 / Docker / 防火墙 / 登录日志操作、自升级、桌面采集）
  web/                  内嵌的前端产物
web/                    Vue 3 控制台源码
deploy/                 Caddyfile、.env 示例、systemd 单元
docs/                   设计文档、原型截图与生成脚本（prototype/）、操作手册离线版（manual/）
```

## 当前版本的边界与后续计划

当前版本（v0.3）已实现设计文档中的 M1、M2 和 M3 的核心部分，并加入宝塔式服务器管理、计划任务与站点监控。与设计文档相比的差异和待办：

- **桌面监看编码**：目前是 GDI 采集 + JPEG 帧 + WebSocket 中继，部署最简单，带宽略高；计划升级为 DXGI 采集 + H.264 + WebRTC（设计 §6.2）。目前只采集主显示器。
- **监控存储**：历史曲线存在业务库（30 秒降采样，默认保留 30 天）。规模扩大后可接 VictoriaMetrics。
- **Windows 客户端**：目前只做本地 RDP 调起（`cloudops-client.exe`）；完整桌面客户端（Tauri）尚未开发，Web 控制台已覆盖全部操作。
- **命令审计**：基于输入行解析，Tab 补全或历史命令的改动可能记录不全；完整输出始终有录像。
- **RDP 录像**：已由 guacd 保存，暂未提供网页回放（可用 `guacenc` 转为视频）。
- **业务系统免登录**：Web 系统目前只打开入口地址，表单代填 / SSO 待做。
- **服务器管理**：在线编辑限 2 MB 以内的文本文件，目录需先压缩再下载；服务管理需要 systemd（CentOS 7+、Ubuntu 16.04+、Debian 8+）；iptables 后端的规则重启后失效（建议启用 firewalld 或 ufw）；Windows 防火墙只列出平台创建的规则。
- **备份**：MySQL 备份依赖目标服务器上的 `mysqldump`；PostgreSQL 等可先用「Shell 脚本」任务实现。备份保存在服务器本地，异地存储（对象存储）待做。
- **Windows Agent 的新功能**（文件、服务、防火墙、登录日志、自升级）和 **cloudops-client.exe 的 Windows 部分**（凭据写入、mstsc 调起、协议注册）已交叉编译和单元测试，中继链路已对 xrdp 实测，但尚未在真实 Windows 主机上验证，首次使用请先在一台测试机上确认。
- **实时监看**：目前支持 SSH；RDP / 桌面会话可在列表中查看和阻断，监看请使用桌面「只看」模式。
- 网站 / FTP / 数据库等宝塔核心功能不重复实现：直接用「进入宝塔」免登录管理。
