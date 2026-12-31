#!/usr/bin/env python3
"""SuperIU WebUI 端到端（E2E）视觉与交互验收脚本。

用法：
  export PLAYWRIGHT_BROWSERS_PATH=/root/.local/share/webui-tools/browsers
  /root/.local/share/webui-tools/venv/bin/python scripts/e2e-webui-check.py \
      --url http://127.0.0.1:<port> --out /tmp/webui-shots

依赖：Python Playwright（隔离环境 /root/.local/share/webui-tools/venv）。
脚本只读页面、不提交任何表单；最后一步只输入草稿并清空，不会触发模型调用。
"""
from __future__ import annotations

import argparse
import json
import os
import sys
import time
import traceback
from pathlib import Path
from urllib.parse import parse_qsl, urlencode, urlsplit, urlunsplit

DEFAULT_BROWSERS_PATH = "/root/.local/share/webui-tools/browsers"
DEFAULT_DRAFT = "E2E 验收测试消息（请忽略）"
VIEWPORT = {"width": 1440, "height": 900}


def parse_args() -> argparse.Namespace:
    ap = argparse.ArgumentParser(description="SuperIU WebUI E2E visual/interaction check")
    ap.add_argument("--url", required=True, help="WebUI base URL, e.g. http://127.0.0.1:3000")
    ap.add_argument("--out", required=True, help="Output directory for screenshots and report.json")
    ap.add_argument(
        "--venv-browser",
        action="store_true",
        help="Use isolated browsers path (default: PLAYWRIGHT_BROWSERS_PATH env or %s)" % DEFAULT_BROWSERS_PATH,
    )
    ap.add_argument("--timeout", type=int, default=15000, help="Per-step timeout in ms (default 15000)")
    return ap.parse_args()


def with_query_param(url: str, key: str, value: str) -> str:
    parts = urlsplit(url)
    query = dict(parse_qsl(parts.query, keep_blank_values=True))
    query[key] = value
    return urlunsplit((parts.scheme, parts.netloc, parts.path, urlencode(query), parts.fragment))


def visible_main_text(page, limit: int = 200) -> str:
    """Return first `limit` chars of visible main-area text."""
    try:
        text = page.evaluate(
            """(limit) => {
                const candidates = [
                    'main', '[role="main"]', '#main', '.main', 'article',
                    '[data-testid="chat"]', 'body'
                ];
                for (const sel of candidates) {
                    const el = document.querySelector(sel);
                    if (el) {
                        const t = (el.innerText || '').replace(/\\s+/g, ' ').trim();
                        if (t) return t.slice(0, limit);
                    }
                }
                return (document.body.innerText || '').replace(/\\s+/g, ' ').trim().slice(0, limit);
            }""",
            limit,
        )
        return text or ""
    except Exception:
        return ""


def wait_page_stable(page, timeout_ms: int) -> None:
    """Best-effort wait for page load/network idle and short render settle."""
    try:
        page.wait_for_load_state("domcontentloaded", timeout=timeout_ms)
    except Exception:
        pass
    try:
        page.wait_for_load_state("networkidle", timeout=min(5000, timeout_ms))
    except Exception:
        pass
    try:
        page.wait_for_timeout(800)
    except Exception:
        pass


def is_dark_theme(page) -> bool | None:
    """Heuristic detection of dark theme; returns None if unknown."""
    try:
        return page.evaluate(
            """() => {
                const html = document.documentElement;
                const body = document.body;
                const cls = ((html.className || '') + ' ' + (body ? body.className : '')).toLowerCase();
                if (/\\bdark\\b|theme-dark|dark-theme/.test(cls)) return true;
                if (/\\blight\\b|theme-light|light-theme/.test(cls)) return false;
                const scheme = (getComputedStyle(html).colorScheme || '') + ' ' + (getComputedStyle(html).getPropertyValue('--theme') || '');
                if (/dark/.test(scheme.toLowerCase())) return true;
                const parse = (el) => {
                    if (!el) return null;
                    const bg = getComputedStyle(el).backgroundColor || '';
                    const m = bg.match(/rgba?\\((\\d+),\\s*(\\d+),\\s*(\\d+)(?:,\\s*([\\d.]+))?/);
                    if (!m) return null;
                    if (m[4] !== undefined && Number(m[4]) === 0) return null;
                    if (bg === 'transparent') return null;
                    return 0.2126 * Number(m[1]) + 0.7152 * Number(m[2]) + 0.0722 * Number(m[3]);
                };
                const bodyLum = parse(body);
                if (bodyLum !== null) return bodyLum < 90;
                const htmlLum = parse(html);
                if (htmlLum !== null) return htmlLum < 90;
                return null;
            }"""
        )
    except Exception:
        return None


def find_and_click(page, selectors: list[str], timeout_ms: int = 2500) -> str | None:
    """Try selectors in order; click first visible match. Returns matched selector/description."""
    per_try = max(400, timeout_ms // max(1, len(selectors)))
    for sel in selectors:
        try:
            loc = page.locator(sel).first
            if loc.count() == 0:
                continue
            if not loc.is_visible(timeout=per_try):
                continue
            loc.scroll_into_view_if_needed(timeout=per_try)
            loc.click(timeout=per_try)
            return sel
        except Exception:
            continue
    return None


def text_button_selectors(words: list[str]) -> list[str]:
    """Build loose selectors for buttons/links/nav items containing given text."""
    sels: list[str] = []
    for w in words:
        sels += [
            f'button:has-text("{w}")',
            f'[role="button"]:has-text("{w}")',
            f'a:has-text("{w}")',
            f'[role="tab"]:has-text("{w}")',
            f'nav :text("{w}")',
            f'[aria-label*="{w}" i]',
            f'[title*="{w}" i]',
        ]
    return sels


def click_text_or_return(page, words: list[str], timeout_ms: int = 2500) -> str | None:
    """Click a loose text/aria match, falling back to evaluating click on matching elements."""
    matched = find_and_click(page, text_button_selectors(words), timeout_ms)
    if matched:
        return matched
    # Fallback: any visible element whose exact innerText/aria-label/title matches a word
    try:
        clicked = page.evaluate(
            """(words) => {
                const visible = (el) => {
                    const r = el.getBoundingClientRect();
                    const s = getComputedStyle(el);
                    return r.width > 0 && r.height > 0 && s.visibility !== 'hidden' && s.display !== 'none';
                };
                const all = Array.from(document.querySelectorAll('button, a, [role="button"], [role="tab"], [role="menuitem"], li, div, span'));
                for (const w of words) {
                    const lw = w.toLowerCase();
                    for (const el of all) {
                        if (!visible(el)) continue;
                        const txt = (el.innerText || '').trim();
                        const aria = (el.getAttribute('aria-label') || el.getAttribute('title') || '').toLowerCase();
                        if (txt && txt.length <= 40 && txt.toLowerCase().includes(lw)) {
                            el.click();
                            return txt;
                        }
                        if (aria && aria.includes(lw)) {
                            el.click();
                            return aria;
                        }
                    }
                }
                return null;
            }""",
            words,
        )
        return clicked
    except Exception:
        return None


def main() -> int:
    args = parse_args()
    if not os.environ.get("PLAYWRIGHT_BROWSERS_PATH"):
        os.environ["PLAYWRIGHT_BROWSERS_PATH"] = DEFAULT_BROWSERS_PATH

    try:
        from playwright.sync_api import sync_playwright
    except Exception as exc:
        print(f"ERROR: cannot import playwright: {exc}", file=sys.stderr)
        return 2

    out_dir = Path(args.out)
    out_dir.mkdir(parents=True, exist_ok=True)

    steps: list[dict] = []
    console_errors: list[str] = []
    page_errors: list[str] = []
    page_title = ""
    main_text_preview = ""

    def record(name: str, status: str, screenshot_path: str | None, note: str) -> None:
        steps.append(
            {
                "name": name,
                "status": status,
                "screenshot_path": screenshot_path,
                "note": note,
            }
        )
        print(f"[step] {name}: {status} - {note}")

    def snap(page, filename: str) -> str:
        path = out_dir / filename
        page.screenshot(path=str(path), full_page=False)
        return str(path)

    with sync_playwright() as p:
        browser = p.chromium.launch(
            headless=True,
            args=["--no-sandbox", "--disable-dev-shm-usage"],
        )
        context = browser.new_context(viewport=VIEWPORT, device_scale_factor=1)
        page = context.new_page()
        page.set_default_timeout(args.timeout)

        page.on(
            "console",
            lambda msg: console_errors.append(msg.text)
            if msg.type == "error"
            else None,
        )
        page.on("pageerror", lambda err: page_errors.append(str(err)))

        # ------------------------------------------------------------
        # a) 01-chat-light.png
        # ------------------------------------------------------------
        try:
            page.goto(args.url, wait_until="load", timeout=args.timeout)
            wait_page_stable(page, args.timeout)

            # If the page supports ?theme=light and currently looks dark, adapt via URL param.
            if is_dark_theme(page) is True:
                light_url = with_query_param(args.url, "theme", "light")
                try:
                    page.goto(light_url, wait_until="load", timeout=args.timeout)
                    wait_page_stable(page, args.timeout)
                except Exception:
                    pass

            page_title = page.title()
            main_text_preview = visible_main_text(page, 200)
            shot = snap(page, "01-chat-light.png")
            record(
                "01-chat-light",
                "ok",
                shot,
                f"title={page_title!r}; text={main_text_preview[:120]!r}",
            )
        except Exception as exc:
            shot = None
            try:
                shot = snap(page, "01-chat-light.png")
            except Exception:
                pass
            record("01-chat-light", "error", shot, f"{type(exc).__name__}: {exc}")

        # ------------------------------------------------------------
        # b) 02-chat-dark.png
        # ------------------------------------------------------------
        try:
            before = is_dark_theme(page)
            dark_url = with_query_param(args.url, "theme", "dark")
            note_parts: list[str] = []
            try:
                page.goto(dark_url, wait_until="load", timeout=args.timeout)
                wait_page_stable(page, args.timeout)
                after = is_dark_theme(page)
                note_parts.append(f"url ?theme=dark -> dark={after}")
            except Exception as exc:
                after = before
                note_parts.append(f"url ?theme=dark failed: {exc}")

            if after is not True:
                # Try clicking a theme toggle button.
                toggle_words = ["深色", "暗色", "夜间", "dark", "theme", "主题"]
                sels = text_button_selectors(toggle_words) + [
                    'button[aria-label*="theme" i]',
                    'button[title*="theme" i]',
                    'button[aria-label*="主题"]',
                    'button[title*="主题"]',
                    'button[aria-label*="深色"]',
                    'button[title*="深色"]',
                    '[data-testid*="theme" i]',
                    '[class*="theme-toggle" i]',
                ]
                clicked = find_and_click(page, sels, 3000)
                if clicked:
                    page.wait_for_timeout(500)
                    note_parts.append(f"clicked toggle {clicked} -> dark={is_dark_theme(page)}")
                else:
                    note_parts.append("no theme toggle found; screenshot as-is")

            shot = snap(page, "02-chat-dark.png")
            record("02-chat-dark", "ok", shot, "; ".join(note_parts))
        except Exception as exc:
            shot = None
            try:
                shot = snap(page, "02-chat-dark.png")
            except Exception:
                pass
            record("02-chat-dark", "error", shot, f"{type(exc).__name__}: {exc}")

        # Return to base URL (light) for subsequent interaction steps.
        try:
            page.goto(args.url, wait_until="load", timeout=args.timeout)
            wait_page_stable(page, args.timeout)
        except Exception:
            pass

        # ------------------------------------------------------------
        # c) 03-expand-tool.png
        # ------------------------------------------------------------
        try:
            tool_sels = [
                'button:has-text("Bash")',
                'button:has-text("Edit")',
                'button:has-text("Read")',
                'button:has-text("Write")',
                'button:has-text("Grep")',
                'button:has-text("Glob")',
                '[role="button"]:has-text("Bash")',
                '[role="button"]:has-text("Edit")',
                '[role="button"]:has-text("Read")',
                '[role="button"]:has-text("threads")',
                'details summary',
                '[data-testid*="tool" i]',
                '[class*="tool-card" i] button',
                '[class*="progress" i] button',
                '[class*="step" i] button',
                'button:has-text("工具")',
                'button:has-text("进度")',
            ]
            clicked: list[str] = []
            for sel in tool_sels:
                if len(clicked) >= 2:
                    break
                try:
                    locs = page.locator(sel)
                    count = min(locs.count(), 2 - len(clicked))
                    for i in range(count):
                        loc = locs.nth(i)
                        try:
                            if loc.is_visible(timeout=800):
                                loc.scroll_into_view_if_needed(timeout=800)
                                loc.click(timeout=1200)
                                clicked.append(sel)
                                page.wait_for_timeout(250)
                        except Exception:
                            continue
                except Exception:
                    continue

            if not clicked:
                record(
                    "03-expand-tool",
                    "skip",
                    None,
                    "no tool/progress card or expandable row found",
                )
            else:
                shot = snap(page, "03-expand-tool.png")
                record("03-expand-tool", "ok", shot, f"clicked={clicked}")
        except Exception as exc:
            record("03-expand-tool", "error", None, f"{type(exc).__name__}: {exc}")

        # Helper to return to main chat
        def back_to_chat() -> str:
            clicked = click_text_or_return(
                page,
                ["对话", "聊天", "主对话", "Chat", "Conversation", "返回"],
                2500,
            )
            if clicked:
                page.wait_for_timeout(400)
                return f"returned via {clicked}"
            try:
                page.goto(args.url, wait_until="load", timeout=args.timeout)
                wait_page_stable(page, args.timeout)
                return "returned via goto base url"
            except Exception as exc:
                return f"return failed: {exc}"

        # ------------------------------------------------------------
        # d) 04-inbox.png
        # ------------------------------------------------------------
        try:
            clicked = click_text_or_return(page, ["拍板", "Inbox", "收件箱"], 3000)
            if not clicked:
                record("04-inbox", "skip", None, "no sidebar entry matching 拍板/Inbox")
            else:
                page.wait_for_timeout(600)
                shot = snap(page, "04-inbox.png")
                back_note = back_to_chat()
                record("04-inbox", "ok", shot, f"clicked={clicked!r}; {back_note}")
        except Exception as exc:
            record("04-inbox", "error", None, f"{type(exc).__name__}: {exc}")

        # ------------------------------------------------------------
        # e) 05-board.png
        # ------------------------------------------------------------
        try:
            clicked = click_text_or_return(page, ["看板", "Board"], 3000)
            if not clicked:
                record("05-board", "skip", None, "no sidebar entry matching 看板/Board")
            else:
                page.wait_for_timeout(600)
                shot = snap(page, "05-board.png")
                back_note = back_to_chat()
                record("05-board", "ok", shot, f"clicked={clicked!r}; {back_note}")
        except Exception as exc:
            record("05-board", "error", None, f"{type(exc).__name__}: {exc}")

        # ------------------------------------------------------------
        # f) 06-context-panel.png
        # ------------------------------------------------------------
        try:
            clicked = click_text_or_return(page, ["Context", "上下文", "记忆"], 3000)
            if not clicked:
                record("06-context-panel", "skip", None, "no right-side tab matching Context/记忆")
            else:
                page.wait_for_timeout(600)
                shot = snap(page, "06-context-panel.png")
                record("06-context-panel", "ok", shot, f"clicked={clicked!r}")
        except Exception as exc:
            record("06-context-panel", "error", None, f"{type(exc).__name__}: {exc}")

        # ------------------------------------------------------------
        # g) 07-composer-send.png (input only; never click send)
        # ------------------------------------------------------------
        try:
            composer_sels = [
                "textarea",
                'textarea[placeholder]',
                '[contenteditable="true"][role="textbox"]',
                '[contenteditable="true"]',
                'input[type="text"][placeholder*="消息"]',
                'input[placeholder*="Message" i]',
            ]
            composer = None
            for sel in composer_sels:
                try:
                    loc = page.locator(sel).first
                    if loc.count() > 0 and loc.is_visible(timeout=1200):
                        composer = loc
                        break
                except Exception:
                    continue

            if composer is None:
                record("07-composer-send", "skip", None, "no visible composer textarea/input found")
            else:
                composer.scroll_into_view_if_needed(timeout=1500)
                composer.click(timeout=2000)
                composer.fill(DEFAULT_DRAFT, timeout=3000)
                page.wait_for_timeout(300)
                # Verify text retained
                try:
                    value = composer.input_value(timeout=1500)
                except Exception:
                    value = composer.inner_text(timeout=1500)
                retained = DEFAULT_DRAFT in (value or "")
                shot = snap(page, "07-composer-send.png")
                # Clear draft to avoid accidentally triggering any model call later.
                try:
                    composer.fill("", timeout=2000)
                    cleared = composer.input_value(timeout=1000) == ""
                except Exception:
                    composer.press("Control+A")
                    composer.press("Backspace")
                    cleared = True
                record(
                    "07-composer-send",
                    "ok" if retained else "error",
                    shot,
                    f"draft_retained={retained}; cleared={cleared}; value={value!r}",
                )
        except Exception as exc:
            record("07-composer-send", "error", None, f"{type(exc).__name__}: {exc}")

        browser.close()

    report = {
        "url": args.url,
        "viewport": VIEWPORT,
        "generated_at": time.strftime("%Y-%m-%dT%H:%M:%S%z"),
        "page_title": page_title,
        "main_text_preview": main_text_preview,
        "steps": steps,
        "console_error_count": len(console_errors),
        "console_errors_first5": console_errors[:5],
        "page_error_count": len(page_errors),
        "page_errors_first5": page_errors[:5],
    }
    report_path = out_dir / "report.json"
    report_path.write_text(json.dumps(report, ensure_ascii=False, indent=2), encoding="utf-8")

    # Summary table
    print("\n=== E2E Summary ===")
    print(f"{'STEP':<22} {'STATUS':<8} NOTE")
    print("-" * 80)
    for s in steps:
        note = (s["note"] or "").replace("\n", " ")[:80]
        print(f"{s['name']:<22} {s['status']:<8} {note}")
    print("-" * 80)
    print(f"Report: {report_path}")
    print(f"Page title: {page_title}")
    print(f"Main text preview: {main_text_preview[:200]}")
    print(f"console.error count: {len(console_errors)}")
    for i, err in enumerate(console_errors[:5], 1):
        print(f"  console.error[{i}]: {err[:300]}")
    if page_errors:
        print(f"pageerror count: {len(page_errors)}")
        for i, err in enumerate(page_errors[:5], 1):
            print(f"  pageerror[{i}]: {err[:300]}")

    return 0


if __name__ == "__main__":
    try:
        sys.exit(main())
    except KeyboardInterrupt:
        sys.exit(130)
    except Exception:
        traceback.print_exc()
        sys.exit(1)
