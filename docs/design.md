# CloudOps 设计文档

完整的《整体规划设计与技术选型》（架构图、开源方案对比、关键流程、数据模型、安全设计、技术选型表、实施路线与风险）在线维护：

**https://claude.ai/artifact/88V1LroJ4uTcwE7cFqFzh6**

本文件记录设计各章节在代码中的落地位置、与设计的差异，以及 v0.3 新增的宝塔式运维能力。

## 设计 → 代码对照

| 设计章节 | 实现位置 | 状态 |
| --- | --- | --- |
| §3 总体架构：Go 单体 + guacd + Agent 主动外连 | `server/cmd/cloudops-server`、`docker-compose.yml` | 已实现 |
| §4.1 总览大屏 | `web/src/views/Dashboard.vue`、`api/h_servers.go#dashboard` | 已实现 |
| §4.2 实时监控（5 秒上报、历史曲线） | `internal/agent/collect.go`、`internal/hub/hub.go`、`views/ServerDetail.vue` | 已实现（历史存业务库，见差异） |
| §4.3 资产管理、Agent 一键安装 | `api/h_servers.go`、`api/h_agent.go`（`/install.sh`、`/install.ps1`） | 已实现 |
| §4.4 账号保险箱（信封加密、二次验证、改密） | `internal/vault`、`api/h_vault.go`、`views/Vault.vue` | 已实现 |
| §5.1 宝塔一键免登录（临时访问授权） | `internal/gateway/bt.go`、`api/h_connect.go#connectApp` | 已实现，接口路径需按面板版本确认 |
| §5.2 Web SSH（ticket、命令审计、高危拦截、录像） | `internal/gateway/ssh.go`、`views/Terminal.vue`、`views/Replay.vue` | 已实现，含主机指纹 TOFU |
| §5.2 经 Agent 反向隧道访问 SSH / RDP | `internal/api/tunnel.go`、`internal/agent/tunnel.go` | 已实现（v0.2） |
| §5.3 Web RDP（guacd） | `internal/gateway/guac.go`、`views/Rdp.vue` | 已实现 |
| §6.2 Windows 被控端 Agent（服务 + 会话内助手、采集、输入注入） | `internal/agent/desktop_windows.go`、`platform_windows.go` | 已实现（GDI + JPEG，见差异） |
| §6.3 Tauri 运维控制台客户端 | — | 未开发（设计中为可选） |
| §4.7 告警中心 | `internal/alert`、`views/Alerts.vue` | 已实现 |
| §4.7 拨测（站点监控：HTTP / TCP / SSL 证书） | `internal/probe`、`api/h_probe.go`、`views/Probes.vue` | 已实现（v0.3） |
| 宝塔式服务器管理：文件 / 进程 / 服务 / Docker / 防火墙 / 登录日志 | `internal/agent/ops*.go`、`fw_*.go`、`svc_*.go`、`login_*.go`、`archive.go`、`transfer.go`；`api/h_ops.go`；`components/server/*.vue` | 已实现（v0.3） |
| 计划任务（脚本、目录 / MySQL 备份、访问 URL） | `internal/cron`、`api/h_cron.go`、`views/CronTasks.vue` | 已实现（v0.3） |
| 系统设置、控制台 IP 白名单、时区 | `internal/settings`、`api/h_settings.go`、`views/Settings.vue` | 已实现（v0.3） |
| Agent 一键升级 | `internal/agent/upgrade.go`、`api/h_ops.go#upgradeOne` | 已实现（v0.3） |
| §4.8 审计、RBAC、MFA | `api/h_auth.go`、`api/h_connect.go`、`views/Audit.vue`、`views/Users.vue` | 已实现 |
| §8 安全设计 | 登录锁定 + IP 限速、MFA、step-up、令牌吊销、ticket 单次有效、凭据不出服务端、CSP、审计 | 已实现（mTLS、主密钥外置 KMS 待做） |

## v0.1 与设计的差异

| 设计 | v0.1 实际 | 原因 / 计划 |
| --- | --- | --- |
| 桌面：DXGI + H.264 + WebRTC | GDI 采集 + JPEG 帧 + WebSocket 中继 | 纯 Go、无 cgo，可直接交叉编译，云服务器无显卡也能用；后续按设计升级 |
| Agent 上报：gRPC over TLS | JSON over WebSocket（WSS） | 与桌面中继、命令通道复用同一连接，部署更简单 |
| 时序库：VictoriaMetrics | 业务库中的 30 秒降采样表 | 50 台以内足够；规模扩大后接 VictoriaMetrics |
| Redis | 进程内存（单实例） | 单机部署无需 Redis；多实例时再引入 |
| 业务数据库：PostgreSQL | 默认 SQLite，可切 PostgreSQL | 降低部署门槛 |

## v0.3：借鉴宝塔的服务器管理

**取舍。** 宝塔是单机面板；CloudOps 的价值在于跨 20+ 台服务器统一操作。因此只借鉴「需要跨机器统一管理」的功能（文件、进程、服务、Docker、防火墙、登录日志、计划任务、站点监控、面板设置），网站 / FTP / 数据库 / 软件商店这类强依赖单机环境的功能继续交给宝塔本身，通过「进入宝塔」免登录使用。所有功能都由 Agent 执行，Linux 与 Windows 共用一套界面。

**Agent 操作协议（`proto` 0.3.0）。**

- `op` / `op_result`：结构化操作，`{name, args}` → `{data | error}`，复用已有的 Agent WebSocket 连接。平台侧 `api/h_ops.go` 的 `opTable` 是可调用操作的白名单，并标注每个操作的超时、是否为写操作、审计动作名。
- `transfer`：文件上传 / 下载。Agent 主动连回 `/api/agent/tunnel?id=` 中继，流式传输，不经过内存整包；中继只接受目标服务器自己的 Agent 连接。
- Agent 低于 0.3.0 时，相关接口返回 409 并提示升级；旧 Agent 的升级通过它已支持的 `exec` 通道执行升级脚本完成。

**权限模型。**

- 新权限位「高权限运维」（`User.PrivOps`）：管理员默认拥有；运维工程师需单独授予，且仅限其可访问的服务器。
- 所有写操作需要 10 分钟内的二次验证（step-up），所有写操作和文件读取 / 下载都写审计。
- Agent 侧兜底：拒绝删除或重命名系统目录与 Agent 自身文件、拒绝结束 1 号进程和 Agent 自己、拒绝停止 / 禁用 Agent 服务、解压时防目录穿越、防火墙不允许封禁平台与操作者地址；命令一律以参数数组调用（不经过 shell），输入严格校验。

**计划任务与站点监控**运行在平台侧：调度器按「系统设置 → 时区」解析 cron 表达式（默认平台所在时区），到点后把任务下发给目标服务器的 Agent；站点监控由平台直接探测，连续 2 次失败或证书进入提醒期时生成告警事件，并复用告警中心的通知渠道。
