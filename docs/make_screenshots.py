"""Regenerate the user-guide screenshots in docs/images/<lang>/.

Builds a development ClearTestFlow (go build -tags dev, which can serve the UI over HTTP), starts it with an
empty temporary data folder (your own data/ is not touched), creates sample runs and an API library,
then captures every page in Traditional Chinese and English.

    python docs/make_screenshots.py            # needs Go, and port 8850 free (close ClearTestFlow first)
    python docs/make_screenshots.py --port 8869
"""
import argparse
import copy
import json
import os
import shutil
import socket
import subprocess
import sys
import tempfile
import time
import urllib.request
from pathlib import Path

from playwright.sync_api import sync_playwright

ROOT = Path(__file__).resolve().parent.parent
OUT = ROOT / "docs" / "images"
DEMO = "http://127.0.0.1:8850"
PROMPT = {"zh-TW": "登入後建立一張訂單，付款，再到資料庫確認狀態是 PAID",
          "en": "Sign in, create an order, pay it, then check in the database that it is PAID"}


def api(base, method, path, body=None):
    """Call the ClearTestFlow HTTP API and return parsed JSON."""
    data = json.dumps(body).encode() if body is not None else None
    req = urllib.request.Request(base + path, data=data, method=method, headers={"Content-Type": "application/json"})
    with urllib.request.urlopen(req, timeout=120) as r:
        return json.loads(r.read() or "null")


def run_flow(base, flow, env_id):
    """Run a flow and wait until it finishes."""
    run_id = api(base, "POST", f"/api/flows/{flow['id']}/run", {"envId": env_id})["runId"]
    for _ in range(240):
        r = api(base, "GET", f"/api/runs/{run_id}")
        if r["status"] != "running":
            return r
        time.sleep(0.5)
    raise RuntimeError(f"run {run_id} did not finish")


def prepare(base, tmp, pw):
    """Sample data: a failing flow, a few runs and an API library."""
    flows = {f["name"]: f for f in api(base, "GET", "/api/flows")}
    env_id = api(base, "GET", "/api/environments")[0]["id"]
    api_flow = api(base, "GET", f"/api/flows/{flows['Demo · API order lifecycle']['id']}")
    ui_flow = api(base, "GET", f"/api/flows/{flows['Demo · Create order in the browser']['id']}")

    bad = copy.deepcopy(api_flow)
    for k in ("id", "createdAt", "updatedAt", "lastRun"):
        bad.pop(k, None)
    bad["name"] = "Demo · Order status check (fails on purpose)"
    bad["description"] = "Expects the new order to be SHIPPED, so the database check fails."
    for n in bad["nodes"]:
        if n["data"].get("label") == "Order row is NEW":
            for a in n["data"]["config"]["assertions"]:
                if a["path"] == "status":
                    a["expected"] = "SHIPPED"
    bad = api(base, "POST", "/api/flows", bad)

    for f in (api_flow, bad, api_flow, ui_flow, bad, api_flow):
        run_flow(base, f, env_id)
    ui_run = run_flow(base, ui_flow, env_id)

    har = tmp / "demo.har"
    ctx = pw.chromium.launch().new_context(record_har_path=str(har))
    page = ctx.new_page()
    page.goto(DEMO + "/demo/login")
    page.evaluate("""async () => {
      const j = (r) => r.json()
      const { token } = await fetch('/demo/api/login', { method: 'POST', headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify({ username: 'demo', password: 'demo123' }) }).then(j)
      const h = { 'Content-Type': 'application/json', Authorization: 'Bearer ' + token }
      const products = await fetch('/demo/api/products').then(j)
      const order = await fetch('/demo/api/orders', { method: 'POST', headers: h,
        body: JSON.stringify({ productId: products[0].id, qty: 1 }) }).then(j)
      await fetch('/demo/api/orders/' + order.id, { headers: h })
      await fetch('/demo/api/orders/' + order.id + '/pay', { method: 'POST', headers: h })
    }""")
    ctx.close()
    return {"api": api_flow["id"], "bad": bad["id"], "ui": ui_flow["id"], "uiRun": ui_run["id"], "har": har}


def shoot(page, lang, name):
    page.add_style_tag(content=".toasts { display: none !important; }")
    page.wait_for_timeout(700)
    path = OUT / lang / f"{name}.png"
    page.screenshot(path=str(path))
    print("  ", path.relative_to(ROOT))


def wait_run(page):
    try:
        page.wait_for_selector(".ed-top .btn.danger", timeout=2500)
    except Exception:
        pass
    page.wait_for_selector(".ed-top .btn.primary", timeout=90000)
    page.wait_for_timeout(500)


def capture(pw, base, lang, ids, import_har):
    (OUT / lang).mkdir(parents=True, exist_ok=True)
    print(lang)
    browser = pw.chromium.launch()
    ctx = browser.new_context(viewport={"width": 1440, "height": 900})
    ctx.add_init_script(f"""localStorage.setItem('tf.lang', '{lang}'); localStorage.setItem('tf.theme', 'light');
      localStorage.setItem('tf.flowsView', 'board'); localStorage.setItem('tf.side', '0');""")
    page = ctx.new_page()
    go = lambda h: (page.goto(f"{base}/#/{h}"), page.wait_for_load_state("networkidle"))
    node = lambda label: page.locator(".react-flow__node", has_text=label).first
    tabs = page.locator(".inspector .tabs button")

    if import_har:
        go("library")
        page.locator("input[type=file]").set_input_files(str(ids["har"]))
        page.wait_for_selector(".tbl tr.click", timeout=10000)

    go("dashboard"); shoot(page, lang, "01-dashboard")
    go("flows"); shoot(page, lang, "02-flows")

    go(f"flows/{ids['api']}"); page.wait_for_selector(".react-flow__node")
    shoot(page, lang, "03-editor")
    node("Create order").click(); tabs.nth(0).click(); shoot(page, lang, "04-step-config")
    tabs.nth(1).click(); shoot(page, lang, "05-step-checks")
    tabs.nth(2).click(); shoot(page, lang, "06-step-save-values")

    pane = page.locator(".react-flow__pane")
    box = pane.bounding_box()
    pane.click(position={"x": box["width"] - 60, "y": box["height"] / 2})
    page.locator(".ed-top .btn.primary").click(); wait_run(page)
    page.locator(".drawer-h .seg button").first.click()
    node("Sign in").click(); tabs.last.click(); shoot(page, lang, "07-run-result")

    go(f"flows/{ids['bad']}"); page.wait_for_selector(".react-flow__node")
    page.locator(".ed-top .btn.primary").click(); wait_run(page)
    node("Order row is NEW").click(); tabs.last.click(); shoot(page, lang, "08-run-failed")

    go(f"flows/{ids['api']}"); page.wait_for_selector(".react-flow__node")
    page.locator(".ed-top button:has(.lucide-sparkles)").click()
    page.locator(".ai-drawer textarea").fill(PROMPT[lang]); shoot(page, lang, "09-ai-panel")
    page.locator(".ed-top button:has(.lucide-sparkles)").click()
    page.locator(".ed-top button:has(.lucide-video)").click(); shoot(page, lang, "10-record-ui")
    page.keyboard.press("Escape")

    go(f"runs/{ids['uiRun']}"); page.wait_for_selector(".wf-lbl")
    page.locator(".wf-lbl", has_text="Success message shown").click()
    page.wait_for_selector(".card img", timeout=10000); shoot(page, lang, "11-run-detail")
    page.locator("video").scroll_into_view_if_needed(); shoot(page, lang, "12-run-video")

    go("runs"); shoot(page, lang, "13-runs")
    go("library"); page.wait_for_selector(".tbl tr.click"); shoot(page, lang, "14-library")
    page.locator(".tbl tr.click").nth(2).click(); page.wait_for_selector(".modal"); shoot(page, lang, "15-library-detail")
    page.reload(); page.wait_for_load_state("networkidle")
    page.locator(".topbar button:has(.lucide-radio)").click(); shoot(page, lang, "16-capture-api")

    go("environments"); page.wait_for_selector(".db-card")
    page.locator(".db-card .btn.sm").first.click(); page.wait_for_selector(".db-card .pill.passed")
    page.locator(".db-card input[placeholder*='app.db']").fill(r"C:\cleartestflow\data\demo.db")  # hide the temp path; not saved
    shoot(page, lang, "17-environments")
    go("settings")
    # the temporary build lives under the user's temp folder; show the usual install path instead
    page.wait_for_function("() => [...document.querySelectorAll('pre')].some((p) => p.textContent.includes('-mcp'))")
    page.evaluate(r"""(exe) => { for (const p of document.querySelectorAll('pre'))
      p.textContent = p.textContent.replace(/"[^"]*cleartestflow-dev\.exe"/i, '"' + exe + '"') }""", r"C:\ClearTestFlow\ClearTestFlow.exe")
    shoot(page, lang, "18-settings")

    go("maps"); page.wait_for_selector(".map-grid .fcard"); shoot(page, lang, "19-maps")
    page.locator(".map-grid .fcard", has_text="Place an order").click(); page.wait_for_selector(".map-node")
    page.wait_for_timeout(400)
    node("Stock check").click(); page.locator(".inspector .insp-b .btn.sm").nth(1).click()
    shoot(page, lang, "20-map-feature")
    go("maps"); page.locator(".map-tabs button").nth(1).click()
    page.locator(".map-grid .fcard", has_text="Auto restock").click(); page.wait_for_selector(".map-node")
    page.wait_for_timeout(400)
    shoot(page, lang, "23-map-spec")
    page.locator(".canvas-tools .btn").first.click(); node("Stock check").click()
    shoot(page, lang, "21-map-changes")
    page.locator(".map-tray .btn.primary").click(); page.wait_for_selector(".react-flow__node", timeout=10000)
    shoot(page, lang, "22-map-to-flow")
    browser.close()


def main():
    ap = argparse.ArgumentParser()
    ap.add_argument("--port", type=int, default=8859)
    port = ap.parse_args().port
    for p in (port, 8850):
        with socket.socket() as s:
            if s.connect_ex(("127.0.0.1", p)) == 0:
                sys.exit(f"Port {p} is in use. Close ClearTestFlow first or pass another --port.")
    base = f"http://127.0.0.1:{port}"
    tmp = Path(tempfile.mkdtemp(prefix="cleartestflow-shots-"))
    exe = tmp / "cleartestflow-dev.exe"
    subprocess.run(["go", "build", "-tags", "dev", "-o", str(exe), "."], cwd=ROOT, check=True)
    env = dict(os.environ, CLEARTESTFLOW_DEMO_PORT="8850")
    server = subprocess.Popen([str(exe), "-serve", str(port), "-data", str(tmp / "data")],
                              cwd=ROOT, env=env, stdout=subprocess.DEVNULL, stderr=subprocess.DEVNULL)
    try:
        for _ in range(60):
            try:
                api(base, "GET", "/api/stats")
                break
            except Exception:
                time.sleep(0.5)
        with sync_playwright() as pw:
            ids = prepare(base, tmp, pw)
            capture(pw, base, "zh-TW", ids, import_har=True)
            capture(pw, base, "en", ids, import_har=False)
    finally:
        server.terminate()
        server.wait(10)
        shutil.rmtree(tmp, ignore_errors=True)


if __name__ == "__main__":
    main()
