#!/usr/bin/env python3
"""Helper worker for launching Camoufox (Camoucat) on DISPLAY=:99 with local HTTP control."""

import argparse
import contextlib
import json
import queue
import sys
import threading
import time
from http.server import BaseHTTPRequestHandler, ThreadingHTTPServer
from urllib.parse import urlparse


def _import_browser():
    try:
        from camoucat.sync_api import Camoucat
        return Camoucat, "camoucat"
    except Exception:
        from camoufox.sync_api import Camoufox
        return Camoufox, "camoufox"


def main():
    parser = argparse.ArgumentParser()
    parser.add_argument("--url", required=True)
    parser.add_argument("--host", required=True, help="Target domain to collect cookies for (e.g. app.hark.com)")
    parser.add_argument("--port", type=int, default=9223)
    parser.add_argument("--width", type=int, default=1280)
    parser.add_argument("--height", type=int, default=800)
    args = parser.parse_args()

    target_host = args.host.lower().lstrip(".")
    base_domain = "hark.com" if "hark.com" in target_host else target_host

    state_lock = threading.Lock()
    cookies_map = {}
    cmd_queue = queue.Queue()

    class Handler(BaseHTTPRequestHandler):
        def log_message(self, format, *a):
            pass

        def _send_json(self, code, payload):
            raw = json.dumps(payload).encode("utf-8")
            self.send_response(code)
            self.send_header("Content-Type", "application/json")
            self.send_header("Content-Length", str(len(raw)))
            self.end_headers()
            self.wfile.write(raw)

        def do_GET(self):
            if self.path == "/cookies":
                with state_lock:
                    data = dict(cookies_map)
                self._send_json(200, {"cookies": data})
                return
            if self.path == "/health":
                self._send_json(200, {"ok": True})
                return
            self._send_json(404, {"error": "not found"})

        def do_POST(self):
            if self.path != "/type":
                self._send_json(404, {"error": "not found"})
                return
            length = int(self.headers.get("Content-Length", "0") or "0")
            body = self.rfile.read(min(length, 1024 * 1024))
            try:
                payload = json.loads(body.decode("utf-8"))
            except Exception:
                self._send_json(400, {"error": "invalid json"})
                return
            done = threading.Event()
            err_box = [None]
            cmd_queue.put(("type", payload, done, err_box))
            if not done.wait(timeout=5.0):
                self._send_json(504, {"error": "browser input timed out"})
                return
            if err_box[0]:
                self._send_json(400, {"error": str(err_box[0])})
                return
            self._send_json(200, {"ok": True})

    server = ThreadingHTTPServer(("127.0.0.1", args.port), Handler)
    http_thread = threading.Thread(target=server.serve_forever, daemon=True)
    http_thread.start()

    BrowserCls, pkg_name = _import_browser()
    print(f"[browser-worker] launching {pkg_name} -> {args.url}", flush=True)

    with contextlib.ExitStack() as stack:
        try:
            browser = stack.enter_context(
                BrowserCls(
                    headless=False,
                    window=(args.width, args.height),
                    humanize=True,
                )
            )
        except Exception as exc:
            print(f"[browser-worker] window-constrained launch failed ({exc}), retrying with natural fingerprint", flush=True)
            browser = stack.enter_context(
                BrowserCls(
                    headless=False,
                    humanize=True,
                )
            )
        context = browser.new_context(viewport={"width": args.width, "height": args.height})
        active_pages = []

        def track_page(p):
            if p not in active_pages:
                active_pages.append(p)
            p.on("close", lambda: active_pages.remove(p) if p in active_pages else None)

        context.on("page", track_page)
        page = context.new_page()
        track_page(page)
        try:
            page.goto(args.url, wait_until="domcontentloaded", timeout=45000)
        except Exception as e:
            print(f"[browser-worker] initial goto warning: {e}", flush=True)

        last_cookie_poll = 0.0
        while active_pages:
            # Handle queued input commands on the Playwright thread
            try:
                while True:
                    kind, payload, done, err_box = cmd_queue.get_nowait()
                    try:
                        if kind == "type":
                            target_page = active_pages[-1] if active_pages else None
                            if target_page is None:
                                raise RuntimeError("no active page")
                            text = payload.get("text") or ""
                            enter = bool(payload.get("enter"))
                            if text:
                                target_page.keyboard.insert_text(text)
                            if enter:
                                target_page.keyboard.press("Enter")
                    except Exception as exc:
                        err_box[0] = exc
                    finally:
                        done.set()
            except queue.Empty:
                pass

            # Snapshot cookies periodically
            now = time.monotonic()
            if now - last_cookie_poll >= 0.8:
                last_cookie_poll = now
                try:
                    raw_cookies = context.cookies()
                    filtered = {}
                    for ck in raw_cookies:
                        dom = (ck.get("domain") or "").lower().lstrip(".")
                        if dom == base_domain or dom.endswith("." + base_domain) or dom == target_host:
                            name = ck.get("name") or ""
                            val = ck.get("value") or ""
                            if name and val:
                                filtered[name] = val
                    with state_lock:
                        cookies_map.clear()
                        cookies_map.update(filtered)
                except Exception:
                    pass

            # Yield to Playwright event loop
            try:
                active_pages[-1].wait_for_timeout(150)
            except Exception:
                time.sleep(0.15)

    server.shutdown()


if __name__ == "__main__":
    try:
        main()
    except KeyboardInterrupt:
        sys.exit(0)
