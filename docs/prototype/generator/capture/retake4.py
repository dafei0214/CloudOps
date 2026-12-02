import asyncio, json
from playwright.async_api import async_playwright
B = "http://127.0.0.1:18080"; OUT = "/tmp/shots4/"
boxes = json.load(open(OUT + "boxes.json"))
async def main():
    async with async_playwright() as p:
        br = await p.chromium.launch(executable_path="/usr/bin/google-chrome", args=["--no-sandbox"])
        ctx = await br.new_context(viewport={"width": 1440, "height": 900}, timezone_id="Asia/Shanghai", locale="zh-CN")
        pg = await ctx.new_page()
        async def box(S, k, sel):
            try:
                b = await pg.locator(sel).first.bounding_box(timeout=2500); boxes.setdefault(S, {})[k] = [round(b["x"]), round(b["y"]), round(b["width"]), round(b["height"])]
            except Exception: boxes.setdefault(S, {})[k] = None
        async def shot(n): await pg.wait_for_timeout(1500); await pg.screenshot(path=OUT + n + ".png"); print("shot", n)
        await pg.goto(B + "/#/login"); await pg.fill("input >> nth=0", "admin"); await pg.fill("input[type=password]", "Admin@12345")
        await pg.click("button:has-text('登 录')"); await pg.wait_for_timeout(1500)
        await pg.evaluate("localStorage.removeItem('co_client')")
        await pg.goto(B + "/#/servers"); await pg.reload(); await pg.wait_for_timeout(1500)
        await pg.click("text=win-erp"); await pg.wait_for_timeout(1800)
        await pg.click("button:has-text('本地 RDP')"); S = "nativerdp"; await shot(S)
        for k, s in [("modal", ".n-modal .n-card"), ("dl", ".n-modal a:has-text('下载')"), ("go", ".n-modal button:has-text('已安装')"), ("steps", ".n-modal ol")]: await box(S, k, s)
        await pg.keyboard.press("Escape"); await pg.wait_for_timeout(600)
        await pg.goto(B + "/#/alerts"); await pg.reload(); await pg.wait_for_timeout(1500)
        await pg.click(".n-tabs-tab:has-text('告警规则')"); await pg.wait_for_timeout(800)
        await pg.click(".n-data-table-tr:has-text('关键进程') button:has-text('编辑')"); S = "rule"; await shot(S)
        for k, s in [("metric", ".n-modal .n-select"), ("target", ".n-modal input[placeholder*='nginx']"), ("hint", ".n-modal .n-alert"), ("save", ".n-modal button:has-text('保存')")]: await box(S, k, s)
        await pg.keyboard.press("Escape"); await pg.wait_for_timeout(500)
        await pg.goto(B + "/#/batch"); await pg.reload(); await pg.wait_for_timeout(1500)
        await pg.click(".n-checkbox:has-text('web-prod-01')")
        await pg.click(".n-tabs-tab:has-text('脚本库')"); await pg.wait_for_timeout(700); await pg.click("td:has-text('清理旧日志')"); await pg.wait_for_timeout(400)
        await pg.fill(".script-run input >> nth=0", "/var/log/nginx"); await pg.fill(".script-run input >> nth=1", "30")
        await pg.click(".script-run button:has-text('执行')"); S = "runconfirm"; await shot(S); await box(S, "ok", ".n-dialog button:has-text('执行')"); await box(S, "dialog", ".n-dialog")
        await pg.click(".n-dialog button:has-text('取消')"); await pg.wait_for_timeout(600)
        await pg.click(".n-tabs-tab:has-text('执行历史')"); await pg.wait_for_timeout(1000)
        await pg.click(".n-tab-pane:visible .n-data-table-tr:has-text('文件分发') button:has-text('详情')"); S = "execdetail"; await shot(S)
        for k, s in [("meta", ".n-modal .toolbar"), ("cmd", ".n-modal pre"), ("card", ".n-modal .n-card .n-card")]: await box(S, k, s)
        json.dump(boxes, open(OUT + "boxes.json", "w"), ensure_ascii=False, indent=1)
        await br.close()
asyncio.run(main())
