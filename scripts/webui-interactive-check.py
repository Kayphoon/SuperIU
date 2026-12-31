#!/usr/bin/env python3
"""SuperIU WebUI 交互验收脚本：设置浮层、Escape 关闭、Ctrl/Cmd+K 命令面板。

用法：
  export PLAYWRIGHT_BROWSERS_PATH=/root/.local/share/webui-tools/browsers
  /root/.local/share/webui-tools/venv/bin/python scripts/webui-interactive-check.py \
      --url http://127.0.0.1:<port> --out /tmp/webui-interactive-report.json
"""
from __future__ import annotations

import argparse
import json
import os
import sys
import time
from pathlib import Path

DEFAULT_BROWSERS_PATH = "/root/.local/share/webui-tools/browsers"
VIEWPORT = {"width": 1440, "height": 900}


def parse_args() -> argparse.Namespace:
    ap = argparse.ArgumentParser(description="SuperIU WebUI interactive checks (settings + command palette)")
    ap.add_argument("--url", required=True, help="WebUI URL")
    ap.add_argument("--out", default="", help="Optional output JSON file path (or directory)")
    ap.add_argument(
        "--venv-browser",
        action="store_true",
        help="Use isolated browsers path (default: PLAYWRIGHT_BROWSERS_PATH env or %s)" % DEFAULT_BROWSERS_PATH,
    )
    ap.add_argument("--timeout", type=int, default=15000, help="Timeout in ms (default 15000)")
    return ap.parse_args()


def find_and_click(page, selectors: list[str], timeout_ms: int = 2500) -> str | None:
    per_try = max(400, timeout_ms // max(1, len(selectors)))
    for sel in selectors:
        try:
            loc = page.locator(sel).first
            if loc.count() == 0:
                continue
            if not loc.is_visible(timeout=per_try):
                continue
            loc.click(timeout=per_try)
            return sel
        except Exception:
            continue
    return None


def overlay_visible(page, selectors: list[str]) -> str | None:
    for sel in selectors:
        try:
            loc = page.locator(sel).first
            if loc.count() > 0 and loc.is_visible(timeout=500):
                return sel
        except Exception:
            continue
    return None


def main() -> int:
    args = parse_args()
    if not os.environ.get("PLAYWRIGHT_BROWSERS_PATH"):
        os.environ["PLAYWRIGHT_BROWSERS_PATH"] = DEFAULT_BROWSERS_PATH

    from playwright.sync_api import sync_playwright

    results: list[dict] = []
    console_errors: list[str] = []

    def record(name: str, status: str, note: str) -> None:
        results.append({"name": name, "status": status, "note": note})
        print(f"[interactive] {name}: {status} - {note}")

    with sync_playwright() as p:
        browser = p.chromium.launch(headless=True, args=["--no-sandbox", "--disable-dev-shm-usage"])
        context = browser.new_context(viewport=VIEWPORT, device_scale_factor=1)
        page = context.new_page()
        page.set_default_timeout(args.timeout)
        page.on("console", lambda msg: console_errors.append(msg.text) if msg.type == "error" else None)

        # 1) Settings overlay open + Escape close
        try:
            page.goto(args.url, wait_until="load", timeout=args.timeout)
            try:
                page.wait_for_load_state("networkidle", timeout=5000)
            except Exception:
                pass
            page.wait_for_timeout(600)

            settings_selectors = [
                'button:has-text("设置")',
                'button:has-text("Settings")',
                '[role="button"]:has-text("设置")',
                '[role="button"]:has-text("Settings")',
                'button[aria-label*="设置"]',
                'button[title*="设置"]',
                'button[aria-label*="Settings" i]',
                'button[title*="Settings" i]',
                '[data-testid*="settings" i]',
                'button:has-text("⚙")',
            ]
            overlay_selectors = [
                '[role="dialog"]',
                'dialog[open]',
                '.modal',
                '[class*="settings-panel" i]',
                '[class*="settings-modal" i]',
                '[class*="settings-overlay" i]',
                '[data-testid*="settings-dialog" i]',
                '[data-testid*="settings-panel" i]',
                '[aria-modal="true"]',
            ]

            clicked = find_and_click(page, settings_selectors, 3000)
            if not clicked:
                record("settings-open", "skip", "no settings button found")
            else:
                page.wait_for_timeout(500)
                shown = overlay_visible(page, overlay_selectors)
                if shown:
                    record("settings-open", "ok", f"clicked={clicked!r}; overlay={shown!r}")
                else:
                    # Fallback: check if page changed/any text like 设置 appeared in a panel
                    body_has = page.evaluate(
                        """() => {
                            const els = Array.from(document.querySelectorAll('[role="dialog"], dialog, .modal, [class*="settings" i], [class*="overlay" i]'));
                            return els.some(el => {
                                const r = el.getBoundingClientRect();
                                return r.width > 0 && r.height > 0;
                            });
                        }"""
                    )
                    record(
                        "settings-open",
                        "ok" if body_has else "error",
                        f"clicked={clicked!r}; overlay_detected={body_has}",
                    )

                page.keyboard.press("Escape")
                page.wait_for_timeout(500)
                still = overlay_visible(page, overlay_selectors)
                record(
                    "settings-close-escape",
                    "ok" if still is None else "error",
                    f"visible_after_escape={still!r}",
                )
        except Exception as exc:
            record("settings-open", "error", f"{type(exc).__name__}: {exc}")

        # 2) Command palette Ctrl/Cmd+K open, filter text, Escape close
        try:
            # Ensure clean state
            page.keyboard.press("Escape")
            page.wait_for_timeout(200)

            palette_selectors = [
                '[role="dialog"][class*="command" i]',
                '[class*="command-palette" i]',
                '[class*="commandPalette" i]',
                '[class*="cmdk" i]',
                '[data-testid*="command-palette" i]',
                '[data-testid*="command" i]',
                '[role="combobox"]',
                '[role="dialog"] input',
                '[role="dialog"]',
                'dialog[open]',
                '.modal',
            ]
            palette_input_selectors = [
                '[role="combobox"]',
                '[class*="command" i] input',
                '[class*="cmdk" i] input',
                '[role="dialog"] input',
                'input[placeholder*="搜索"]',
                'input[placeholder*="Search" i]',
                'input[placeholder*="命令"]',
                'input[placeholder*="Command" i]',
            ]

            opened = False
            used_combo = ""
            for combo in ("Control+k", "Meta+k"):
                page.keyboard.press(combo)
                page.wait_for_timeout(450)
                shown = overlay_visible(page, palette_selectors)
                if shown:
                    opened = True
                    used_combo = combo
                    record("command-palette-open", "ok", f"shortcut={combo}; palette={shown!r}")
                    break
            if not opened:
                record("command-palette-open", "skip", "Ctrl+K/Meta+K did not open a detectable palette")

            if opened:
                filter_text = "设置"
                inp = None
                for sel in palette_input_selectors:
                    try:
                        loc = page.locator(sel).first
                        if loc.count() > 0 and loc.is_visible(timeout=700):
                            inp = loc
                            break
                    except Exception:
                        continue
                if inp is None:
                    record("command-palette-filter", "skip", "palette opened but no visible input found")
                else:
                    inp.click(timeout=1500)
                    inp.fill(filter_text, timeout=2000)
                    page.wait_for_timeout(400)
                    try:
                        val = inp.input_value(timeout=1000)
                    except Exception:
                        val = inp.inner_text(timeout=1000)
                    record(
                        "command-palette-filter",
                        "ok" if filter_text in (val or "") else "error",
                        f"typed={filter_text!r}; value={val!r}",
                    )

                page.keyboard.press("Escape")
                page.wait_for_timeout(500)
                still = overlay_visible(page, palette_selectors)
                record(
                    "command-palette-close-escape",
                    "ok" if still is None else "error",
                    f"visible_after_escape={still!r}; shortcut={used_combo}",
                )
        except Exception as exc:
            record("command-palette", "error", f"{type(exc).__name__}: {exc}")

        browser.close()

    report = {
        "url": args.url,
        "viewport": VIEWPORT,
        "generated_at": time.strftime("%Y-%m-%dT%H:%M:%S%z"),
        "results": results,
        "console_error_count": len(console_errors),
        "console_errors_first5": console_errors[:5],
    }
    payload = json.dumps(report, ensure_ascii=False, indent=2)
    print("\n=== Interactive JSON ===")
    print(payload)

    if args.out:
        out_path = Path(args.out)
        if out_path.exists() and out_path.is_dir():
            out_path = out_path / "interactive-report.json"
        elif args.out.endswith(os.sep) or args.out.endswith("/"):
            out_path.mkdir(parents=True, exist_ok=True)
            out_path = out_path / "interactive-report.json"
        else:
            out_path.parent.mkdir(parents=True, exist_ok=True)
        out_path.write_text(payload, encoding="utf-8")
        print(f"Report written to {out_path}")

    return 0


if __name__ == "__main__":
    sys.exit(main())
