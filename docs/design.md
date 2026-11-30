# CloudOps 设计文档

完整的《整体规划设计与技术选型》（架构图、开源方案对比、关键流程、数据模型、安全设计、技术选型表、实施路线与风险）在线维护：

**https://claude.ai/artifact/88V1LroJ4uTcwE7cFqFzh6**

本文件记录设计各章节在代码中的落地位置，以及 v0.1 与设计的差异。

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
| §4.7 告警中心 | `internal/alert`、`views/Alerts.vue` | 已实现（拨测未做） |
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
