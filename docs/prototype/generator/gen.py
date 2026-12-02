import json, html, datetime
U = {}
# asset urls in upload order
names = ["01-login","02-dashboard","03-dashboard-light","04-servers","05-server-add","06-enroll","07-groups","08-server-detail","10-server-exec","11-server-detail-windows",
 "12-apps","13-app-add","14-vault","15-vault-add","16-stepup","17-reveal","18-web-ssh","19-web-rdp","20-desktop-view","21-desktop-control",
 "22-batch","23-batch-confirm","24-batch-result","25-alert-events","26-alert-rules","27-alert-rule-edit","28-notify-channels","29-sessions","30-commands","31-audit-log",
 "32-replay","33-users","34-grants","35-user-edit","36-profile-mfa","37-server-edit","38-operator-servers"]
ids = """e41d1b17d146908b4679c89dcd0a0e11 cb535d97ebca5feed9958f3a8480c090 ce9d840de03d541599041da7643ffa36 5eeabcc8414d3f4e872fa121ae9e4128 da840854deaafd38184300421fa48022 efd833fe48a32582a313eec960a5c87a 1f3986861617e15d3eddfb4b39a08803 027c5bfe6a488a68a0700a3d10c617c7 f29a0511ef12f664fd8bec83868b8e19 600af4a7b6e729c35244b6c585c5e926
98d86c8d09194799920be5244f802d09 2ce1aeb0fd775765c64d5614970acc90 9e79ff725696125dc49615196c001b23 46c214587849f3a88ea553c03bc1fadd 35d8122454032f3034ce79222b0714fb d339419c6a3f92ddd881cdf582a83b52 9ea95a830b174d51ebc881471625a318 89ad6db48d728afb31e00254da194622 0a5b23689b694ecdc2780cadb17efe5a e90800f341ba888b0482bf49d1da198e
153db1fa4ebce1b78d2d0234c3bf5747 b20d63cbc9f2472d796c288ee6c0d6f4 a9f2b23978a4c196ca144138d254f112 46111309a9234979e27d9b9673fe898a 04f21acf6345f04c3ce1cb3444322137 bd5ae097abcfa6ac6a1bda8a18b6fc01 e1ae4ff5991d4f94332512e4deecc6bb dda986ce93b181545ab786a2e5498796 7459204444ec1eeb8d26fa44c11cbd07 ba0fc78a91049bba0c2821ead6f231ef
6f94de0825190f383aaa86b427fde5bf 8d565f81a3819ef6988536b2984d340a 22f6d2baa637730a3cb7052e42eba1ac f57ba1141973bf43eeecd2f8ea19e126 cce0b45a2ee677cc7f1eece95139e89b ee6d37f911e0c9a7c54c0a5122ebd31b 46d951dc2618d416dbe9217ae3b787e5""".split()
assert len(ids)==len(names)
for n,i in zip(names,ids): U[n]="/_blob/"+i

NAV = [("总览大屏","Dashboard",62),("服务器","Servers",110),("应用系统","Apps",158),("账号保险箱","Vault",206),("批量命令","Batch",254),("告警中心","AlertEvents",302),("会话与审计","Sessions",350),("用户与权限","Users",398)]
# file, title, page, img, route, purpose, sidebar, callouts[(cx,cy,text)], hotspots[(x,y,w,h,target,label)], panel_notes[], related[(target,label)]
S = [
("Login","登录","overview","01-login","/#/login","账号密码登录；开启 MFA 的账号在第二步输入 6 位动态口令。",False,
 [(570,420,"用户名 / 密码；开启 MFA 后会出现动态口令输入框"),(570,573,"同一 IP 10 分钟内失败 10 次限速；同一账号连续 5 次失败锁定 15 分钟")],
 [(570,556,300,34,"Dashboard","登录进入总览大屏")],
 ["登录成功后，审计员直接进入「会话与审计」，其他角色进入总览大屏。","会话令牌默认 8 小时有效；改密、被禁用或「退出所有设备」后立即失效。"],
 [("Dashboard","登录后：总览大屏")]),
("Dashboard","总览大屏","overview","02-dashboard","/#/dashboard","一屏看清所有服务器的健康状态，每 5 秒刷新；切到后台标签页时自动暂停刷新。",True,
 [(232,76,"统计卡：总数、在线、离线 / 未接入、告警中、15 天内到期、总带宽"),(1173,185,"搜索名称 / IP，按 全部 / 在线 / 离线 / 高负载 过滤"),(531,432,"主机卡片：CPU / 内存 / 磁盘实时条，≥75% 黄、≥90% 红；点击进入详情"),
  (1146,385,"Linux 卡片一键 Web SSH"),(889,796,"Windows 卡片：一键 RDP、桌面监看"),(1129,637,"离线主机置灰，超过 2 分钟触发离线告警"),(1232,10,"深色 / 浅色主题切换")],
 [(531,432,287,193,"ServerDetail","打开 db-master 详情"),(1146,385,36,22,"WebSSH","打开 Web SSH"),(889,796,36,22,"DesktopView","打开桌面监看"),(249,796,36,22,"WebRDP","打开 Web RDP"),(1232,10,34,34,"DashboardLight","切换到浅色主题")],
 ["卡片按在线优先排序；没有安装 Agent 的服务器显示「未接入」。"],
 [("ServerDetail","服务器详情"),("WebSSH","Web SSH"),("DesktopView","桌面监看"),("DashboardLight","浅色主题")]),
("DashboardLight","总览大屏 · 浅色主题","overview","03-dashboard-light","/#/dashboard","与深色版完全一致的布局，适合白天办公或投屏。",True,
 [(1232,10,"点击切回深色主题，选择会保存在本机浏览器")],[(1232,10,34,34,"Dashboard","切回深色主题")],[],[("Dashboard","深色主题")]),

("Servers","服务器列表","servers","04-servers","/#/servers","服务器台账：状态、系统、IP、分组、实时资源、到期日和一键操作。每 10 秒刷新。",True,
 [(232,76,"按名称 / IP / 标签搜索，按分组、系统过滤"),(1119,76,"分组管理"),(1211,76,"安装 Agent：生成 15 分钟有效的一次性注册码与安装命令"),(1318,76,"手工登记服务器"),
  (241,236,"状态：在线 / 离线 / 未接入"),(1296,412,"操作：SSH / RDP / 桌面 / 详情 / 编辑 / 装 Agent / 删除（删除需二次验证）")],
 [(1318,76,98,34,"ServerAdd","添加服务器"),(1211,76,99,34,"Enroll","安装 Agent"),(1119,76,84,34,"Groups","分组管理"),(312,524,74,17,"ServerDetail","db-master 详情"),
  (1377,412,36,22,"ServerEdit","编辑 web-prod-01"),(1296,412,36,22,"WebSSH","SSH web-prod-01"),(1336,799,36,22,"DesktopView","win-office-01 桌面")],
 ["运维工程师只能看到被授权的服务器，且不显示编辑、删除等管理按钮（见「审计与权限」页的运维视角）。"],
 [("ServerAdd","添加服务器"),("Enroll","安装 Agent"),("Groups","分组管理"),("ServerEdit","编辑服务器"),("ServerDetail","服务器详情")]),
("ServerAdd","添加服务器（弹窗）","servers","05-server-add","/#/servers","登记一台服务器的台账信息。也可以直接安装 Agent，系统信息会自动采集。",True,[],[],
 ["名称必填；系统、IP、端口、云厂商、区域、配置、到期日、分组、负责人、标签、备注可选。","到期日用于「即将到期」告警和总览统计。"],[("Servers","返回服务器列表"),("Enroll","安装 Agent")]),
("Enroll","安装 Agent（弹窗）","servers","06-enroll","/#/servers","复制一行命令到目标服务器执行，Agent 自动注册并开始上报。",True,[],[],
 ["Linux 用 root 执行 curl 命令；Windows 用管理员 PowerShell 执行 iwr 命令。","注册码 15 分钟内有效、只能使用一次；平台只保存它的哈希。","Agent 主动外连平台，被管服务器不需要开放入站端口。"],[("Servers","返回服务器列表")]),
("Groups","分组管理（弹窗）","servers","07-groups","/#/servers","按业务或环境给服务器分组，用于过滤和授权。",True,[],[],["支持重命名、删除和新增分组。"],[("Servers","返回服务器列表")]),
("ServerEdit","编辑服务器（弹窗）","servers","37-server-edit","/#/servers","修改台账信息、连接方式，以及管理 SSH 主机指纹。",True,[],[],
 ["连接方式：自动（推荐，Agent 在线时经隧道，否则直连）/ 仅经 Agent 隧道 / 直连 IP。","SSH 指纹在首次连接时记录，之后每次连接都会校验；服务器重装后点「清除」重新记录。"],[("Servers","返回服务器列表"),("ServerDetail","服务器详情")]),
("ServerDetail","服务器详情 · Linux","servers","08-server-detail","/#/servers/:id","单台服务器的完整画像：基本信息、资源曲线、磁盘、服务、进程、应用、托管账号和远程执行。",True,
 [(1326,76,"Web SSH：用保险箱里的账号免密登录"),(548,137,"曲线范围：实时 1h / 24h / 7d / 30d"),(232,124,"基本信息：系统、配置、到期、连接方式、SSH 指纹"),(560,195,"左：CPU / 内存 / 磁盘使用率；右：入站 / 出站流量"),
  (232,609,"磁盘分区与读写速率"),(232,740,"受监控服务的运行状态"),(830,609,"进程 Top 10（按 CPU）")],
 [(1326,76,90,34,"WebSSH","Web SSH"),(240,80,56,24,"Servers","返回列表")],
 ["页面下方还有：应用系统（宝塔可一键免登录）、托管账号（可指定账号连接）、远程执行命令（管理员）。"],[("ServerExec","远程执行命令"),("ServerDetailWin","Windows 服务器详情"),("WebSSH","Web SSH")]),
("ServerExec","服务器详情 · 远程执行","servers","10-server-exec","/#/servers/:id","管理员可通过 Agent 在该服务器执行一条命令并查看输出，操作写入审计。",True,[],[],
 ["Linux 用 sh 执行，Windows 用 PowerShell 执行；默认超时 60 秒。","需要对多台执行时使用「批量命令」。"],[("ServerDetail","返回详情顶部"),("Batch","批量命令")]),
("ServerDetailWin","服务器详情 · Windows","servers","11-server-detail-windows","/#/servers/:id","Windows 服务器提供 Web RDP 和桌面监看两种入口。",True,
 [(1234,76,"Web RDP：独立会话登录（经 guacd）"),(1332,76,"桌面监看：看到控制台当前画面，不挤掉已登录用户")],
 [(1234,76,90,34,"WebRDP","Web RDP"),(1332,76,84,34,"DesktopView","桌面监看")],
 ["Windows 10/11 桌面版只允许一个交互会话：RDP 会锁定或挤掉当前用户；桌面监看不会。"],[("WebRDP","Web RDP"),("DesktopView","桌面监看")]),

("Apps","应用系统","vault","12-apps","/#/apps","登记每台服务器上运行的系统：宝塔面板、Web 系统、数据库等。",True,[],[],
 ["宝塔面板：配置 API 密钥后点「免登录进入」，平台生成一次性临时登录链接并在新标签页打开。","其他系统：点「打开」进入访问地址，账号密码保存在保险箱。"],[("AppAdd","登记应用"),("Vault","账号保险箱")]),
("AppAdd","登记应用（弹窗）","vault","13-app-add","/#/apps","填写名称、类型、访问地址、所在服务器等。",True,[],[],["宝塔面板地址填 https://IP:端口，不含安全入口。"],[("Apps","返回应用系统")]),
("Vault","账号保险箱","vault","14-vault","/#/vault","集中托管所有账号与密钥，浏览器永远拿不到明文。",True,
 [(232,124,"AES-256-GCM 信封加密说明"),(975,208,"最近改密时间；超过改密周期标黄"),(1173,256,"SSH / RDP 账号可直接用于一键登录"),(1213,496,"更多：查看明文 / 连通性测试 / 自动改密 / 删除"),(1332,76,"添加账号")],
 [(1332,76,84,34,"VaultAdd","添加账号"),(1213,496,36,22,"StepUp","更多 → 查看明文"),(1173,256,36,22,"WebSSH","用该账号 SSH")],
 ["支持类型：SSH 密码、SSH 密钥、RDP、宝塔账号、宝塔 API 密钥、数据库、业务系统、其他。"],[("VaultAdd","添加账号"),("StepUp","查看明文（二次验证）")]),
("VaultAdd","添加账号（弹窗）","vault","15-vault-add","/#/vault","录入账号并关联服务器 / 应用。",True,[],[],["SSH 密钥类型可填私钥口令。","设置改密周期后，到期在列表中标黄提醒。"],[("Vault","返回保险箱")]),
("StepUp","二次验证（弹窗）","vault","16-stepup","/#/vault","查看明文、删除、自动改密、接管桌面等高危操作前，需重新验证身份。",True,[],
 [(0,0,1440,900,"Reveal","验证通过")],["开启 MFA 的账号输入动态口令，否则输入登录密码。","验证后 10 分钟内的高危操作无需再次验证。"],[("Reveal","验证通过后")]),
("Reveal","查看明文（弹窗）","vault","17-reveal","/#/vault","明文仅在弹窗中显示 30 秒，查看行为写入审计日志。",True,[],[],["审计日志动作为 credential_reveal，可在「会话与审计 → 操作日志」查到。"],[("Vault","返回保险箱"),("AuditLog","操作日志")]),

("WebSSH","Web SSH 终端","remote","18-web-ssh","/#/terminal/:id","浏览器内的完整终端，在新标签页打开。",False,
 [(1300,19,"会话全程录像，命令逐条记录"),(18,180,"高危命令（如 rm -rf /、mkfs）被拦截并记录为「已拦截」")],[],
 ["默认经 Agent 隧道连接被管机 127.0.0.1:22，被管机无需对平台开放 22 端口。","首次连接记录主机指纹，之后指纹变化会拒绝连接（防中间人）。"],[("Sessions","查看会话记录"),("Replay","会话回放")]),
("WebRDP","Web RDP","remote","19-web-rdp","/#/rdp/:id","经 guacd 在浏览器中打开 RDP 会话，密码由平台注入。",False,
 [(1069,9,"Ctrl+Alt+Del / 全屏 / 重连")],[],["RDP 同样可经 Agent 隧道，无需开放 3389。","会话由 guacd 录像（需在部署时开启）。"],[("DesktopView","改用桌面监看")]),
("DesktopView","桌面监看 · 只看模式","remote","20-desktop-view","/#/desktop/:id","实时看到 Windows 控制台当前画面，不打断正在使用的人。",False,
 [(231,8,"只看模式：不向远程注入任何输入"),(305,19,"同时观看的用户"),(1169,7,"画质：流畅 / 标准 / 高清"),(1246,6,"接管控制（需二次验证）"),(1326,6,"截图保存为 PNG")],
 [(1246,6,70,25,"DesktopControl","接管控制")],["多人可同时观看同一台桌面，平台只采集编码一路画面。"],[("DesktopControl","接管控制")]),
("DesktopControl","桌面监看 · 控制模式","remote","21-desktop-control","/#/desktop/:id","接管后鼠标键盘操作实时回传到远程桌面。",False,
 [(231,8,"控制模式标识"),(1100,6,"Ctrl+Alt+Del、发送文本（支持中文）")],[(1246,6,70,25,"DesktopView","切回只看")],["接管操作写入审计；被控端可开启「正在被远程查看」提示。"],[("DesktopView","切回只看")]),

("Batch","批量命令","ops","22-batch","/#/batch","在多台在线服务器上并发执行同一条命令。",True,
 [(232,76,"勾选在线服务器，可一键全选 Linux / Windows"),(660,127,"命令或脚本：Linux 用 sh，Windows 用 PowerShell"),(1284,282,"执行前二次确认")],
 [(1284,282,115,34,"BatchConfirm","执行")],["仅管理员可用；每次执行都记录审计。"],[("BatchConfirm","确认执行")]),
("BatchConfirm","批量命令 · 确认","ops","23-batch-confirm","/#/batch","执行前提示影响范围。",True,[],[(0,0,1440,900,"BatchResult","确认执行")],[],[("BatchResult","执行结果")]),
("BatchResult","批量命令 · 结果","ops","24-batch-result","/#/batch","逐台展示输出与退出码。",True,[],[],["退出码非 0 或超时的服务器标红。"],[("Batch","返回")]),
("AlertEvents","告警事件","ops","25-alert-events","/#/alerts","查看告警中与已恢复的事件。",True,
 [(232,130,"按状态过滤"),(233,212,"告警中的事件；恢复后自动标记并发送恢复通知"),(324,76,"告警规则"),(416,76,"通知渠道")],
 [(324,76,56,41,"AlertRules","告警规则"),(416,76,56,41,"Channels","通知渠道")],["默认内置 5 条规则：离线、CPU、内存、磁盘、到期。"],[("AlertRules","告警规则"),("Channels","通知渠道")]),
("AlertRules","告警规则","ops","26-alert-rules","/#/alerts","规则 = 指标 + 条件 + 持续时间 + 范围 + 通知渠道。",True,[],[(324,76,56,41,"AlertEvents","告警事件"),(416,76,56,41,"Channels","通知渠道")],["指标：CPU、内存、磁盘（最高分区）、1 分钟负载、离线时长、距到期天数。"],[("AlertRuleEdit","新建规则"),("AlertEvents","告警事件")]),
("AlertRuleEdit","新建告警规则（弹窗）","ops","27-alert-rule-edit","/#/alerts","设置阈值与持续时间，避免瞬时抖动误报。",True,[],[],["范围留空表示全部服务器；通知留空表示所有启用的渠道。"],[("AlertRules","返回规则列表")]),
("Channels","通知渠道","ops","28-notify-channels","/#/alerts","企业微信、钉钉、飞书机器人和通用 Webhook。",True,[],[(324,76,56,41,"AlertRules","告警规则")],["每个渠道可点「测试」发送一条测试消息。"],[("AlertEvents","告警事件")]),

("Sessions","会话记录","audit","29-sessions","/#/audit","所有 SSH / RDP / 桌面 / 宝塔会话：谁、何时、从哪、连了哪台、多久。",True,
 [(1263,424,"命令：查看该 SSH 会话执行过的命令"),(1303,424,"回放：按原速度重放终端录像"),(324,76,"操作日志")],
 [(1263,424,36,22,"Commands","查看命令"),(1303,424,36,22,"Replay","回放"),(324,76,56,41,"AuditLog","操作日志")],["审计员与管理员可见。"],[("Commands","命令记录"),("Replay","会话回放"),("AuditLog","操作日志")]),
("Commands","命令记录（弹窗）","audit","30-commands","/#/audit","逐条命令及风险等级：普通 / 高危 / 已拦截。",True,[],[],["方向键、Home/End 等按键序列已过滤，不会污染记录。"],[("Sessions","返回会话记录")]),
("Replay","会话回放","audit","32-replay","/#/replay/:id","按原始节奏重放 SSH 会话，可 1x / 2x / 4x / 16x 加速。",False,[],[],["录像为 asciicast v2 格式，保存在数据目录 recordings/ 下。"],[("Sessions","返回会话记录")]),
("AuditLog","操作日志","audit","31-audit-log","/#/audit","平台全部操作：登录、失败登录、查看明文、连接、执行、配置变更。",True,[],[],["高危动作（查看明文、删除、执行、改密、失败登录）高亮显示；可按用户与动作前缀查询。"],[("Sessions","会话记录")]),
("Users","用户与权限","audit","33-users","/#/users","管理平台账号、角色和服务器授权。",True,
 [(905,125,"MFA 开启情况，未开启标黄"),(1263,286,"按服务器授权（运维工程师）"),(1332,76,"添加用户")],
 [(1263,286,36,22,"Grants","授权服务器")],["角色：超级管理员 / 运维工程师 / 只读观察者 / 审计员。"],[("Grants","授权服务器"),("UserEdit","编辑用户"),("OperatorView","运维视角")]),
("Grants","授权服务器（弹窗）","audit","34-grants","/#/users","给「按授权」的运维工程师选择可访问的服务器。",True,[],[],["未授权的服务器在列表、详情和连接中均不可见。"],[("Users","返回用户列表")]),
("UserEdit","编辑用户（弹窗）","audit","35-user-edit","/#/users","修改角色、资产范围、重置密码、禁用、重置 MFA。",True,[],[],["重置密码或禁用后，该用户所有已登录会话立即失效。"],[("Users","返回用户列表")]),
("Profile","个人设置 · MFA","audit","36-profile-mfa","/#/profile","修改密码、退出所有设备、绑定两步验证。",True,[],[],["用任意 TOTP 验证器 App 扫码，输入 6 位数字后开启。"],[("Users","用户与权限")]),
("OperatorView","运维工程师视角","audit","38-operator-servers","/#/servers","按授权的运维人员只看到被授权的服务器，没有管理按钮。",True,[],[],["该账号只被授权了 3 台服务器；菜单中没有批量命令、用户与权限等管理员功能。"],[("Users","返回用户与权限")]),
]
PAGES = [("overview","总览"),("servers","服务器与监控"),("vault","应用与账号"),("remote","远程访问"),("ops","运维与告警"),("audit","审计与权限")]
PAGE_TITLE = {"overview":"登录与总览","servers":"服务器与监控","vault":"应用系统与账号保险箱","remote":"远程访问：Web SSH / Web RDP / 桌面监看","ops":"批量命令与告警","audit":"会话审计、用户与权限"}
E = html.escape
W, H, P = 1440, 900, 440
ACC = "#B45309"

def doc(title, body, extra_style=""):
    return f"""<!doctype html>
<html lang="zh-CN">
<head>
<meta charset="utf-8">
<title>{E(title)}</title>
<script src="./support.js"></script>
</head>
<body>
<x-dc>
<helmet>
<style>
body{{margin:0;font-family:"PingFang SC","Microsoft YaHei","Noto Sans SC",system-ui,sans-serif}}
a{{color:{ACC}}}a:hover{{color:#7C2D12}}
.hs{{position:absolute;display:block;border-radius:6px;outline:2px dashed rgba(245,158,11,.0)}}
.hs:hover{{outline:2px solid #F59E0B;background:rgba(245,158,11,.14)}}
.rel{{text-decoration:none}}
.rel:hover{{background:#FDE7C8}}
{extra_style}
</style>
</helmet>
{body}
</x-dc>
<script type="text/x-dc" data-dc-script data-props='{{"$preview":{{"width":{W+P},"height":{H}}}}}'>
class Component extends DCLogic {{
renderVals() {{ return {{}}; }}
}}
</script>
</body>
</html>
"""

def board(s, idx, total):
    f,title,page,img,route,purpose,sidebar,callouts,hots,notes,related = s
    parts = []
    parts.append(f'<div style="width:{W+P}px;height:{H}px;display:flex;background:#F7F6F2">')
    parts.append(f'<div style="position:relative;width:{W}px;height:{H}px;flex:none;overflow:hidden">')
    parts.append(f'<img src="{U[img]}" alt="{E(title)} 界面截图" style="display:block;width:{W}px;height:{H}px">')
    if sidebar:
        for label,target,y in NAV:
            parts.append(f'<a class="hs" href="{target}.dc.html" aria-label="菜单：{E(label)}" style="left:8px;top:{y}px;width:192px;height:42px"></a>')
    for (x,y,w,h,t,lab) in hots:
        parts.append(f'<a class="hs" href="{t}.dc.html" aria-label="{E(lab)}" style="left:{x}px;top:{y}px;width:{w}px;height:{h}px"></a>')
    for i,(cx,cy,_) in enumerate(callouts,1):
        bx, by = max(2, cx-12), max(2, cy-12)
        parts.append(f'<div aria-hidden="true" style="position:absolute;left:{bx}px;top:{by}px;width:24px;height:24px;border-radius:12px;background:{ACC};color:#FFFFFF;font-size:13px;font-weight:700;display:flex;align-items:center;justify-content:center;box-shadow:0 0 0 2px #FFFFFF">{i}</div>')
    parts.append('</div>')
    # panel
    parts.append(f'<div style="width:{P}px;height:{H}px;box-sizing:border-box;padding:32px 30px;display:flex;flex-direction:column;gap:16px;color:#1F2328;overflow:hidden">')
    parts.append(f'<div style="font-size:12px;letter-spacing:1px;color:#6B6459">{idx:02d} / {total:02d} · {E(PAGE_TITLE[page])}</div>')
    parts.append(f'<h1 style="margin:0;font-size:26px;line-height:1.25;font-weight:700">{E(title)}</h1>')
    parts.append(f'<div style="font-family:ui-monospace,Menlo,Consolas,monospace;font-size:12px;color:#5B5348;background:#ECE9E1;border-radius:4px;padding:3px 8px;align-self:flex-start">{E(route)}</div>')
    parts.append(f'<p style="margin:0;font-size:15px;line-height:1.6;color:#3A342C">{E(purpose)}</p>')
    if callouts:
        parts.append('<div style="display:flex;flex-direction:column;gap:9px">')
        for i,(_,_,t) in enumerate(callouts,1):
            parts.append(f'<div style="display:flex;gap:10px;align-items:flex-start"><div style="flex:none;width:22px;height:22px;border-radius:11px;background:{ACC};color:#FFFFFF;font-size:12px;font-weight:700;display:flex;align-items:center;justify-content:center;margin-top:1px">{i}</div><div style="font-size:14px;line-height:1.5">{E(t)}</div></div>')
        parts.append('</div>')
    if notes:
        parts.append('<div style="border-top:1px solid #DDD8CC;padding-top:14px;display:flex;flex-direction:column;gap:8px">')
        parts.append('<div style="font-size:12px;font-weight:700;color:#6B6459">说明</div>')
        for n in notes:
            parts.append(f'<div style="font-size:13px;line-height:1.55;color:#3A342C">{E(n)}</div>')
        parts.append('</div>')
    if related:
        parts.append('<div style="margin-top:auto;display:flex;flex-direction:column;gap:8px">')
        parts.append('<div style="font-size:12px;font-weight:700;color:#6B6459">跳转</div><div style="display:flex;flex-wrap:wrap;gap:8px">')
        for t,lab in related:
            parts.append(f'<a class="rel" href="{t}.dc.html" style="font-size:13px;color:{ACC};border:1px solid #E8C9A0;border-radius:6px;padding:6px 10px;min-height:20px">{E(lab)} →</a>')
        parts.append('</div></div>')
    parts.append('</div></div>')
    return doc(title, "\n".join(parts))

def main_board():
    cols = []
    for pid, pname in PAGES:
        items = [s for s in S if s[2]==pid]
        chips = "".join(f'<a class="rel" href="{s[0]}.dc.html" style="display:block;font-size:14px;color:#1F2328;text-decoration:none;border:1px solid #DDD8CC;background:#FFFFFF;border-radius:6px;padding:8px 10px">{E(s[1])}</a>' for s in items)
        cols.append(f'<div style="display:flex;flex-direction:column;gap:8px;min-width:0"><div style="font-size:15px;font-weight:700;color:{ACC};padding-bottom:4px;border-bottom:2px solid {ACC}">{E(PAGE_TITLE[pid])}</div>{chips}</div>')
    body = f'''<div style="width:{W+P}px;height:{H}px;box-sizing:border-box;padding:64px 72px;background:#F7F6F2;color:#1F2328;display:flex;flex-direction:column;gap:28px">
<div style="display:flex;align-items:center;gap:16px">
<svg width="52" height="52" viewBox="0 0 32 32" aria-hidden="true"><rect width="32" height="32" rx="8" fill="#18A058"/><path d="M8 20l5-8 4 6 3-4 4 6" stroke="#FFFFFF" stroke-width="2.5" fill="none" stroke-linecap="round" stroke-linejoin="round"/></svg>
<div><h1 style="margin:0;font-size:40px;line-height:1.15">CloudOps 云服务器运维平台 · 高保真原型</h1>
<div style="font-size:16px;color:#5B5348;margin-top:6px">{len(S)} 个界面 · 6 个模块 · 全部截取自可运行的 v0.2 系统（演示数据）</div></div></div>
<div style="display:flex;gap:28px;font-size:14px;color:#3A342C;line-height:1.5">
<div style="display:flex;gap:8px;align-items:center"><div style="width:22px;height:22px;border-radius:11px;background:{ACC};color:#FFFFFF;font-size:12px;font-weight:700;display:flex;align-items:center;justify-content:center">1</div>编号标注，对应右侧说明</div>
<div style="display:flex;gap:8px;align-items:center"><div style="width:30px;height:18px;border-radius:4px;outline:2px solid #F59E0B;background:rgba(245,158,11,.14)"></div>可点击热区（Play 模式下悬停高亮）</div>
<div>点击下方任意界面进入；在 Play 模式中可通过左侧菜单与按钮在界面间跳转</div></div>
<div style="display:grid;grid-template-columns:repeat(6,minmax(0,1fr));gap:20px;flex:1;min-height:0">{"".join(cols)}</div>
</div>'''
    return doc("CloudOps 高保真原型 · 目录", body)

import os
os.makedirs("/home/claude/proto/project", exist_ok=True)
open("/home/claude/proto/project/Main.dc.html","w").write(main_board())
for i,s in enumerate(S,1):
    open(f"/home/claude/proto/project/{s[0]}.dc.html","w").write(board(s,i,len(S)))
# canvas.json
boards = {"Main.dc.html":{"x":0,"y":0,"w":W+P,"h":H,"title":"目录","page":"overview","is_interactive":True}}
order = ["Main.dc.html"]; notes = {}
for pid,_ in PAGES:
    items = [s for s in S if s[2]==pid]
    start = 1 if pid=="overview" else 0
    for k,s in enumerate(items):
        n = k+start
        col, row = n%2, n//2
        boards[f"{s[0]}.dc.html"] = {"x":col*(W+P+80),"y":row*(H+160),"w":W+P,"h":H,"title":s[1],"page":pid,"is_interactive":True}
        order.append(f"{s[0]}.dc.html")
    notes[f"t-{pid}"] = {"x":0,"y":-300,"text":PAGE_TITLE[pid],"kind":"title1","maxW":2*(W+P)+80,"page":pid}
canvas = {"v":3,"createdOnFiles":{"v":1,"at":datetime.datetime.now(datetime.timezone.utc).strftime("%Y-%m-%dT%H:%M:%SZ")},"title":"CloudOps 高保真原型",
  "launch":{"view":"canvas","page":"overview"},"pages":[{"id":p,"name":n} for p,n in PAGES],"boards":boards,"order":order,"notes":notes,"designSystems":[]}
json.dump(canvas, open("/home/claude/proto/project/canvas.json","w"), ensure_ascii=False, indent=1)
print(len(order), "artboards")
