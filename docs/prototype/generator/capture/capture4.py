import asyncio, json
from playwright.async_api import async_playwright
B = "http://127.0.0.1:18080"; OUT = "/tmp/shots4/"
boxes = {}
async def main():
    async with async_playwright() as p:
        br = await p.chromium.launch(executable_path="/usr/bin/google-chrome", args=["--no-sandbox"])
        ctx = await br.new_context(viewport={"width": 1440, "height": 900}, timezone_id="Asia/Shanghai", locale="zh-CN")
        pg = await ctx.new_page(); errs = []
        pg.on("pageerror", lambda e: errs.append(str(e)))
        async def shot(name): await pg.screenshot(path=OUT + name + ".png"); print("shot", name)
        async def box(shotname, key, sel, nth=0):
            try:
                b = await pg.locator(sel).nth(nth).bounding_box(timeout=2500)
                boxes.setdefault(shotname, {})[key] = [round(b["x"]), round(b["y"]), round(b["width"]), round(b["height"])]
            except Exception:
                boxes.setdefault(shotname, {})[key] = None
        async def login(page, u="admin", pw="Admin@12345"):
            await page.goto(B + "/#/login"); await page.wait_for_timeout(600)
            await page.fill("input >> nth=0", u); await page.fill("input[type=password]", pw)
            await page.click("button:has-text('登 录')"); await page.wait_for_timeout(1600)
        async def go(path, wait=1600):
            await pg.keyboard.press("Escape"); await pg.goto(B + "/#" + path); await pg.reload(); await pg.wait_for_timeout(wait)
        async def tab(n): await pg.click(f".n-tabs-tab:has-text('{n}')"); await pg.wait_for_timeout(1300)
        await login(pg)
        for k, i in [("nav", 0)]: pass
        # an operator SSH session in the background
        term = await ctx.new_page()
        await term.goto(B + "/#/terminal/1"); await term.wait_for_timeout(3500); await term.click(".xterm")
        for c in ["cd /var/log && ls | head -5", "df -h /", "tail -n 3 syslog 2>/dev/null; uptime"]:
            await term.keyboard.type(c); await term.keyboard.press("Enter"); await term.wait_for_timeout(700)
        # --- live sessions
        await go("/audit", 2200); S = "live"
        await shot(S)
        for k, s in [("tabs", ".n-tabs-nav"), ("row", ".n-data-table-tbody .n-data-table-tr"), ("watch", "button:has-text('实时监看')"), ("cmds", ".n-data-table-tbody button:has-text('命令')"),
                     ("kill", ".n-data-table-tbody button:has-text('阻断')"), ("proto", ".n-data-table-tbody .n-tag")]: await box(S, k, s)
        sid = (await pg.inner_text(".n-data-table-tbody .n-data-table-tr >> nth=0")).split()[0]
        await pg.click(".n-data-table-tbody button:has-text('阻断')"); await pg.wait_for_timeout(700)
        dlg = pg.locator(".n-dialog, .n-modal").last
        try: await dlg.locator("input, textarea").first.fill("未按变更窗口操作，请联系值班经理")
        except Exception: pass
        await pg.wait_for_timeout(300); S = "kill"; await shot(S)
        for k, s in [("dialog", ".n-dialog"), ("reason", ".n-dialog input, .n-dialog textarea"), ("ok", ".n-dialog button:has-text('阻断')")]: await box(S, k, s)
        await pg.keyboard.press("Escape"); await pg.wait_for_timeout(400)
        # watch
        await pg.goto(B + f"/#/watch/{sid}"); await pg.wait_for_timeout(2500)
        await term.keyboard.type("echo 正在被审计员实时监看 && free -h"); await term.keyboard.press("Enter"); await pg.wait_for_timeout(1500)
        S = "watch"; await shot(S)
        for k, s in [("top", ".fs-top"), ("term", ".xterm"), ("kill", "button:has-text('阻断会话')")]: await box(S, k, s)
        # sessions & audit filters
        await go("/audit", 1800); await tab("会话记录"); S = "sessions"; await shot(S)
        for k, s in [("filters", ".toolbar >> nth=0"), ("date", ".n-date-picker"), ("cmd", "input[placeholder*='命令']"), ("export", "button:has-text('导出')"), ("pager", ".n-pagination")]: await box(S, k, s)
        await tab("操作日志"); S = "auditlog"; await shot(S)
        for k, s in [("filters", ".n-tab-pane:visible .toolbar >> nth=0"), ("action", ".n-tab-pane:visible .n-select"), ("kw", "input[placeholder*='关键']"), ("export", ".n-tab-pane:visible button:has-text('导出')"), ("pager", ".n-tab-pane:visible .n-pagination")]: await box(S, k, s)
        # native rdp: windows server detail
        await pg.evaluate("localStorage.removeItem('co_client')")
        await go("/servers", 1500)
        await pg.click("text=win-erp"); await pg.wait_for_timeout(1800)
        S = "rdpbtn"; await box(S, "btn", "button:has-text('本地 RDP')")
        await pg.click("button:has-text('本地 RDP') >> nth=0"); await pg.wait_for_timeout(900); S = "nativerdp"; await shot(S)
        for k, s in [("modal", ".n-modal .n-card, .n-dialog"), ("dl", ".n-modal button:has-text('下载'), .n-modal a:has-text('下载')"), ("go", ".n-modal button:has-text('已安装')")]: await box(S, k, s)
        await pg.keyboard.press("Escape")
        # --- batch
        await go("/batch", 1500)
        await pg.click(".n-checkbox:has-text('web-prod-01')")
        await tab("脚本库"); await pg.click("td:has-text('清理旧日志')"); await pg.wait_for_timeout(400)
        await pg.fill(".script-run input >> nth=0", "/var/log/nginx"); await pg.fill(".script-run input >> nth=1", "30")
        S = "scripts"
        for k, s in [("servers", ".srv-list"), ("pick", ".toolbar:has-text('全选 Linux')"), ("tabs", ".n-tabs-nav"), ("new", "button:has-text('新建脚本')"), ("table", ".n-data-table"),
                     ("params", ".script-run .n-form"), ("run", ".script-run button:has-text('执行')"), ("preview", ".script-run pre")]: await box(S, k, s)
        await pg.click(".script-run button:has-text('执行')"); await pg.wait_for_timeout(500)
        S = "runconfirm"; await shot(S); await box(S, "ok", ".n-dialog button:has-text('执行')")
        await pg.click(".n-dialog button:has-text('执行')"); await pg.wait_for_timeout(2500)
        await pg.click("td:has-text('磁盘占用 Top 目录')"); await pg.fill(".script-run input >> nth=0", "/var"); 
        await pg.click(".script-run button:has-text('执行')"); await pg.wait_for_timeout(400); await pg.click(".n-dialog button:has-text('执行')"); await pg.wait_for_timeout(3000)
        await pg.evaluate("window.scrollTo(0,0)"); S = "scripts"; await shot(S)
        await box(S, "result", "b:has-text('执行结果')"); await box(S, "onlyfail", "label:has-text('只看失败')")
        await pg.click("button:has-text('新建脚本')"); await pg.wait_for_timeout(500)
        await pg.fill(".n-modal input >> nth=0", "Nginx 配置检查并重载"); 
        await pg.fill(".n-modal textarea", "nginx -t && systemctl reload nginx && echo 已重载 {{site}}")
        S = "scriptedit"; await shot(S)
        for k, s in [("modal", ".n-modal .n-card"), ("os", ".n-modal .n-radio-group"), ("content", ".n-modal textarea"), ("save", ".n-modal button:has-text('保存')")]: await box(S, k, s)
        await pg.keyboard.press("Escape"); await pg.wait_for_timeout(400)
        await tab("文件分发")
        await pg.set_input_files("input[type=file]", files=[{"name": "app-2.3.1.jar", "mimeType": "application/java-archive", "buffer": b"x" * 1843200}])
        await pg.fill("input[placeholder*='完整文件路径']", "/opt/app/app.jar"); await pg.fill("input[placeholder^='可选，如']", "systemctl restart app && systemctl is-active app")
        await pg.wait_for_timeout(300); S = "dist"; await shot(S)
        for k, s in [("file", "button:has-text('选择文件')"), ("path", "input[placeholder*='完整文件路径']"), ("over", ".n-tab-pane:visible .n-switch"), ("after", "input[placeholder^='可选，如']"), ("go", "button:has-text('分发到')")]: await box(S, k, s)
        await tab("执行历史"); S = "history"; await shot(S)
        for k, s in [("kind", ".n-tab-pane:visible .n-radio-group"), ("row", ".n-tab-pane:visible .n-data-table-tbody .n-data-table-tr"), ("res", ".n-tab-pane:visible .n-data-table-tbody .n-tag"), ("detail", ".n-tab-pane:visible button:has-text('详情')")]: await box(S, k, s)
        await pg.click(".n-tab-pane:visible button:has-text('详情') >> nth=0"); await pg.wait_for_timeout(900); S = "execdetail"; await shot(S)
        for k, s in [("meta", ".n-modal .toolbar"), ("cmd", ".n-modal pre"), ("card", ".n-modal .n-card .n-card")]: await box(S, k, s)
        # --- alerts
        await go("/alerts", 1800); S = "alerts"; await shot(S)
        for k, s in [("filter", ".n-radio-group"), ("unacked", "label:has-text('未认领')"), ("silenced", ".n-tag:has-text('静默') >> nth=0"), ("acked", "td:has-text('已在处理')"),
                     ("ackbtn", "button:has-text('认领')"), ("silbtn", ".n-data-table-tbody button:has-text('静默')"), ("tabs", ".n-tabs-nav")]: await box(S, k, s)
        await tab("告警规则"); await pg.click(".n-data-table-tr:has-text('关键进程') button:has-text('编辑')"); await pg.wait_for_timeout(700); S = "rule"; await shot(S)
        for k, s in [("metric", ".n-modal .n-select >> nth=0"), ("target", ".n-modal input[placeholder*='nginx']"), ("hint", ".n-modal .n-alert"), ("save", ".n-modal button:has-text('保存')")]: await box(S, k, s)
        await go("/alerts", 1500)
        # make an active silence for the picture
        await tab("静默窗口"); await pg.click("button:has-text('新建静默')"); await pg.wait_for_timeout(500)
        await pg.fill(".n-modal input >> nth=0", "v2.3 发版，重启应用服务")
        await pg.click(".n-modal .n-select >> nth=0"); await pg.wait_for_timeout(300); await pg.click(".n-base-select-option:has-text('web-prod-01')"); await pg.keyboard.press("Escape")
        await pg.click(".n-modal label:has-text('1 小时')"); await pg.wait_for_timeout(300)
        S = "silnew"; await shot(S)
        for k, s in [("reason", ".n-modal input >> nth=0"), ("servers", ".n-modal .n-select >> nth=0"), ("rules", ".n-modal .n-select >> nth=1"), ("presets", ".n-modal .n-radio-group"), ("go", ".n-modal button:has-text('开始静默')")]: await box(S, k, s)
        await pg.click(".n-modal button:has-text('开始静默')"); await pg.wait_for_timeout(900)
        S = "silences"; await shot(S)
        for k, s in [("note", ".n-tab-pane:visible .muted"), ("new", "button:has-text('新建静默')"), ("active", ".n-tag:has-text('生效中')"), ("end", "button:has-text('提前结束')"), ("ended", ".n-tag:has-text('已结束')")]: await box(S, k, s)
        # --- access (admin)
        await go("/access", 1500); S = "access"; await shot(S)
        for k, s in [("nav", ".n-menu-item:has-text('访问申请')"), ("filter", ".n-radio-group"), ("pending", ".n-tag:has-text('待审批')"), ("approve", "button:has-text('批准')"),
                     ("reject", "button:has-text('驳回')"), ("revoked", ".n-tag:has-text('已收回')"), ("expired", ".n-tag:has-text('已到期')"), ("note", ".n-card .muted >> nth=-1")]: await box(S, k, s)
        await pg.click("button:has-text('批准') >> nth=0"); await pg.wait_for_timeout(700)
        S = "approve"; await shot(S)
        for k, s in [("dialog", ".n-dialog"), ("hours", ".n-dialog .n-input-number"), ("note", ".n-dialog input >> nth=-1"), ("ok", ".n-dialog button:has-text('批准')")]: await box(S, k, s)
        await pg.keyboard.press("Escape")
        # --- tokens + backup
        await go("/profile", 1500)
        await pg.evaluate("document.querySelector('.n-card:has(.n-data-table)')?.scrollIntoView()")
        await pg.wait_for_timeout(400); S = "tokens"; await shot(S)
        for k, s in [("card", ".n-card:has-text('API 令牌')"), ("create", "button:has-text('创建令牌')"), ("ro", ".n-card:has-text('API 令牌') .n-tag >> nth=0"), ("used", "td:has-text('127.0.0.1')"), ("del", ".n-card:has-text('API 令牌') button:has-text('删除')")]: await box(S, k, s)
        await pg.click("button:has-text('创建令牌')"); await pg.wait_for_timeout(500)
        await pg.fill(".n-modal input >> nth=0", "Jenkins 发布流水线"); await pg.click(".n-modal label:has-text('读写')")
        await pg.fill(".n-modal textarea", "10.20.0.0/16")
        S = "tokennew"; await shot(S)
        for k, s in [("name", ".n-modal input >> nth=0"), ("perm", ".n-modal .n-radio-group"), ("days", ".n-modal .n-select"), ("ips", ".n-modal textarea"), ("go", ".n-modal button:has-text('创建')")]: await box(S, k, s)
        await pg.keyboard.press("Escape")
        await go("/settings", 1800)
        await pg.click("button:has-text('立即备份')"); await pg.wait_for_timeout(1500)
        await pg.locator(".n-card:has-text('平台备份')").first.evaluate("e => e.scrollIntoView()"); await pg.wait_for_timeout(500)
        S = "backup"; await shot(S)
        for k, s in [("auto", ".n-card:has-text('平台备份') .n-form-item"), ("warn", ".n-card:has-text('平台备份') .n-alert"), ("now", "button:has-text('立即备份')"),
                     ("row", ".n-card:has-text('平台备份') .n-data-table-tbody .n-data-table-tr"), ("dl", ".n-card:has-text('平台备份') button:has-text('下载')")]: await box(S, k, s)
        await pg.locator(".n-card:has-text('API 令牌（全部用户）')").first.evaluate("e => e.scrollIntoView()"); await pg.wait_for_timeout(400)
        S = "alltokens"; await shot(S)
        for k, s in [("card", ".n-card:has-text('API 令牌（全部用户）')"), ("user", ".n-card:has-text('API 令牌（全部用户）') th:has-text('用户')"), ("del", ".n-card:has-text('API 令牌（全部用户）') button:has-text('删除')"), ("save", "button:has-text('保存设置')")]: await box(S, k, s)
        # --- operator view
        await term.close()
        op = await ctx.new_page(); pg = op
        await pg.goto(B + "/#/login"); await pg.evaluate("localStorage.clear()")
        await login(pg, "ops1", "Ops1@12345")
        await pg.goto(B + "/#/access"); await pg.wait_for_timeout(1500)
        await pg.click(".n-select"); await pg.wait_for_timeout(300)
        await pg.click(".n-base-select-option:has-text('db-master')"); await pg.click(".n-base-select-option:has-text('redis-cache')"); await pg.keyboard.press("Escape")
        await pg.click("label:has-text('8 小时')"); await pg.fill("textarea", "工单 OPS-1302：订单库慢查询排查，需登录数据库与缓存服务器")
        await pg.wait_for_timeout(300); S = "apply"; await shot(S)
        for k, s in [("servers", ".n-select"), ("hours", ".n-radio-group >> nth=0"), ("reason", "textarea"), ("submit", "button:has-text('提交申请')"), ("mine", ".n-card >> nth=1"), ("menu", ".n-menu")]: await box(S, k, s)
        print("errors:", errs or "none")
        json.dump(boxes, open(OUT + "boxes.json", "w"), ensure_ascii=False, indent=1)
        await br.close()
asyncio.run(main())
