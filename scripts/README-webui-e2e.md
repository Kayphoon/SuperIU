# WebUI E2E 验收脚本

这些脚本使用隔离目录中的 Python Playwright + 无头 Chromium，不会修改系统环境或常驻服务。

## 环境

- Python 解释器：`/root/.local/share/webui-tools/venv/bin/python`
- 浏览器路径：`/root/.local/share/webui-tools/browsers`

```bash
export PLAYWRIGHT_BROWSERS_PATH=/root/.local/share/webui-tools/browsers
```

如果未设置 `PLAYWRIGHT_BROWSERS_PATH`，脚本默认使用上面的路径。

## 视觉与交互验收：`scripts/e2e-webui-check.py`

```bash
export PLAYWRIGHT_BROWSERS_PATH=/root/.local/share/webui-tools/browsers
/root/.local/share/webui-tools/venv/bin/python scripts/e2e-webui-check.py \
  --url http://127.0.0.1:<port> --out /tmp/webui-shots
```

参数：

- `--url`：WebUI 基础地址。
- `--out`：截图和 `report.json` 输出目录。
- `--venv-browser`：显式启用隔离浏览器路径（默认已自动回退）。
- `--timeout`：单步超时毫秒数，默认 `15000`。

输出（视口 1440×900）：

- `01-chat-light.png`：主对话亮色。
- `02-chat-dark.png`：深色主题（优先 `?theme=dark`，否则尝试主题切换按钮）。
- `03-expand-tool.png`：展开工具卡/进度行（找不到则记为 `skip`）。
- `04-inbox.png`：侧栏「拍板 / Inbox」。
- `05-board.png`：侧栏「看板 / Board」。
- `06-context-panel.png`：右侧「Context / 记忆」标签。
- `07-composer-send.png`：输入框草稿验证（**只输入并校验，不点击发送，随后清空**）。
- `report.json`：每步 `{name, status, screenshot_path, note}`、页面标题、主区域文本前 200 字、`console.error` 数量与前 5 条。

脚本会在 stdout 打印汇总表格与 `console.error` 数量。

## 交互验收：`scripts/webui-interactive-check.py`

```bash
export PLAYWRIGHT_BROWSERS_PATH=/root/.local/share/webui-tools/browsers
/root/.local/share/webui-tools/venv/bin/python scripts/webui-interactive-check.py \
  --url http://127.0.0.1:<port> --out /tmp/webui-interactive-report.json
```

检查项：

1. 点击「设置 / Settings」按钮弹出设置浮层，按 `Escape` 关闭。
2. 按 `Ctrl+K`（或 `Meta+K`）弹出命令面板，输入过滤文字，再按 `Escape` 关闭。

结果以 JSON 打印到 stdout，并写入 `--out` 指定文件（若给目录则写 `interactive-report.json`）。

## 说明

- 脚本只读页面、不点击发送，不会触发模型调用。
- 找不到的元素按宽松选择器匹配，缺失时记录 `skip` 而不是崩溃。
- 页面自身的 bridge/网络报错会出现在 `console_errors_first5`，便于排查。
