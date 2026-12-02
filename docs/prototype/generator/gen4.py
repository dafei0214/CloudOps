# v0.4 additions: 23 boards in two new pages (session control & v0.4 features),
# v0.4 sidebar hotspots, refreshed directory board, merged into canvas.json.
import json, sys
g3 = open("/home/claude/proto/gen3.py").read()
exec(g3[:g3.index('out = "/home/claude/proto/project/"')])  # S, S3, ALL, board3 helpers, U, PAGES_ALL ...

IDS = {"access": "0c0954f7a6cac702e223e4532e701912", "alerts": "7c24b3098e0d311deaee913132d94226", "alltokens": "56d8497ec652f9c5b47582b71b0b84ab",
       "apply": "ce80600ef38ac52a83cdda1c947fb1c6", "approve": "d737912f86a18ec70e10805fa6c337ca", "auditlog": "5aef5f6e35ae227f966ebbbcc2148d2b",
       "backup": "940881f6dda3ba155bef4f2b1d61b14a", "dist": "2a90bf991ee56048fc1b675e30c364ae", "execdetail": "c3fd30e9bb49fd3ae2ba15ad13265af8",
       "history": "d659c3ca7c3f2c74fe5a993291354588", "kill": "2293e26da01785203608c8cc9e5936fc", "live": "43c73c7401aa18e773a83185a4a7c135",
       "nativerdp": "1e7a29b24cdace411ad5214989a96f85", "rule": "111a774c4019cd4ce9567bcb20ec3c67", "runconfirm": "0e04dcf12b463f5bf207087c8008b0d7",
       "scriptedit": "3356313d636e2413640681bd3f95e9d2", "scripts": "c26d093b22c5e49d0d651d74640d6660", "sessions": "2849cff83c23865026989ac93c91acf9",
       "silences": "a9361b62bab04916c80edbf8f983ac8a", "silnew": "5ed50be9447d8600ddc899434e0b11b4", "tokennew": "dd377263ff73cc7f9dda4686817bd3f3",
       "tokens": "4ecdf57885edfbc7aa661f5ab67a8dae", "watch": "26415bb5f84cbc45146412483b25d6ff"}
for k, v in IDS.items():
    U["v4-" + k] = "/_blob/" + v
import os
BX = json.load(open(os.path.join(os.path.dirname(os.path.abspath(__file__)), "capture", "boxes-v04.json")))

def c(s, k, text, dx=0, dy=0):
    x, y, w, h = BX[s][k]
    return (x + dx, y + dy, text)
def hs(s, k, target, label):
    x, y, w, h = BX[s][k]
    return (x, y, w, h, target, label)

# v0.4 sidebar: 12 items, 48 px apart
NAV4 = [("总览大屏", "Dashboard"), ("服务器", "ServersUpgrade"), ("应用系统", "Apps"), ("站点监控", "Probes"), ("账号保险箱", "Vault"), ("批量执行", "BatchScripts"),
        ("计划任务", "CronTasks"), ("告警中心", "AlertsV4"), ("访问申请", "AccessAdmin"), ("会话与审计", "LiveSessions"), ("用户与权限", "UsersPriv"), ("系统设置", "SettingsBackup")]
NAV4 = [(l, t, 62 + 48 * i) for i, (l, t) in enumerate(NAV4)]

S4 = [
("LiveSessions", "在线会话", "control", "v4-live", "/#/audit → 在线会话", "实时列出正在进行的 SSH、Web RDP、本地 RDP 与桌面会话，审计员可监看，管理员可阻断。", True,
 [c("live", "tabs", "会话与审计的三个标签：在线会话 / 会话记录 / 操作日志"), c("live", "proto", "协议、用户、服务器、来源 IP、已持续时长、正在监看的人数"),
  c("live", "watch", "实时监看：只读打开该 SSH 终端，先回放最近输出"), c("live", "cmds", "查看该会话到目前为止执行过的命令"), c("live", "kill", "阻断：填写原因后立即结束会话")],
 [hs("live", "watch", "Watch", "实时监看"), hs("live", "kill", "KillSession", "阻断会话"), hs("live", "cmds", "Commands", "命令记录")],
 ["列表每 5 秒自动刷新。", "管理员和审计员可见；审计员只能监看，不能阻断。", "监看与阻断都写入操作日志（session_watch / session_kill）。"],
 [("Watch", "实时监看"), ("KillSession", "阻断会话"), ("SessionsFilter", "会话记录查询")]),
("Watch", "实时监看（只读）", "control", "v4-watch", "/#/watch/:id", "与操作者看到同样的终端画面，用于审计高危操作或远程协助。", False,
 [c("watch", "top", "会话信息：用户 → 服务器、会话编号、监看状态", 8, 8), c("watch", "term", "终端内容实时同步；监看人的键盘输入不会发送到服务器", 40, 360), c("watch", "kill", "管理员可在监看时直接阻断")],
 [hs("watch", "kill", "KillSession", "阻断会话")],
 ["打开时补放最近 64 KB 输出，中途加入也能看到上下文。", "目前支持 SSH；RDP / 桌面会话可在列表中阻断，画面请用桌面「只看」模式。"],
 [("LiveSessions", "返回在线会话"), ("Replay", "会话录像回放")]),
("KillSession", "阻断会话（弹窗）", "control", "v4-kill", "/#/audit → 在线会话 → 阻断", "发现违规或危险操作时立即中断对方的会话。", True,
 [c("kill", "dialog", "确认要阻断的用户与服务器"), c("kill", "reason", "原因会显示在对方屏幕上，并写入审计"), c("kill", "ok", "确认后连接立即关闭")],
 [hs("kill", "ok", "LiveSessions", "阻断")],
 ["对方终端显示「CloudOps: 会话已被管理员 X 中断：原因」。", "本地 RDP 会话被阻断后，客户端的中继令牌同时失效，无法重连。"],
 [("LiveSessions", "返回在线会话")]),
("SessionsFilter", "会话记录查询", "control", "v4-sessions", "/#/audit → 会话记录", "按时间、用户、服务器、IP 和执行过的命令查找历史会话，结果分页加载。", True,
 [c("sessions", "date", "日期范围"), c("sessions", "cmd", "按命令内容搜索：找出谁执行过 rm、systemctl stop 等"), c("sessions", "export", "导出当前筛选结果为 CSV（最多 50000 行）")],
 [],
 ["CSV 带 BOM，Excel 直接打开不乱码；以 = + - @ 开头的内容会加前缀，防止公式注入。", "导出操作本身记入审计。"],
 [("Replay", "录像回放"), ("Commands", "命令记录"), ("AuditFilter", "操作日志查询")]),
("AuditFilter", "操作日志查询", "control", "v4-auditlog", "/#/audit → 操作日志", "登录、查看凭据、连接、执行、配置变更等全部操作，可筛选与导出。", True,
 [c("auditlog", "filters", "日期、用户、来源 IP 筛选"), c("auditlog", "action", "按操作类型筛选，如 connect、credential、access、script"),
  c("auditlog", "kw", "在对象与详情中搜索关键词"), c("auditlog", "export", "导出 CSV")],
 [],
 ["服务端分页，数据量大时也不会卡顿。"],
 [("SessionsFilter", "会话记录查询"), ("LiveSessions", "在线会话")]),
("NativeRDP", "本地 RDP：首次安装客户端", "control", "v4-nativerdp", "/#/servers/:id → 本地 RDP", "用 Windows 自带的远程桌面连接打开服务器，支持多屏、剪贴板文件和本地驱动器映射。", True,
 [c("rdpbtn", "btn", "Windows 服务器工具栏的「本地 RDP」；保险箱的 RDP 账号旁也有"), c("nativerdp", "dl", "首次使用下载 cloudops-client.exe（无需管理员权限）"),
  c("nativerdp", "steps", "运行一次完成注册，之后点按钮即调起 mstsc", 0, 40), c("nativerdp", "go", "已安装后直接打开")],
 [hs("nativerdp", "go", "ServerDetailWin", "已安装，打开")],
 ["连接经平台中转（必要时经 Agent 隧道），被管机无需对外开放 3389。", "一次性 ticket 换取 12 小时中继令牌，关闭远程桌面即吊销。",
  "RDP 密码在连接期间暂存于本机 Windows 凭据管理器，断开后删除；不允许密码落到办公电脑时请用 Web RDP。"],
 [("WebRDP", "Web RDP"), ("LiveSessions", "在线会话")]),

("BatchScripts", "批量执行 · 脚本库", "v04", "v4-scripts", "/#/batch → 脚本库", "选好服务器，从脚本库挑脚本、填参数，一次在多台上执行并逐台查看结果。", True,
 [c("scripts", "servers", "勾选在线服务器，可按名称 / IP 过滤"), c("scripts", "pick", "按系统或分组一键全选"), c("scripts", "tabs", "命令 / 脚本库 / 文件分发 / 执行历史"),
  c("scripts", "table", "脚本列表：分类、适用系统、参数；点击选中"), c("scripts", "params", "填写 {{参数}}，原样替换到脚本中"), c("scripts", "run", "执行前会再确认一次"),
  c("scripts", "result", "执行结果按服务器分卡片，可只看失败")],
 [hs("scripts", "new", "ScriptEdit", "新建脚本"), hs("scripts", "run", "RunConfirm", "执行")],
 ["脚本只在对应系统（Linux sh / Windows PowerShell）的服务器上执行，其余显示「系统不匹配」。", "内置磁盘占用、端口占用、清理旧日志、系统概况等示例。", "仅管理员可用，每次执行写入审计和执行历史。"],
 [("ScriptEdit", "新建脚本"), ("FileDist", "文件分发"), ("ExecHistory", "执行历史")]),
("ScriptEdit", "新建 / 编辑脚本（弹窗）", "v04", "v4-scriptedit", "/#/batch → 脚本库 → 新建脚本", "把常用命令沉淀成脚本，团队共用。", True,
 [c("scriptedit", "os", "适用系统：Linux（sh）或 Windows（PowerShell）"), c("scriptedit", "content", "脚本内容；用 {{site}} 这样的占位声明参数，保存时自动识别"),
  c("scriptedit", "save", "保存（记录修改人，写入审计）")],
 [hs("scriptedit", "save", "BatchScripts", "保存")],
 ["「命令」标签里的命令可一键「存为脚本」。", "参数值不能包含换行，避免拼接出额外命令。"],
 [("BatchScripts", "返回脚本库")]),
("RunConfirm", "执行确认（弹窗）", "v04", "v4-runconfirm", "/#/batch → 执行", "批量操作前的最后一道确认，避免误点。", True,
 [c("runconfirm", "dialog", "确认要执行的脚本和服务器数量"), c("runconfirm", "ok", "确认执行")],
 [hs("runconfirm", "ok", "BatchScripts", "执行")],
 ["最多 20 台并发执行，单台超时按脚本设置（默认 60 秒）。"],
 [("BatchScripts", "返回脚本库")]),
("FileDist", "批量执行 · 文件分发", "v04", "v4-dist", "/#/batch → 文件分发", "一次上传，把安装包、配置文件推送到多台服务器的同一路径。", True,
 [c("dist", "file", "选择本地文件（大小上限同文件管理，默认 2048 MB）"), c("dist", "path", "目标完整路径（含文件名）；目录不存在会自动创建"),
  c("dist", "over", "已存在时覆盖：写入临时文件后原子替换"), c("dist", "after", "可选：分发成功后在该服务器上执行的命令，如重启服务"), c("dist", "go", "开始分发（需二次验证）")],
 [],
 ["平台先接收文件，再以最多 4 路并发推送，避免占满带宽。", "每台的写入结果与后续命令输出都记入执行历史。"],
 [("ExecHistory", "执行历史"), ("BatchScripts", "脚本库")]),
("ExecHistory", "批量执行 · 执行历史", "v04", "v4-history", "/#/batch → 执行历史", "所有批量命令、脚本、文件分发的记录，可回看每台的输出。", True,
 [c("history", "kind", "按类型筛选：命令 / 脚本 / 文件分发"), c("history", "row", "时间、内容、执行人"), c("history", "res", "成功台数或失败比例"), c("history", "detail", "查看详情")],
 [hs("history", "detail", "ExecDetail", "详情")],
 ["每台输出保留最后 32 KB；审计员也可查看。"],
 [("ExecDetail", "执行详情")]),
("ExecDetail", "执行详情（弹窗）", "v04", "v4-execdetail", "/#/batch → 执行历史 → 详情", "复盘某次批量操作在每台服务器上的结果。", True,
 [c("execdetail", "meta", "执行人、时间、总耗时"), c("execdetail", "cmd", "执行的命令或分发后命令"), (880, 650, "逐台的退出码、输出与错误（如服务器离线、不存在）")],
 [],
 [],
 [("ExecHistory", "返回执行历史")]),

("AlertsV4", "告警事件：认领与静默", "v04", "v4-alerts", "/#/alerts → 告警事件", "告警可以认领并写处理说明，团队知道谁在处理；维护期间的告警标记为「静默」。", True,
 [c("alerts", "unacked", "未认领：只看还没人处理的告警"), c("alerts", "silenced", "静默：维护窗口内触发，已记录但未通知"),
  c("alerts", "ackbtn", "认领并填写处理说明"), c("alerts", "silbtn", "一键为这台服务器 + 这条规则创建静默"), c("alerts", "acked", "认领人、时间与说明")],
 [hs("alerts", "silbtn", "SilenceNew", "静默"), (232, 76, 110, 42, "WatchRule", "告警规则")],
 ["同一告警只能被认领一次；认领写入审计。"],
 [("WatchRule", "进程 / 端口告警规则"), ("Silences", "静默窗口")]),
("WatchRule", "进程 / 端口告警规则（弹窗）", "v04", "v4-rule", "/#/alerts → 告警规则 → 编辑", "关键进程挂了、端口不再监听时立即告警，不必等到业务报错。", True,
 [c("rule", "metric", "指标选「进程未运行」或「端口未监听」"), c("rule", "target", "进程名或端口，多个用逗号分隔"),
  c("rule", "hint", "匹配规则：进程名精确匹配，含空格或路径时按命令行包含匹配"), c("rule", "save", "保存后约 30 秒内生效")],
 [hs("rule", "save", "AlertsV4", "保存")],
 ["需要 Agent 0.4.0 以上，在服务器列表一键升级即可。", "Agent 离线时这类告警保持原状态，离线由「服务器离线」规则负责。"],
 [("AlertsV4", "告警事件")]),
("Silences", "静默窗口", "v04", "v4-silences", "/#/alerts → 静默窗口", "发版、重启、机房维护期间不想被告警轰炸，但又要留下记录。", True,
 [c("silences", "note", "窗口内告警照常记录，不发送通知（含恢复通知）"), c("silences", "active", "状态：生效中 / 未开始 / 已结束"),
  c("silences", "end", "维护提前完成时可提前结束"), c("silences", "new", "新建静默")],
 [hs("silences", "new", "SilenceNew", "新建静默")],
 ["最长 31 天，必须填写原因。"],
 [("SilenceNew", "新建静默"), ("AlertsV4", "告警事件")]),
("SilenceNew", "新建静默窗口（弹窗）", "v04", "v4-silnew", "/#/alerts → 静默窗口 → 新建", "选择范围和时长，开始一个维护窗口。", True,
 [c("silnew", "reason", "原因，如版本号、变更单"), c("silnew", "servers", "服务器：留空表示全部"), c("silnew", "rules", "规则：留空表示全部"),
  c("silnew", "presets", "常用时长一键选择，也可自定义起止时间"), c("silnew", "go", "开始静默")],
 [hs("silnew", "go", "Silences", "开始静默")],
 [],
 [("Silences", "返回静默窗口")]),
("AccessApply", "申请临时访问（运维工程师）", "v04", "v4-apply", "/#/access（运维工程师）", "没有某台服务器权限时，在线申请临时访问，无需管理员改长期授权。", False,
 [c("apply", "menu", "运维工程师的菜单只显示被授权的功能"), c("apply", "servers", "选择服务器（已有权限的不可选）"), c("apply", "hours", "时长 1–72 小时"),
  c("apply", "reason", "写明工单号或要处理的问题"), c("apply", "submit", "提交后通知渠道提醒管理员"), c("apply", "mine", "我的申请：可撤回待审批的、提前归还已批准的")],
 [hs("apply", "submit", "AccessAdmin", "提交申请")],
 ["同时最多 5 个待审批申请。", "批准后获得 SSH / RDP / 桌面的连接权限，不含服务器管理等高权限操作。"],
 [("AccessAdmin", "管理员审批")]),
("AccessAdmin", "访问申请审批（管理员）", "v04", "v4-access", "/#/access（管理员）", "集中处理临时访问申请，到期自动回收。", True,
 [c("access", "nav", "菜单上的数字为待审批数量"), c("access", "filter", "全部 / 待审批 / 生效中"), c("access", "pending", "状态：待审批、生效中、已驳回、已撤回、已收回、已到期"),
  c("access", "approve", "批准或驳回"), c("access", "expired", "到期自动失效，正在进行的会话会被结束")],
 [hs("access", "approve", "AccessApprove", "批准")],
 ["管理员不能审批自己的申请。", "生效中的申请可「收回」：权限立即失效并断开对方会话。", "申请、审批、收回、到期全部写入审计。"],
 [("AccessApprove", "批准申请"), ("AccessApply", "运维人员视角")]),
("AccessApprove", "批准申请（弹窗）", "v04", "v4-approve", "/#/access → 批准", "核对服务器和原因，按需缩短授权时长。", True,
 [c("approve", "dialog", "申请的服务器与原因"), c("approve", "hours", "授权时长，可改短或改长（最长 72 小时）"), c("approve", "note", "备注会显示给申请人"), c("approve", "ok", "批准后立即生效")],
 [hs("approve", "ok", "AccessAdmin", "批准")],
 ["通知渠道会同步「已批准，可访问至 XX:XX」。"],
 [("AccessAdmin", "返回申请列表")]),
("ApiTokens", "API 令牌（个人）", "v04", "v4-tokens", "/#/profile → API 令牌", "给脚本、CI、监控系统调用 CloudOps API，不必共享账号密码。", True,
 [c("tokens", "card", "请求头 Authorization: Bearer cop_…，权限与本人账号相同", 0, 40), c("tokens", "create", "创建令牌"),
  c("tokens", "ro", "只读 / 读写"), c("tokens", "used", "最近使用时间与来源 IP"), c("tokens", "del", "删除后立即失效")],
 [hs("tokens", "create", "TokenCreate", "创建令牌")],
 ["令牌不能执行需要二次验证的操作，也不能修改密码、MFA 或管理令牌。", "改密码和「退出所有设备」不会吊销令牌；禁用账号会让其全部失效。"],
 [("TokenCreate", "创建令牌"), ("SettingsBackup", "管理员查看全部令牌")]),
("TokenCreate", "创建 API 令牌（弹窗）", "v04", "v4-tokennew", "/#/profile → API 令牌 → 创建", "按最小权限创建：能只读就只读，设有效期，限制来源。", True,
 [c("tokennew", "name", "名称：写明用途"), c("tokennew", "perm", "只读只能 GET，读写可执行修改"), c("tokennew", "days", "有效期：30 天 / 90 天 / 1 年 / 永不过期"),
  c("tokennew", "ips", "来源 IP：只允许这些网段使用"), c("tokennew", "go", "创建（需二次验证），令牌只显示一次")],
 [hs("tokennew", "go", "ApiTokens", "创建")],
 ["平台只保存令牌的哈希，丢失后只能删除重建。", "每个账号最多 20 个令牌。"],
 [("ApiTokens", "返回令牌列表")]),
("SettingsBackup", "系统设置 · 平台备份", "v04", "v4-backup", "/#/settings → 平台备份", "平台自己的数据也要备份：每天自动生成数据库快照，可下载到异地。", True,
 [c("backup", "auto", "自动备份时间与保留份数，随「保存设置」生效"), c("backup", "warn", "master.key 不在备份内，必须另行离线保存"),
  c("backup", "now", "立即备份"), c("backup", "row", "备份文件：时间与大小"), c("backup", "dl", "下载需二次验证；也可删除")],
 [],
 ["备份是 SQLite 一致性快照（gzip）；PostgreSQL 部署请用 pg_dump。", "恢复：停止平台 → 解压替换 data/cloudops.db（删除 -wal / -shm）→ 确认 master.key 一致 → 启动。"],
 [("AllTokens", "全部 API 令牌"), ("Settings", "其他系统设置")]),
("AllTokens", "系统设置 · 全部 API 令牌", "v04", "v4-alltokens", "/#/settings → API 令牌（全部用户）", "管理员统一查看所有人的令牌，离职或泄露时一键吊销。", True,
 [c("alltokens", "user", "创建人"), (690, 686, "权限、过期时间、最近使用时间与来源 IP"), c("alltokens", "del", "吊销")],
 [],
 ["吊销写入审计（api_token_revoke）。"],
 [("SettingsBackup", "平台备份"), ("ApiTokens", "个人令牌")]),
]

ALL4 = ALL + S4
V4 = {s[0] for s in S4}
NEW4 = [("control", "会话管控"), ("v04", "v0.4 新功能")]
PAGES4 = PAGES_ALL + NEW4
PAGE_TITLE.update({"control": "会话管控：在线会话、监看阻断、审计查询与本地 RDP", "v04": "v0.4：批量执行、告警增强、临时访问、API 令牌与平台备份"})
names = {s[0] for s in ALL4}
for s in S4:
    for h_ in s[8]:
        assert h_[4] in names, (s[0], h_)
    for t, _ in s[10]:
        assert t in names, (s[0], t)
    for cx, cy, _ in s[7]:
        assert 0 <= cx <= W and 0 <= cy <= H, (s[0], cx, cy)
for _, t, _ in NAV4:
    assert t in names, t

# board3 picks NAV3 for v0.3 boards; route v0.4 boards to NAV4
_nav3 = NAV3
def board4(s, idx, total):
    global NAV3, V3
    if s[0] in V4:
        NAV3, V3 = NAV4, V3 | {s[0]}
    try:
        return board3(s, idx, total)
    finally:
        NAV3 = _nav3
        V3 = {x[0] for x in S3}

def main_board4():
    cols = []
    for pid, _ in PAGES4:
        items = [s for s in ALL4 if s[2] == pid]
        ver = "v0.4" if pid in dict(NEW4) else "v0.3" if pid in dict(NEWPAGES) else ""
        chips = "".join(f'<a class="rel" href="{s[0]}.dc.html" style="display:block;font-size:12px;line-height:1.3;color:#1F2328;text-decoration:none;border:1px solid #DDD8CC;background:#FFFFFF;border-radius:6px;padding:5px 7px">{E(s[1])}</a>' for s in items)
        tag = f'<span style="font-size:11px;font-weight:700;color:#FFFFFF;background:{ACC};border-radius:4px;padding:1px 6px;margin-left:6px;vertical-align:2px">{ver}</span>' if ver else ""
        cols.append(f'<div style="display:flex;flex-direction:column;gap:5px;min-width:0"><div style="font-size:13px;font-weight:700;color:{ACC};padding-bottom:4px;border-bottom:2px solid {ACC};line-height:1.35">{E(PAGE_TITLE[pid].split("：")[0])}{tag}</div>{chips}</div>')
    body = f'''<div style="width:{W+P}px;height:{H}px;box-sizing:border-box;padding:48px 56px;background:#F7F6F2;color:#1F2328;display:flex;flex-direction:column;gap:20px">
<div style="display:flex;align-items:center;gap:16px">
<svg width="52" height="52" viewBox="0 0 32 32" aria-hidden="true"><rect width="32" height="32" rx="8" fill="#18A058"/><path d="M8 20l5-8 4 6 3-4 4 6" stroke="#FFFFFF" stroke-width="2.5" fill="none" stroke-linecap="round" stroke-linejoin="round"/></svg>
<div><h1 style="margin:0;font-size:38px;line-height:1.15">CloudOps 云服务器运维平台 · 高保真原型</h1>
<div style="font-size:16px;color:#5B5348;margin-top:6px">{len(ALL4)} 个界面 · {len(PAGES4)} 个模块 · 全部截取自可运行系统（演示数据）：前 6 个模块为 v0.2 界面，标 v0.3 / v0.4 的为后续新增</div></div></div>
<div style="display:flex;gap:28px;font-size:14px;color:#3A342C;line-height:1.5">
<div style="display:flex;gap:8px;align-items:center"><div style="width:22px;height:22px;border-radius:11px;background:{ACC};color:#FFFFFF;font-size:12px;font-weight:700;display:flex;align-items:center;justify-content:center">1</div>编号标注，对应右侧说明</div>
<div style="display:flex;gap:8px;align-items:center"><div style="width:30px;height:18px;border-radius:4px;outline:2px solid #F59E0B;background:rgba(245,158,11,.14)"></div>可点击热区（Play 模式下悬停高亮）</div>
<div>点击下方任意界面进入；在 Play 模式中可通过左侧菜单与按钮在界面间跳转</div></div>
<div style="display:grid;grid-template-columns:repeat({len(PAGES4)},minmax(0,1fr));gap:12px;flex:1;min-height:0">{"".join(cols)}</div>
</div>'''
    return doc("CloudOps 高保真原型 · 目录", body)

out = "/home/claude/proto/project/"
open(out + "Main.dc.html", "w").write(main_board4())
n = len(ALL4)
for i, s in enumerate(ALL4, 1):
    open(out + f"{s[0]}.dc.html", "w").write(board4(s, i, n))

canvas = json.load(open(sys.argv[1]))
have = {p["id"] for p in canvas["pages"]}
canvas["pages"] += [{"id": p, "name": nm} for p, nm in NEW4 if p not in have]
for pid, _ in NEW4:
    items = [s for s in S4 if s[2] == pid]
    for k, s in enumerate(items):
        key = f"{s[0]}.dc.html"
        col, row = k % 2, k // 2
        canvas["boards"][key] = {"x": col * (W + P + 80), "y": row * (H + 160), "w": W + P, "h": H, "title": s[1], "page": pid, "is_interactive": True}
        if key not in canvas["order"]:
            canvas["order"].append(key)
    canvas["notes"][f"t-{pid}"] = {"x": 0, "y": -300, "text": PAGE_TITLE[pid], "kind": "title1", "maxW": 2 * (W + P) + 80, "page": pid}
json.dump(canvas, open(out + "canvas.json", "w"), ensure_ascii=False, indent=1)
print(n, "boards;", len(canvas["boards"]), "in index;", [p["id"] for p in canvas["pages"]])
