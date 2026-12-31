#!/usr/bin/env node
/**
 * SuperIU WebUI multi-size screenshot helper (zero third-party npm deps).
 *
 * Backends, in order of preference:
 *   1. Python Playwright (`python3 -c "import playwright"`), using chromium
 *      headless with `page.goto(url, wait_until="networkidle")`,
 *      `page.wait_for_timeout(600)` and `page.screenshot(...)`.
 *   2. A local Chromium/Chrome binary via CLI `--headless --screenshot`
 *      (probes chromium, chromium-browser, google-chrome, google-chrome-stable,
 *      plus Playwright's cached Chromium binaries).
 *
 * Defaults: 7 common pages (`?page=...`), 1440x900 and 1120x800, light + dark.
 *
 * Usage:
 *   node scripts/webui-shots.mjs --url http://127.0.0.1:8787 --out /tmp/shots
 *   node scripts/webui-shots.mjs --url http://127.0.0.1:8787 \
 *     --queries "chat=page=chat&project=demo,inbox=page=inbox"
 */
import { spawnSync } from "node:child_process";
import fs from "node:fs";
import os from "node:os";
import path from "node:path";

const DEFAULT_URL = process.env.WEBUI_URL || "http://127.0.0.1:8787/";
const DEFAULT_OUT = "webui-shots";
const DEFAULT_SIZES = [
  { width: 1440, height: 900 },
  { width: 1120, height: 800 },
];
const DEFAULT_THEMES = ["light", "dark"];
const DEFAULT_QUERIES = [
  { name: "chat", query: "page=chat" },
  { name: "inbox", query: "page=inbox" },
  { name: "tasks", query: "page=tasks" },
  { name: "thread", query: "page=thread" },
  { name: "context", query: "page=context" },
  { name: "diff", query: "page=diff" },
  { name: "settings", query: "page=settings" },
];

const HELP = `SuperIU WebUI screenshot tool

Options:
  --url <base>          Base WebUI URL (default: ${DEFAULT_URL})
  --out <dir>           Output directory (default: ${DEFAULT_OUT})
  --queries <list>      Comma-separated "name=queryString" entries.
                        Query strings may contain '&' and '=':
                        "chat=page=chat&project=demo,inbox=page=inbox"
                        If an entry has no '=', it is used as both name and query.
  --sizes <list>        Comma-separated WIDTHxHEIGHT (default: 1440x900,1120x800)
  --themes <list>       Comma-separated "light,dark" (default: light,dark)
  --timeout <ms>        Navigation timeout per page (default: 30000)
  --wait <ms>           Extra settle wait after load (default: 600)
  --browser <path>      Explicit Chromium/Chrome binary for CLI fallback
  --help                Show this help

Default pages:
${DEFAULT_QUERIES.map((q) => `  ${q.name.padEnd(10)} ?${q.query}`).join("\n")}
`;

function parseArgs(argv) {
  const opts = {
    url: DEFAULT_URL,
    out: DEFAULT_OUT,
    queries: DEFAULT_QUERIES,
    sizes: DEFAULT_SIZES,
    themes: DEFAULT_THEMES,
    timeout: 30000,
    wait: 600,
    browser: "",
    help: false,
  };

  const takeValue = (i, flag) => {
    const next = argv[i + 1];
    if (next === undefined || next.startsWith("--")) {
      throw new Error(`Missing value for ${flag}`);
    }
    return next;
  };

  for (let i = 0; i < argv.length; i++) {
    const arg = argv[i];
    const eq = arg.indexOf("=");
    const flag = eq === -1 ? arg : arg.slice(0, eq);
    const inline = eq === -1 ? undefined : arg.slice(eq + 1);
    const valueOf = () => {
      if (inline !== undefined) return inline;
      const v = takeValue(i, flag);
      i++;
      return v;
    };

    switch (flag) {
      case "--help":
      case "-h":
        opts.help = true;
        break;
      case "--url":
        opts.url = valueOf();
        break;
      case "--out":
        opts.out = valueOf();
        break;
      case "--queries":
        opts.queries = parseQueries(valueOf());
        break;
      case "--sizes":
        opts.sizes = parseSizes(valueOf());
        break;
      case "--themes":
        opts.themes = parseThemes(valueOf());
        break;
      case "--timeout":
        opts.timeout = parsePositiveInt(valueOf(), "--timeout");
        break;
      case "--wait":
        opts.wait = parseNonNegativeInt(valueOf(), "--wait");
        break;
      case "--browser":
        opts.browser = valueOf();
        break;
      default:
        throw new Error(`Unknown option: ${arg}`);
    }
  }
  return opts;
}

function parsePositiveInt(value, flag) {
  const n = Number.parseInt(value, 10);
  if (!Number.isFinite(n) || n <= 0) {
    throw new Error(`${flag} must be a positive integer, got "${value}"`);
  }
  return n;
}

function parseNonNegativeInt(value, flag) {
  const n = Number.parseInt(value, 10);
  if (!Number.isFinite(n) || n < 0) {
    throw new Error(`${flag} must be a non-negative integer, got "${value}"`);
  }
  return n;
}

function parseSizes(raw) {
  const sizes = raw
    .split(",")
    .map((part) => part.trim())
    .filter(Boolean)
    .map((part) => {
      const match = /^(\d+)x(\d+)$/i.exec(part);
      if (!match) {
        throw new Error(`Invalid size "${part}", expected WIDTHxHEIGHT (e.g. 1440x900)`);
      }
      return { width: Number(match[1]), height: Number(match[2]) };
    });
  if (sizes.length === 0) throw new Error("--sizes must contain at least one WIDTHxHEIGHT");
  return sizes;
}

function parseThemes(raw) {
  const themes = raw
    .split(",")
    .map((part) => part.trim().toLowerCase())
    .filter(Boolean);
  if (themes.length === 0) throw new Error("--themes must contain light and/or dark");
  for (const theme of themes) {
    if (theme !== "light" && theme !== "dark") {
      throw new Error(`Invalid theme "${theme}", expected light or dark`);
    }
  }
  return [...new Set(themes)];
}

function parseQueries(raw) {
  const entries = raw
    .split(",")
    .map((part) => part.trim())
    .filter(Boolean);
  if (entries.length === 0) {
    throw new Error('--queries must not be empty, e.g. "chat=page=chat,inbox=page=inbox"');
  }
  return entries.map((entry) => {
    const eq = entry.indexOf("=");
    if (eq === -1) {
      return { name: sanitizeName(entry), query: entry };
    }
    const name = entry.slice(0, eq).trim() || "page";
    const query = entry.slice(eq + 1).trim();
    return { name: sanitizeName(name), query };
  });
}

function sanitizeName(name) {
  return (
    String(name)
      .trim()
      .replace(/[^a-zA-Z0-9._-]+/g, "-")
      .replace(/^-+|-+$/g, "") || "page"
  );
}

function buildUrl(base, query) {
  const url = new URL(base);
  const params = new URLSearchParams(url.search);
  const extra = new URLSearchParams(query);
  for (const [key, value] of extra) params.set(key, value);
  url.search = params.toString();
  return url.toString();
}

function buildJobs(opts) {
  const jobs = [];
  for (const page of opts.queries) {
    const url = buildUrl(opts.url, page.query);
    for (const size of opts.sizes) {
      for (const theme of opts.themes) {
        const filename = `${page.name}-${size.width}x${size.height}-${theme}.png`;
        jobs.push({
          name: page.name,
          url,
          width: size.width,
          height: size.height,
          theme,
          out: path.join(opts.out, filename),
        });
      }
    }
  }
  return jobs;
}

function hasPythonPlaywright() {
  for (const cmd of ["python3", "python"]) {
    const probe = spawnSync(
      cmd,
      ["-c", "from playwright.sync_api import sync_playwright"],
      { stdio: "ignore" },
    );
    if (probe.status === 0) return cmd;
  }
  return null;
}

function isExecutable(file) {
  try {
    fs.accessSync(file, fs.constants.X_OK);
    return fs.statSync(file).isFile();
  } catch {
    return false;
  }
}

function playwrightCacheCandidates() {
  // Prefer chrome-headless-shell: it is purpose-built for screenshots and
  // avoids the full Chrome first-run/GCM/dbus work that can hang headless.
  const headlessShells = [];
  const fullChromes = [];
  const roots = [
    process.env.PLAYWRIGHT_BROWSERS_PATH,
    path.join(os.homedir(), ".cache", "ms-playwright"),
    path.join(os.homedir(), "Library", "Caches", "ms-playwright"),
  ].filter(Boolean);

  for (const root of roots) {
    let entries;
    try {
      entries = fs.readdirSync(root, { withFileTypes: true });
    } catch {
      continue;
    }
    for (const entry of entries) {
      if (!entry.isDirectory()) continue;
      const dir = path.join(root, entry.name);
      if (entry.name.startsWith("chromium_headless_shell-")) {
        const candidates = [
          path.join(dir, "chrome-headless-shell-linux64", "chrome-headless-shell"),
          path.join(dir, "chrome-headless-shell-linux", "chrome-headless-shell"),
        ];
        for (const c of candidates) if (isExecutable(c)) headlessShells.push(c);
      } else if (entry.name.startsWith("chromium-")) {
        const candidates = [
          path.join(dir, "chrome-linux64", "chrome"),
          path.join(dir, "chrome-linux", "chrome"),
          path.join(dir, "chrome-mac", "Chromium.app", "Contents", "MacOS", "Chromium"),
        ];
        for (const c of candidates) if (isExecutable(c)) fullChromes.push(c);
      }
    }
  }
  return [...headlessShells, ...fullChromes];
}

function findChromium(explicitPath) {
  if (explicitPath) {
    if (!isExecutable(explicitPath)) {
      throw new Error(`--browser is not executable: ${explicitPath}`);
    }
    return explicitPath;
  }

  const envCandidates = [
    process.env.WEBUI_CHROMIUM,
    process.env.CHROME_BIN,
    process.env.CHROMIUM_BIN,
  ].filter(Boolean);

  const pathNames = [
    "chromium",
    "chromium-browser",
    "google-chrome",
    "google-chrome-stable",
    "chrome",
    "chrome-headless-shell",
  ];
  const pathDirs = (process.env.PATH || "").split(path.delimiter).filter(Boolean);
  const pathCandidates = [];
  for (const name of pathNames) {
    for (const dir of pathDirs) {
      pathCandidates.push(path.join(dir, name));
    }
  }

  const candidates = [
    ...envCandidates,
    ...pathCandidates,
    ...playwrightCacheCandidates(),
  ];

  for (const candidate of candidates) {
    if (isExecutable(candidate)) return candidate;
  }
  return null;
}

const PYTHON_PLAYWRIGHT = String.raw`
import json
import sys

cfg = json.load(sys.stdin)
from playwright.sync_api import sync_playwright

timeout = int(cfg.get("timeout", 30000))
wait = int(cfg.get("wait", 600))
failed = 0

with sync_playwright() as p:
    browser = p.chromium.launch(
        headless=True,
        args=["--no-sandbox", "--disable-dev-shm-usage"],
    )
    try:
        for job in cfg["jobs"]:
            context = browser.new_context(
                viewport={"width": job["width"], "height": job["height"]},
                color_scheme="dark" if job["theme"] == "dark" else "light",
            )
            page = context.new_page()
            try:
                try:
                    page.goto(job["url"], wait_until="networkidle", timeout=timeout)
                except Exception as exc:
                    print(
                        f"[webui-shots] networkidle failed for {job['url']}: {exc}; retrying with load",
                        file=sys.stderr,
                    )
                    page.goto(job["url"], wait_until="load", timeout=timeout)
                if job["theme"] == "dark":
                    page.evaluate(
                        "document.documentElement.setAttribute('data-theme', 'dark');"
                        "document.documentElement.style.colorScheme = 'dark';"
                    )
                page.wait_for_timeout(wait)
                page.screenshot(path=job["out"], full_page=False)
                print(f"[webui-shots] {job['out']}")
            except Exception as exc:
                failed += 1
                print(f"[webui-shots] FAILED {job['url']}: {exc}", file=sys.stderr)
            finally:
                context.close()
    finally:
        browser.close()

sys.exit(1 if failed else 0)
`;

function runPythonPlaywright(pythonCmd, jobs, opts) {
  const config = { jobs, timeout: opts.timeout, wait: opts.wait };
  const result = spawnSync(pythonCmd, ["-c", PYTHON_PLAYWRIGHT], {
    input: JSON.stringify(config),
    stdio: ["pipe", "inherit", "inherit"],
    maxBuffer: 16 * 1024 * 1024,
  });
  if (result.error) throw result.error;
  return result.status === 0;
}

function runChromiumCli(bin, jobs, opts) {
  const profileDir = fs.mkdtempSync(path.join(os.tmpdir(), "webui-shots-"));
  let failed = 0;
  try {
    const isHeadlessShell = /headless[-_]shell/i.test(path.basename(bin));
    for (const job of jobs) {
      const args = [
        "--no-sandbox",
        "--disable-gpu",
        "--disable-dev-shm-usage",
        "--no-first-run",
        "--disable-background-networking",
        "--disable-component-update",
        "--disable-sync",
        "--disable-default-apps",
        "--disable-extensions",
        "--force-device-scale-factor=1",
        "--window-size=" + job.width + "," + job.height,
        "--virtual-time-budget=" + Math.max(3000, opts.wait + 2500),
        "--user-data-dir=" + profileDir,
      ];
      if (!isHeadlessShell) args.unshift("--headless=new");
      if (job.theme === "dark") args.push("--blink-settings=preferredColorScheme=0");
      args.push("--screenshot=" + job.out, job.url);

      const result = spawnSync(bin, args, {
        encoding: "utf8",
        timeout: Math.max(opts.timeout + 10000, 20000),
      });
      if (result.error) {
        failed++;
        console.error(`[webui-shots] FAILED ${job.url}: ${result.error.message}`);
        continue;
      }

      if (result.status !== 0 || !fs.existsSync(job.out)) {
        failed++;
        const detail = (result.stderr || result.stdout || "").trim().split("\n").slice(-6).join("\n");
        console.error(`[webui-shots] FAILED ${job.url} (exit ${result.status})`);
        if (detail) console.error(detail);
      } else {
        console.log(`[webui-shots] ${job.out}`);
      }
    }
  } finally {
    fs.rmSync(profileDir, { recursive: true, force: true });
  }
  return failed === 0;
}

function main() {
  let opts;
  try {
    opts = parseArgs(process.argv.slice(2));
  } catch (error) {
    console.error(`[webui-shots] ${error.message}`);
    console.error("Run with --help for usage.");
    process.exit(2);
  }

  if (opts.help) {
    console.log(HELP);
    return;
  }

  let jobs;
  try {
    jobs = buildJobs(opts);
  } catch (error) {
    console.error(`[webui-shots] ${error.message}`);
    process.exit(2);
  }

  fs.mkdirSync(opts.out, { recursive: true });
  console.log(
    `[webui-shots] ${jobs.length} screenshots -> ${path.resolve(opts.out)} (base ${opts.url})`,
  );

  const pythonCmd = hasPythonPlaywright();
  if (pythonCmd) {
    console.log(`[webui-shots] backend: Python Playwright (${pythonCmd})`);
    if (runPythonPlaywright(pythonCmd, jobs, opts)) return;
    console.error("[webui-shots] Python Playwright failed; trying Chromium CLI fallback...");
  } else {
    console.log("[webui-shots] Python Playwright not found; trying Chromium CLI fallback...");
  }

  let bin = null;
  try {
    bin = findChromium(opts.browser);
  } catch (error) {
    console.error(`[webui-shots] ${error.message}`);
    process.exit(2);
  }

  if (!bin) {
    console.error(
      "[webui-shots] No usable headless browser found.\n" +
        "  - Python Playwright is not importable by python3.\n" +
        "  - No chromium/chromium-browser/google-chrome/google-chrome-stable in PATH,\n" +
        "    no Playwright cached Chromium under ~/.cache/ms-playwright.\n" +
        "  Pass --browser /path/to/chrome or install a browser without sudo.",
    );
    process.exit(1);
  }

  console.log(`[webui-shots] backend: Chromium CLI (${bin})`);
  if (runChromiumCli(bin, jobs, opts)) return;

  console.error("[webui-shots] One or more screenshots failed.");
  process.exit(1);
}

main();
