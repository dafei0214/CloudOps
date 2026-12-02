# v0.3 additions to the CloudOps prototype canvas: 22 new artboards in two new
# pages, v0.3 sidebar hotspots, an 8-module directory board, and a merge into
# the served project/canvas.json (existing entries untouched).
import json, sys
src = open("/home/claude/proto/gen.py").read()
exec(src[:src.index("import os\nos.makedirs")])  # S, PAGES, PAGE_TITLE, U, doc(), constants

U3 = dict(zip(
    ["39-files", "40-files-editor", "41-stepup", "42-files-chmod", "43-procs", "44-services", "45-docker", "46-docker-logs", "47-security", "48-fw-rule",
     "49-opsgate", "50-servers-upgrade", "51-upgrade-confirm", "52-cron", "53-cron-edit", "54-cron-log", "55-probes", "56-probe-chart", "57-alerts", "58-settings",
     "59-users", "60-user-edit"],
    """55db6f191b423008e8ec9e85725c16fa b9862c37316295d40f0f40a1499bd65e 250988c2985502dd344459a7b7372186 4c443562192ed8f396ccd4d4d1ac6d23 a71bf87efe91befed355d45dec4e5450
425a3373b6a40cb6dfbe8ce2321d85df e7990cfa4aa858286c60035fa84d210f 06d18af7c132a00b2454a40c56a53810 bee7f96c6bdc11fa24cab92a6cc151b4 4a1f07c93d8379b0daf2d1f9f3ad33e3
0c7399efac6a9adf659f6385a145648b d80525332fde62cc8b7cad7ba46d5f54 cef01b216f63b8cff7d9e88e5738f8c7 8758dfcc92b22008739718628d29fffa 5999b564ae89c62879db0fc473485893
d684493f769c9a3141fca32b533dab5b b5fb6fa6f3b0d8c3f4a03d00aba5c533 e26d66ce82a5dba21a05a693d95bce9a 688aadd6812e43bac2b9f428dff30f3a 5e5b29bd3e94b917d25c5ee74833cb1f
faa46b08be5632c085c913c817a8bc79 71a91340ae809880085fea087d04b72a""".split()))
assert len(U3) == 22
for k, v in U3.items():
    U[k] = "/_blob/" + v

# v0.3 sidebar: 11 items, 48 px apart
NAV3 = [("总览大屏", "Dashboard"), ("服务器", "ServersUpgrade"), ("应用系统", "Apps"), ("站点监控", "Probes"), ("账号保险箱", "Vault"), ("批量命令", "Batch"),
        ("计划任务", "CronTasks"), ("告警中心", "AlertsSite"), ("会话与审计", "Sessions"), ("用户与权限", "UsersPriv"), ("系统设置", "Settings")]
NAV3 = [(l, t, 62 + 48 * i) for i, (l, t) in enumerate(NAV3)]
TABS = [(232, 28, "ServerDetail", "概览"), (296, 28, "FileManager", "文件"), (360, 28, "Processes", "进程"), (424, 28, "Services", "服务"),
        (488, 47, "Docker", "Docker"), (571, 28, "Security", "安全")]
def tabs(skip):
    return [(x, 124, w, 41, t, f"{lab}标签") for x, w, t, lab in TABS if t != skip]

S3 = [
("FileManager", "文件管理", "mgmt", "39-files", "/#/servers/:id → 文件", "像宝塔的文件管理一样浏览和修改服务器上的文件。经 Agent 执行，不需要 SSH，Linux 与 Windows 通用。", True,
 [(296, 124, "服务器详情的六个标签：概览、文件、进程、服务、Docker、安全（需「高权限运维」）"), (354, 190, "路径栏：输入路径回车跳转；下方面包屑可逐级返回"),
  (1180, 190, "新建文件夹 / 文件；上传支持多文件与进度，同名文件询问是否覆盖"), (232, 264, "勾选多项后批量压缩或删除"),
  (734, 552, "权限与所有者：点击修改，目录可递归应用"), (1180, 552, "编辑 / 下载 / 重命名 / 压缩·解压 / 删除")],
 [(1170, 552, 40, 22, "FileEditor", "在线编辑"), (728, 552, 116, 22, "FilePerm", "修改权限")] + tabs("FileManager"),
 ["保存、上传、删除、改权限、压缩解压都需要二次验证，并写入审计日志。", "删除 /、/etc、/usr、C:\\Windows 等系统目录和 Agent 自身文件会被拒绝；解压会拦截越界路径。",
  "上传大小上限默认 2048 MB，可在「系统设置」调整；目录需先压缩再下载。"],
 [("FileEditor", "在线编辑"), ("FilePerm", "修改权限"), ("Processes", "进程管理"), ("Security", "防火墙与登录日志")]),
("FileEditor", "在线编辑", "mgmt", "40-files-editor", "/#/servers/:id → 文件 → 编辑", "在浏览器里直接改配置文件：Nginx 站点、.env、脚本等 2 MB 以内的文本文件。", True,
 [(194, 116, "正在编辑的文件路径"), (1074, 116, "编码：自动识别 UTF-8 / GBK，可手动切换；有修改时标「未保存」"), (194, 172, "等宽编辑区，Tab 键插入制表符"),
  (194, 752, "保存前检查文件是否在你打开后被他人改过，避免互相覆盖；Ctrl+S 快捷保存"), (1244, 752, "保存（需二次验证），保留原文件的权限和所有者")],
 [(1192, 750, 54, 28, "StepUpOps", "保存"), (1126, 750, 56, 28, "FileManager", "关闭")],
 ["二进制文件和超过 2 MB 的文件不能在线编辑，可下载修改后再上传。", "写入先落到临时文件再原子替换，失败不会损坏原文件。"],
 [("StepUpOps", "保存 → 二次验证"), ("FileManager", "返回文件列表")]),
("StepUpOps", "二次验证 · 服务器写操作（弹窗）", "mgmt", "41-stepup", "（弹窗）", "修改服务器上的文件、进程、服务、防火墙之前，需要重新验证身份。", True,
 [(530, 352, "说明哪些操作属于高危操作"), (524, 472, "输入登录密码；开启 MFA 的账号输入 6 位动态口令")],
 [(866, 520, 52, 26, "FileEditor", "验证")],
 ["验证一次，10 分钟内的写操作不再询问。", "即使会话令牌泄露，没有密码或动态口令也改不了服务器。"],
 [("FileEditor", "返回编辑器"), ("StepUp", "查看明文时的二次验证")]),
("FilePerm", "修改权限（弹窗）", "mgmt", "42-files-chmod", "/#/servers/:id → 文件", "可视化设置读 / 写 / 执行权限和所有者，相当于 chmod 与 chown。", True,
 [(514, 330, "勾选读 / 写 / 执行，与权限值联动"), (584, 482, "权限值，如 0644、0755、4755"), (584, 540, "所有者：用户 或 用户:组，如 www:www"),
  (870, 618, "保存后立即生效；对目录可勾选递归应用到所有子项")],
 [(870, 618, 56, 28, "FileManager", "保存")],
 ["仅 Linux 支持；Windows 文件不显示权限列。"],
 [("FileManager", "返回文件列表")]),
("Processes", "进程管理", "mgmt", "43-procs", "/#/servers/:id → 进程", "查看服务器上全部进程的 CPU、内存和命令行，结束异常进程。", True,
 [(234, 190, "搜索 PID、进程名、用户或命令行"), (576, 190, "勾选后每 10 秒自动刷新"), (592, 240, "按 CPU / 内存 / 常驻内存排序；CPU 超过 50% 标红"),
  (1080, 280, "完整命令行，悬停查看全部"), (1330, 280, "结束（SIGTERM）或强制结束（SIGKILL），均需确认")],
 tabs("Processes"),
 ["CPU% 是单核百分比，与 top 一致；间隔 0.5 秒两次采样，反映当前负载。", "PID 1 等系统核心进程和 Agent 自身不能结束。"],
 [("Services", "服务管理"), ("Docker", "Docker 容器")]),
("Services", "服务管理", "mgmt", "44-services", "/#/servers/:id → 服务", "启动、停止、重启系统服务，设置开机启动。", True,
 [(234, 190, "搜索服务名或描述"), (500, 190, "按 全部 / 运行中 / 已停止 / 失败 过滤"), (946, 278, "运行状态"),
  (1040, 278, "开机启动：是 / 否 / 静态；Windows 为 自动 / 手动 / 禁用"), (1140, 278, "启动、停止、重启，设为或取消开机启动；停止与重启需确认")],
 tabs("Services"),
 ["Linux 调用 systemctl，Windows 调用服务管理器。", "不能在平台上停止或禁用 CloudOps Agent 自身。", "没有 systemd 的系统（如容器）会给出提示。"],
 [("Processes", "进程管理"), ("Docker", "Docker 容器")]),
("Docker", "Docker 容器", "mgmt", "45-docker", "/#/servers/:id → Docker", "查看容器状态与资源占用，启停容器、查看日志。", True,
 [(234, 190, "Docker 版本与容器数量；未安装或守护进程未运行时说明原因"), (576, 346, "状态：运行中 / 已停止 / 已暂停，下方为 docker ps 的描述"),
  (944, 346, "实时 CPU、内存、网络 I/O（docker stats）"), (1228, 346, "启动 / 停止 / 重启 / 暂停 / 恢复"), (1354, 346, "查看容器日志")],
 [(1340, 352, 32, 20, "DockerLogs", "查看 api-gateway 日志")] + tabs("Docker"),
 ["通过 Docker 命令行执行，Linux 与 Windows 通用。", "停止、重启等操作需要二次验证，并写入审计。"],
 [("DockerLogs", "容器日志"), ("Services", "服务管理")]),
("DockerLogs", "容器日志（弹窗）", "mgmt", "46-docker-logs", "/#/servers/:id → Docker → 日志", "不登录服务器即可查看容器最近的输出。", True,
 [(194, 326, "容器名称"), (1060, 326, "显示最近 200 / 500 / 2000 行；刷新获取最新"), (194, 462, "带时间戳的标准输出与错误输出，打开时自动滚到最新")],
 [],
 ["最多返回最近 1 MB 日志。"],
 [("Docker", "返回容器列表")]),
("Security", "安全：防火墙与登录日志", "mgmt", "47-security", "/#/servers/:id → 安全", "管理防火墙规则，分析登录日志，对暴力破解来源一键封禁。", True,
 [(250, 204, "自动识别防火墙：firewalld / ufw / iptables / Windows 防火墙"), (1196, 204, "放行端口（可只对指定 IP 开放）；封禁或放行 IP"),
  (724, 290, "CloudOps 标记：由平台创建的规则"), (250, 644, "登录日志：SSH 读 /var/log/secure、auth.log 或 journald；Windows 读安全日志 4624 / 4625"),
  (540, 700, "登录成功 / 失败次数和来源 IP 数，可切换 24 小时 / 7 天 / 30 天"), (654, 832, "失败最多的 IP，一键封禁")],
 [(1196, 204, 76, 28, "FirewallRule", "放行端口")] + tabs("Security"),
 ["平台自身和当前操作者的 IP 不能被封禁，也不允许对 0.0.0.0/0 设置规则。", "改用 Agent 隧道连接后，可以放心关闭公网 22 / 3389；直连模式下平台会阻止删除这两个端口的放行规则。"],
 [("FirewallRule", "放行端口"), ("FileManager", "文件管理")]),
("FirewallRule", "放行端口（弹窗）", "mgmt", "48-fw-rule", "/#/servers/:id → 安全 → 放行端口", "开放端口时可以只对指定来源开放，例如数据库端口只对内网开放。", True,
 [(584, 354, "端口：单个（8080）或范围（8000-8100）"), (584, 412, "协议：TCP / UDP / 两者"), (584, 470, "来源：留空表示所有来源；填 IP 或网段则只允许它访问"),
  (504, 520, "写入当前防火墙（此处为 ufw），立即生效并持久保存")],
 [(870, 568, 64, 26, "Security", "添加")],
 ["IP 规则可选「封禁」或「放行（白名单）」。", "建议把 3306 等内部端口只放行给 10.0.0.0/8 这类内网网段。"],
 [("Security", "返回安全页")]),
("OpsGate", "Agent 版本过低提示", "mgmt", "49-opsgate", "/#/servers/:id → 文件", "服务器管理需要 Agent 0.3.0 以上；旧版 Agent 在标签里提示升级。", True,
 [(634, 338, "Agent 低于 0.3.0 时，文件 / 进程 / 服务 / Docker / 安全标签显示此提示"), (760, 432, "管理员一键升级；运维人员会看到「请联系管理员升级」")],
 [(760, 432, 126, 30, "FileManager", "一键升级 Agent")],
 ["升级后约 10 秒 Agent 重新上线，标签即可使用。"],
 [("ServersUpgrade", "批量升级 Agent")]),
("ServersUpgrade", "服务器列表 · Agent 升级", "mgmt", "50-servers-upgrade", "/#/servers", "列表新增 Agent 版本列；有旧版 Agent 时可以一键批量升级。", True,
 [(960, 76, "有在线旧版 Agent 时出现：一键批量升级"), (1184, 400, "Agent 版本；低于平台版本标「旧」")],
 [(960, 76, 150, 34, "UpgradeConfirm", "升级 Agent")],
 ["离线服务器不在升级列表中，上线后再升级。"],
 [("UpgradeConfirm", "升级确认"), ("Servers", "服务器列表（v0.2 截图）")]),
("UpgradeConfirm", "升级 Agent 确认（弹窗）", "mgmt", "51-upgrade-confirm", "/#/servers", "确认后，平台向选中的服务器下发升级。", True,
 [(510, 372, "列出将升级的服务器与当前版本"), (840, 496, "开始升级")],
 [(838, 496, 76, 26, "ServersUpgrade", "开始升级")],
 ["0.3.0 起的 Agent 自行下载新版本并校验 SHA-256；更早的版本由平台下发升级脚本完成。", "Agent 自动重启，约 10 秒重新上线，不影响服务器上的业务进程。"],
 [("ServersUpgrade", "返回服务器列表")]),

("CronTasks", "计划任务", "auto", "52-cron", "/#/cron", "像宝塔计划任务一样定时执行脚本、备份目录和 MySQL、访问 URL，可同时作用于多台服务器。", True,
 [(232, 79, "按类型过滤：Shell 脚本、备份目录、备份 MySQL、访问 URL"), (1057, 83, "执行时区：任务按此时区执行，页面时间也按它显示"),
  (543, 180, "执行周期：中文描述 + cron 表达式"), (873, 180, "上次执行时间与结果"), (1063, 180, "下次执行时间"), (1191, 184, "启用开关"), (1261, 182, "执行 / 日志 / 编辑 / 删除")],
 [(1332, 76, 84, 34, "CronEdit", "添加任务"), (1299, 182, 36, 22, "CronLog", "查看日志"), (1337, 239, 36, 22, "CronEdit", "编辑订单库备份")],
 ["只有管理员能新建和执行，审计员可以查看；新建或修改任务需二次验证。", "勾选失败通知后，任务失败会发送「[告警] 计划任务失败」。"],
 [("CronEdit", "添加 / 编辑任务"), ("CronLog", "执行记录")]),
("CronEdit", "编辑计划任务（弹窗）", "auto", "53-cron-edit", "/#/cron", "选择任务类型、周期和目标服务器；这里是 MySQL 备份。", True,
 [(480, 132, "任务类型：Shell 脚本 / 备份目录 / 备份 MySQL / 访问 URL"), (480, 246, "宝塔式周期：每天、每周、每月、每小时、每 N 小时、每 N 分钟或自定义"),
  (480, 282, "实时显示 cron 表达式、执行时区和接下来的执行时间"), (480, 328, "目标服务器可多选，最多 5 台并发执行"),
  (480, 386, "数据库凭据从保险箱选择，密码不出现在命令行"), (480, 598, "保留份数：超出后自动删除最旧的备份"), (480, 714, "失败时发送告警通知")],
 [(1000, 792, 54, 26, "CronTasks", "保存")],
 ["Shell 脚本在 Linux 用 /bin/sh、在 Windows 用 PowerShell 执行；默认超时脚本 1 小时，备份 2 小时。", "备份文件名形如 cloudops_task6_20261130_190403.tar.gz。"],
 [("CronTasks", "返回任务列表")]),
("CronLog", "执行记录（抽屉）", "auto", "54-cron-log", "/#/cron → 日志", "查看每次执行在每台服务器上的结果和完整输出。", True,
 [(704, 114, "每次执行、每台服务器一条：开始时间、触发方式、耗时、结果"), (704, 198, "点击时间查看该次执行的完整输出和退出码"),
  (704, 240, "备份任务输出文件路径、大小和清理掉的旧备份")],
 [],
 ["每个任务保留最近 300 条记录；单次输出超过 64 KB 会截断。"],
 [("CronTasks", "返回任务列表")]),
("Probes", "站点监控", "auto", "55-probes", "/#/probes", "监控网站和端口的可用性、响应时间和 SSL 证书到期。", True,
 [(232, 76, "监控项、正常、异常和 30 天内证书到期数"), (625, 440, "异常：悬停查看原因"), (895, 269, "24 小时可用率，低于 99% 标红"),
  (1035, 383, "SSL 证书剩余天数，进入提醒期标黄，过期标红"), (1173, 287, "立即检测 / 响应曲线 / 编辑 / 删除")],
 [(1235, 287, 36, 22, "ProbeChart", "商城官网响应曲线")],
 ["由平台发起检测，间隔 30 秒到 1 小时；连续 2 次失败告警，恢复后发送恢复通知。", "支持 HTTP / HTTPS（期望状态码、页面关键字）和 TCP 端口。"],
 [("ProbeChart", "响应时间曲线"), ("AlertsSite", "告警事件")]),
("ProbeChart", "响应时间曲线（弹窗）", "auto", "56-probe-chart", "/#/probes → 曲线", "查看一个监控项的响应时间变化和失败情况。", True,
 [(986, 284, "范围：24 小时 / 7 天"), (354, 340, "每次成功检测的响应时间"), (294, 594, "检测次数、失败次数和最近一次错误")],
 [],
 ["检测记录保留 7 天。"],
 [("Probes", "返回站点监控")]),
("AlertsSite", "告警事件 · 站点与证书", "auto", "57-alerts", "/#/alerts", "站点不可用和证书到期与服务器告警一起出现在告警中心。", True,
 [(232, 130, "按 全部 / 告警中 / 已恢复 过滤"), (233, 224, "站点监控：连续 2 次失败后告警，恢复后自动关闭"), (233, 286, "证书到期：进入提醒期告警，续期后自动恢复")],
 [(324, 76, 56, 41, "AlertRules", "告警规则"), (416, 76, 56, 41, "Channels", "通知渠道")],
 ["计划任务失败不生成事件，直接通过通知渠道发送。", "所有通知都含「告警」或「恢复」字样，可直接配合钉钉机器人的关键词安全设置。"],
 [("Probes", "站点监控"), ("AlertRules", "告警规则")]),
("Settings", "系统设置", "auto", "58-settings", "/#/settings", "平台名称、时区、会话时长、上传上限、默认备份目录和控制台访问 IP 白名单。", True,
 [(249, 132, "平台名称：显示在左上角、登录页和浏览器标题"), (249, 185, "时区：计划任务按此执行，页面时间也按它显示"), (249, 389, "文件管理的上传大小上限"),
  (249, 447, "计划任务备份的默认目录（Linux / Windows）"), (553, 677, "一键加入当前 IP"), (261, 724, "控制台访问 IP 白名单：每行一个 IP 或网段")],
 [],
 ["保存时检查白名单是否包含你当前的 IP；误锁时在平台服务器上设置 CLOUDOPS_RESET_ALLOWLIST=1 重启一次即可清空。", "Agent 连接与安装脚本不受白名单限制。"],
 [("UsersPriv", "用户与权限")]),
("UsersPriv", "用户与权限 · 高权限运维", "auto", "59-users", "/#/users", "新增「高权限运维」权限：决定运维工程师能否使用服务器管理。", True,
 [(802, 125, "高权限运维：允许运维工程师使用文件、进程、服务、Docker、防火墙管理"), (802, 214, "已授予的运维人员")],
 [(1223, 213, 36, 22, "UserEditPriv", "编辑 zhangsan")],
 ["管理员始终拥有；审计员和只读观察者不能授予。"],
 [("UserEditPriv", "编辑用户"), ("Grants", "授权服务器")]),
("UserEditPriv", "编辑用户 · 高权限运维（弹窗）", "auto", "60-user-edit", "/#/users", "给运维工程师单独打开或关闭「高权限运维」。", True,
 [(484, 458, "资产范围：全部服务器或按授权"), (484, 516, "高权限运维开关")],
 [],
 ["高权限运维等同 root / 管理员权限，只授予需要的人；所有写操作需二次验证并记录审计。", "只在该用户被授权的服务器上生效。"],
 [("UsersPriv", "返回用户列表")]),
]
ALL = S + S3
V3 = {s[0] for s in S3}
NEWPAGES = [("mgmt", "服务器管理"), ("auto", "计划任务与监控")]
PAGES_ALL = PAGES + NEWPAGES
PAGE_TITLE.update({"mgmt": "服务器管理（借鉴宝塔）：文件、进程、服务、Docker、安全", "auto": "计划任务、站点监控与系统设置"})
names = {s[0] for s in ALL}
for s in ALL:  # every link must land on a board
    for h_ in s[8]:
        assert h_[4] in names, (s[0], h_)
    for t, _ in s[10]:
        assert t in names, (s[0], t)

def board3(s, idx, total):
    f, title, page, img, route, purpose, sidebar, callouts, hots, notes, related = s
    nav = NAV3 if f in V3 else NAV
    p = []
    p.append(f'<div style="width:{W+P}px;height:{H}px;display:flex;background:#F7F6F2">')
    p.append(f'<div style="position:relative;width:{W}px;height:{H}px;flex:none;overflow:hidden">')
    p.append(f'<img src="{U[img]}" alt="{E(title)} 界面截图" style="display:block;width:{W}px;height:{H}px">')
    if sidebar:
        for label, target, y in nav:
            p.append(f'<a class="hs" href="{target}.dc.html" aria-label="菜单：{E(label)}" style="left:8px;top:{y}px;width:192px;height:42px"></a>')
    for (x, y, w, h, t, lab) in hots:
        p.append(f'<a class="hs" href="{t}.dc.html" aria-label="{E(lab)}" style="left:{x}px;top:{y}px;width:{w}px;height:{h}px"></a>')
    for i, (cx, cy, _) in enumerate(callouts, 1):
        bx, by = max(2, cx - 12), max(2, cy - 12)
        p.append(f'<div aria-hidden="true" style="position:absolute;left:{bx}px;top:{by}px;width:24px;height:24px;border-radius:12px;background:{ACC};color:#FFFFFF;font-size:13px;font-weight:700;display:flex;align-items:center;justify-content:center;box-shadow:0 0 0 2px #FFFFFF">{i}</div>')
    p.append('</div>')
    p.append(f'<div style="width:{P}px;height:{H}px;box-sizing:border-box;padding:32px 30px;display:flex;flex-direction:column;gap:16px;color:#1F2328;overflow:hidden">')
    p.append(f'<div style="font-size:12px;letter-spacing:1px;color:#6B6459">{idx:02d} / {total:02d} · {E(PAGE_TITLE[page])}</div>')
    p.append(f'<h1 style="margin:0;font-size:26px;line-height:1.25;font-weight:700">{E(title)}</h1>')
    p.append(f'<div style="font-family:ui-monospace,Menlo,Consolas,monospace;font-size:12px;color:#5B5348;background:#ECE9E1;border-radius:4px;padding:3px 8px;align-self:flex-start">{E(route)}</div>')
    p.append(f'<p style="margin:0;font-size:15px;line-height:1.6;color:#3A342C">{E(purpose)}</p>')
    if callouts:
        p.append('<div style="display:flex;flex-direction:column;gap:9px">')
        for i, (_, _, t) in enumerate(callouts, 1):
            p.append(f'<div style="display:flex;gap:10px;align-items:flex-start"><div style="flex:none;width:22px;height:22px;border-radius:11px;background:{ACC};color:#FFFFFF;font-size:12px;font-weight:700;display:flex;align-items:center;justify-content:center;margin-top:1px">{i}</div><div style="font-size:14px;line-height:1.5">{E(t)}</div></div>')
        p.append('</div>')
    if notes:
        p.append('<div style="border-top:1px solid #DDD8CC;padding-top:14px;display:flex;flex-direction:column;gap:8px">')
        p.append('<div style="font-size:12px;font-weight:700;color:#6B6459">说明</div>')
        for n in notes:
            p.append(f'<div style="font-size:13px;line-height:1.55;color:#3A342C">{E(n)}</div>')
        p.append('</div>')
    if related:
        p.append('<div style="margin-top:auto;display:flex;flex-direction:column;gap:8px">')
        p.append('<div style="font-size:12px;font-weight:700;color:#6B6459">跳转</div><div style="display:flex;flex-wrap:wrap;gap:8px">')
        for t, lab in related:
            p.append(f'<a class="rel" href="{t}.dc.html" style="font-size:13px;color:{ACC};border:1px solid #E8C9A0;border-radius:6px;padding:6px 10px;min-height:20px">{E(lab)} →</a>')
        p.append('</div></div>')
    p.append('</div></div>')
    return doc(title, "\n".join(p))

def main_board3():
    cols = []
    for pid, _ in PAGES_ALL:
        items = [s for s in ALL if s[2] == pid]
        new = pid in dict(NEWPAGES)
        chips = "".join(f'<a class="rel" href="{s[0]}.dc.html" style="display:block;font-size:13px;line-height:1.35;color:#1F2328;text-decoration:none;border:1px solid #DDD8CC;background:#FFFFFF;border-radius:6px;padding:6px 8px">{E(s[1])}</a>' for s in items)
        tag = f'<span style="font-size:11px;font-weight:700;color:#FFFFFF;background:{ACC};border-radius:4px;padding:1px 6px;margin-left:6px;vertical-align:2px">v0.3</span>' if new else ""
        cols.append(f'<div style="display:flex;flex-direction:column;gap:6px;min-width:0"><div style="font-size:14px;font-weight:700;color:{ACC};padding-bottom:4px;border-bottom:2px solid {ACC};line-height:1.35">{E(PAGE_TITLE[pid].split("：")[0])}{tag}</div>{chips}</div>')
    body = f'''<div style="width:{W+P}px;height:{H}px;box-sizing:border-box;padding:56px 64px;background:#F7F6F2;color:#1F2328;display:flex;flex-direction:column;gap:24px">
<div style="display:flex;align-items:center;gap:16px">
<svg width="52" height="52" viewBox="0 0 32 32" aria-hidden="true"><rect width="32" height="32" rx="8" fill="#18A058"/><path d="M8 20l5-8 4 6 3-4 4 6" stroke="#FFFFFF" stroke-width="2.5" fill="none" stroke-linecap="round" stroke-linejoin="round"/></svg>
<div><h1 style="margin:0;font-size:40px;line-height:1.15">CloudOps 云服务器运维平台 · 高保真原型</h1>
<div style="font-size:16px;color:#5B5348;margin-top:6px">{len(ALL)} 个界面 · {len(PAGES_ALL)} 个模块 · 全部截取自可运行系统（演示数据）：前 6 个模块为 v0.2 界面，标 v0.3 的 2 个模块为借鉴宝塔新增</div></div></div>
<div style="display:flex;gap:28px;font-size:14px;color:#3A342C;line-height:1.5">
<div style="display:flex;gap:8px;align-items:center"><div style="width:22px;height:22px;border-radius:11px;background:{ACC};color:#FFFFFF;font-size:12px;font-weight:700;display:flex;align-items:center;justify-content:center">1</div>编号标注，对应右侧说明</div>
<div style="display:flex;gap:8px;align-items:center"><div style="width:30px;height:18px;border-radius:4px;outline:2px solid #F59E0B;background:rgba(245,158,11,.14)"></div>可点击热区（Play 模式下悬停高亮）</div>
<div>点击下方任意界面进入；在 Play 模式中可通过左侧菜单与按钮在界面间跳转</div></div>
<div style="display:grid;grid-template-columns:repeat({len(PAGES_ALL)},minmax(0,1fr));gap:16px;flex:1;min-height:0">{"".join(cols)}</div>
</div>'''
    return doc("CloudOps 高保真原型 · 目录", body)

out = "/home/claude/proto/project/"
open(out + "Main.dc.html", "w").write(main_board3())
for i, s in enumerate(ALL, 1):
    open(out + f"{s[0]}.dc.html", "w").write(board3(s, i, len(ALL)))

# merge into the served index: add pages, boards, order and titles; keep the rest
canvas = json.load(open(sys.argv[1]))
have = {p["id"] for p in canvas["pages"]}
canvas["pages"] += [{"id": p, "name": n} for p, n in NEWPAGES if p not in have]
for pid, _ in NEWPAGES:
    items = [s for s in S3 if s[2] == pid]
    for k, s in enumerate(items):
        key = f"{s[0]}.dc.html"
        assert key not in canvas["boards"], key
        col, row = k % 2, k // 2
        canvas["boards"][key] = {"x": col * (W + P + 80), "y": row * (H + 160), "w": W + P, "h": H, "title": s[1], "page": pid, "is_interactive": True}
        canvas["order"].append(key)
    canvas["notes"][f"t-{pid}"] = {"x": 0, "y": -300, "text": PAGE_TITLE[pid], "kind": "title1", "maxW": 2 * (W + P) + 80, "page": pid}
json.dump(canvas, open(out + "canvas.json", "w"), ensure_ascii=False, indent=1)
print(len(ALL), "boards;", len(canvas["boards"]), "in index;", [p["id"] for p in canvas["pages"]])
