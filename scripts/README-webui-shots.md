# WebUI 多尺寸截图工具

`scripts/webui-shots.mjs` 一键截取 SuperIU WebUI 的常用页面，默认覆盖 **1440×900** 与 **1120×800** 两组视口，以及 **亮色 / 暗色** 两套主题。脚本只使用 Node 内置模块，不需要安装任何 npm 依赖。

## 快速开始

```sh
# 最常用：指定服务地址和输出目录
node scripts/webui-shots.mjs --url http://127.0.0.1:8787 --out /tmp/webui-shots

# 只截某个页面（?page=inbox）
node scripts/webui-shots.mjs --url http://127.0.0.1:8787 --out /tmp/shots \
  --queries "inbox=page=inbox"

# 自定义多个页面，query string 里可以继续带 & 和 =
node scripts/webui-shots.mjs --url http://127.0.0.1:8787 --out /tmp/shots \
  --queries "chat=page=chat&project=demo,inbox=page=inbox,tasks=page=tasks"

# 只拍亮色 1440×900
node scripts/webui-shots.mjs --url http://127.0.0.1:8787 --out /tmp/shots \
  --sizes 1440x900 --themes light
```

## 参数

| 参数 | 默认值 | 说明 |
| --- | --- | --- |
| `--url <base>` | `WEBUI_URL` 或 `http://127.0.0.1:8787/` | WebUI 根地址；每个页面的 query 会合并到 URL 上 |
| `--out <dir>` | `webui-shots` | 截图输出目录，自动创建 |
| `--queries <list>` | 见下表 | 逗号分隔的 `name=queryString`；queryString 可含 `&`、`=`。如果条目里没有 `=`，则整条同时作为 name 和 query |
| `--sizes <list>` | `1440x900,1120x800` | 逗号分隔的 `宽x高` |
| `--themes <list>` | `light,dark` | 逗号分隔，支持 `light`、`dark` |
| `--timeout <ms>` | `30000` | 单页导航超时 |
| `--wait <ms>` | `600` | 页面加载后的额外等待（动画/字体稳定） |
| `--browser <path>` | 自动探测 | 指定 CLI 回退使用的 Chromium/Chrome 可执行文件 |
| `--help` | - | 打印帮助 |

默认页面（通过 `?page=...` 传入）：

| 名称 | query string |
| --- | --- |
| `chat` | `page=chat` |
| `inbox` | `page=inbox` |
| `tasks` | `page=tasks` |
| `thread` | `page=thread` |
| `context` | `page=context` |
| `diff` | `page=diff` |
| `settings` | `page=settings` |

输出文件命名：`<name>-<width>x<height>-<theme>.png`，例如 `chat-1440x900-light.png`、`inbox-1120x800-dark.png`。

## 截图后端

脚本按以下顺序自动选择，无需手动切换：

### 1. Python Playwright（优先）

检测方式：

```sh
python3 -c "from playwright.sync_api import sync_playwright"
```

可用时，脚本通过 `python3 -c <内嵌代码>` 启动 Chromium headless，对每个任务执行：

```python
page.goto(url, wait_until="networkidle", timeout=timeout)
page.wait_for_timeout(600)
page.screenshot(path=out, full_page=False)
```

暗色任务会同时设置 `color_scheme="dark"`，并在加载后给 `<html>` 写入 `data-theme="dark"` 与 `color-scheme: dark`。如果 `networkidle` 超时，会打印警告并退回 `wait_until="load"` 继续截图。

> 脚本只检测 Playwright 是否可导入，**不会**执行 `playwright install` 或下载浏览器。

### 2. Chromium / Chrome CLI（回退）

当 Python Playwright 不可用时，脚本依次探测：

- `--browser <path>`、环境变量 `WEBUI_CHROMIUM` / `CHROME_BIN` / `CHROMIUM_BIN`
- `PATH` 中的 `chromium`、`chromium-browser`、`google-chrome`、`google-chrome-stable`、`chrome`、`chrome-headless-shell`
- Playwright 缓存目录（`~/.cache/ms-playwright` 或 `PLAYWRIGHT_BROWSERS_PATH`）中的 `chromium-*/chrome-linux*/chrome` 与 `chromium_headless_shell-*/chrome-headless-shell-linux*/chrome-headless-shell`

CLI 调用形如：

```sh
<chrome> --headless=new --no-sandbox --disable-gpu --disable-dev-shm-usage \
  --force-device-scale-factor=1 --window-size=1440,900 \
  --virtual-time-budget=3100 --user-data-dir=<tmp> \
  --screenshot=/tmp/shots/chat-1440x900-light.png \
  'http://127.0.0.1:8787/?page=chat'
```

暗色任务会额外加 `--blink-settings=preferredColorScheme=0`，让 `prefers-color-scheme: dark` 生效。CLI 无法注入 `data-theme`，因此 **WebUI 应至少响应 `prefers-color-scheme: dark`**，或提供 `?theme=dark` 之类的入口；若只认 `[data-theme="dark"]`，请优先使用 Python Playwright。

## 常见问题

- **`No usable headless browser found`**：说明 Python Playwright 不可导入，且 PATH/缓存里也没有 Chromium。可以 `--browser /path/to/chrome` 指定已有浏览器；无需 sudo 或全局 pip 安装。
- **截图是空白或旧页面**：WebUI 可能有 WebSocket/长连接，或前端路由需要更久初始化。可增大 `--wait 1500`；如果 `networkidle` 超时，脚本会自动回退到 `load`。
- **想拍单页**：用 `--queries "name=page=xxx"`，脚本会只拍该页面。
- **想拍特定项目**：在 query string 里加参数，如 `--queries "chat=page=chat&project=my-proj"`。
