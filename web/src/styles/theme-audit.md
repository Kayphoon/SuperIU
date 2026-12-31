# SuperIU WebUI — Alma 主题色板与图标审计

> 只读来源：`/root/xkfnb/alma` @ `cd22de635f0d5c76a67aa2a125507f493523e593`（`desktop-native/internal/theme/theme.go`、`desktop-native/internal/app/mg_tokens.go`、`settings_grid.go`、`view.go`、`icons.go`、`lucide_gen.go`）以及 SuperIU 本仓库 `cmd/projects/tokens.go` @ `8d13bda`。机器可读版本见同目录 [`theme-audit.json`](./theme-audit.json)。

## 1. 结论先行

- **Alma 当前原生主题**（`desktop-native/internal/theme/theme.go`）是 **Magpie 中性石墨色**：浅色 `#f4f4f6` 窗口 / `#ffffff` 卡片 / `#e3e3e8` 发丝线；深色 `#1a1a1e` 窗口 / `#232327` 卡片 / `#333339` 边框。强调色也是石墨灰（浅 `#45474e`，深 `#c6c8ce`），不是高饱和品牌色。
- **SuperIU 现有原生 tokens**（`cmd/projects/tokens.go`）是更早的 **紫调 Mygo 色板**（`#FDFCFE` / `#16131A`、`#F6F3FB` / `#1D1922`、`#5D407B` / `#CFB8EC`）。WebUI 复刻 Alma 风格时应以 Alma 的 Magpie 色板为准，把 `cmd/projects/tokens.go` 仅作为旧版对照。
- **Alma 图标**统一使用 Lucide（ISC）：`viewBox="0 0 24 24"`、`stroke-width=2`、`stroke-linecap/linejoin=round`、`fill=none`、`currentColor`。默认控件图标 16px，密集元数据 11–14px。
- 浅色模式下 Alma 的主对话区还有一层 **白色画布** 变体（`view.go` `paletteLightCanvas`）：侧栏保持 `#f4f4f6`，对话画布变 `#ffffff`，用户气泡用 `--pill` `#f1f1f4`。深色模式无此变体。

## 2. Alma 关键色值（light / dark / soft-dark）

来源：`desktop-native/internal/theme/theme.go` 的 `Light()`、`Dark()`、`SoftDark()`。

| 语义（Alma Palette / CSS 变量） | Light | Dark | Soft Dark |
| --- | --- | --- | --- |
| 窗口背景 `Background` (`--bg`) | `#f4f4f6` | `#1a1a1e` | `#222226` |
| 侧栏背景 `Sidebar` (`--bg` / `--fg-2`) | `#f4f4f6` | `#1a1a1e` | `#222226` |
| 侧栏前景 `SidebarForeground` | `#4b4b53` | `#b9b9c1` | `#b9b9c1` |
| 侧栏打开项 `SidebarAccent` / `SidebarAccFg` | `#ffffff` / `#1c1c21` | `#232327` / `#ededf1` | `#2a2a2f` / `#e2e2e7` |
| 侧栏边框 `SidebarBorder` | `#e3e3e8` | `#333339` | `#3a3a41` |
| 卡片 `Card` / `CardForeground` (`--card`) | `#ffffff` / `#1c1c21` | `#232327` / `#ededf1` | `#2a2a2f` / `#e2e2e7` |
| 浮层 `Popover` / `PopoverForeground` (`--pop-bg`) | `#ffffff` / `#1c1c21` | `#26262b` / `#ededf1` | `#2d2d33` / `#e2e2e7` |
| 文字主色 `Foreground` (`--fg`) | `#1c1c21` | `#ededf1` | `#e2e2e7` |
| 文字次色 `MutedForeground` (`--muted`) | `#85858d` | `#8b8b94` | `#96969f` |
| 边框/输入线 `Border` / `Input` (`--line`) | `#e3e3e8` | `#333339` | `#3a3a41` |
| 强调/主操作 `Primary` (`--accent`) | `#45474e` | `#c6c8ce` | `#c6c8ce` |
| 强调前景 `PrimaryForeground` (`--accent-fg`) | `#ffffff` | `#17181b` | `#17181b` |
| 悬停/次级 `Muted` / `Secondary` (`--pill`) | `#f1f1f4` | `#2d2d33` | `#34343a` |
| 次级前景 `SecondaryFg` (`--fg-2`) | `#4b4b53` | `#b9b9c1` | `#b9b9c1` |
| 选中/胶囊悬停 `Accent` (`--pill-hover`) | `#e9e9ee` | `#36363d` | `#3c3c43` |
| 危险 `Destructive` (`--red`) | `#d64545` | `#f28b82` | `#f28b82` |
| 焦点环 `Ring` | `#45474e` | `#c6c8ce` | `#c6c8ce` |
| 列表选中 `Sel` (`--sel`) | `#ececef` | `#2f3035` | `#37383e` |
| 滚动条 `Scrollbar` (`--faint`) | `#b9b9c2` | `#56565f` | `#5c5c66` |
| 卡片/浮层描边 `CardEdge` | `#e3e3e8` | `#333339` | `#3a3a41` |
| 卡片阴影 `CardShadow` | `rgba(20, 22, 30, 0.16)` | `rgba(0, 0, 0, 0.55)` | `rgba(0, 0, 0, 0.55)` |
| 代码块背景/边框 `CodeBlockBg` / `Edge` (`--card-2` / `--line-2`) | `#f9f9fb` / `#ececf0` | `#1f1f23` / `#2c2c32` | `#26262b` / `#333339` |
| 输入区背景 `ComposerBg` | `#ffffff` | `#232327` | `#2a2a2f` |
| 用户气泡 `ChatUserBg` / `ChatUserFg` | `#ffffff` / `#1c1c21` | `#232327` / `#ededf1` | `#2a2a2f` / `#e2e2e7` |

浅色对话画布变体（`desktop-native/internal/app/view.go` `paletteLightCanvas`）：

- `Background = #ffffff`，侧栏仍为 `#f4f4f6`，中间以发丝线分隔；
- `ChatUserBg = #f1f1f4`（`--pill`），因为白色气泡在白色画布上不可见。

## 3. 与 SuperIU WebUI 变量的映射建议

推荐以 Alma Magpie 色板作为 `:root` / `.dark` 的源值，同时保留 `--siu-*` 别名，便于各功能组件只依赖 `--siu-*` 或 shadcn 风格变量中的任意一套。

| WebUI 变量 | Light | Dark | Soft Dark | 说明 |
| --- | --- | --- | --- | --- |
| `--background` | `#f4f4f6` | `#1a1a1e` | `#222226` | 对应 Alma `--bg`；浅色主对话画布可局部覆盖 `#ffffff` |
| `--foreground` | `#1c1c21` | `#ededf1` | `#e2e2e7` | 对应 Alma `--fg` |
| `--card` | `#ffffff` | `#232327` | `#2a2a2f` | 对应 Alma `--card`；侧栏打开项同色 |
| `--border` | `#e3e3e8` | `#333339` | `#3a3a41` | 对应 Alma `--line`；0.5–1px 发丝线 |
| `--siu-bg` | `var(--background, #f4f4f6)` | `var(--background, #1a1a1e)` | `var(--background, #222226)` | 背景别名 |
| `--siu-card` | `var(--card, #ffffff)` | `var(--card, #232327)` | `var(--card, #2a2a2f)` | 卡片别名 |
| `--siu-border` | `var(--border, #e3e3e8)` | `var(--border, #333339)` | `var(--border, #3a3a41)` | 边框别名 |
| `--siu-bg-sidebar` | `#f4f4f6` | `#1a1a1e` | `#222226` | 与 `--siu-bg` 相同 |
| `--siu-bg-hover` | `#f1f1f4` | `#2d2d33` | `#34343a` | Alma `Muted` / `--pill` |
| `--siu-bg-active` | `#e9e9ee` | `#36363d` | `#3c3c43` | Alma `Accent` / `--pill-hover` |
| `--siu-text-muted` | `#85858d` | `#8b8b94` | `#96969f` | Alma `MutedForeground` |
| `--siu-text-sidebar` | `#4b4b53` | `#b9b9c1` | `#b9b9c1` | Alma `SidebarForeground` |
| `--siu-accent` | `#45474e` | `#c6c8ce` | `#c6c8ce` | Alma `Primary`，石墨灰而非高饱和色 |
| `--siu-accent-fg` | `#ffffff` | `#17181b` | `#17181b` | 强调色上的文字 |
| `--siu-danger` | `#d64545` | `#f28b82` | `#f28b82` | Alma `Destructive` |
| `--siu-code-bg` | `#f9f9fb` | `#1f1f23` | `#26262b` | Alma `CodeBlockBg` |
| `--siu-code-border` | `#ececf0` | `#2c2c32` | `#333339` | Alma `CodeBlockEdge` |
| `--siu-chat-user-bg` | `#ffffff`（画布变体 `#f1f1f4`） | `#232327` | `#2a2a2f` | 用户气泡 |
| `--siu-composer-bg` | `#ffffff` | `#232327` | `#2a2a2f` | 输入区 |

> 不建议直接照搬 `cmd/projects/tokens.go` 的 `colorRule`（`#C8C0D4` / `#544B5F`）作为 WebUI 发丝线：它比 Alma Magpie 的 `--line` 更深且带紫调，只适合旧版原生 Mygo 界面。

## 4. 字号、圆角与几何规范

### 4.1 字号（WebUI 收敛为 11 / 12 / 13px）

Alma 原生 `mg_tokens.go` 的正文/侧栏行是 **13px**，菜单 **12.5px**，次级说明 **11.5px**，分组标签 **11px**；`theme.Palette.FontSize = 13`。SuperIU `tokens.go` 也使用 `typeUI = 13/20`、`typeCaption = 12/18`、`typeMicro = 11/16`。

| 字号 | 行高建议 | 用途 |
| --- | --- | --- |
| **11px** | 16px (1.45) | 分组标签、元数据、徽标、时间戳、侧栏计数 |
| **12px** | 18px (1.5) | 说明文字、次级行、代码/等宽、紧凑控件 |
| **13px** | 20px (1.54) | 默认 UI 文本、侧栏行、正文、按钮 |

较大层级保留：16px（区块标题）、22px（页面标题）。权重只用 Regular(400) / Medium(500)；11px 以下不使用。

### 4.2 圆角（WebUI 收敛为 6 / 8 / 10px）

| 圆角 | 用途 | Alma / SuperIU 对照 |
| --- | --- | --- |
| **6px** | 小控件、chip、行内代码、导航子项、tab | Alma `mgNavSubRadius=6`、`sgNoteRadius=6`、`sgNestRadius=6`；SuperIU `rad8` 偏大，仅用于卡片 |
| **8px** | 输入框、按钮、列表行、菜单项、紧凑卡片 | SuperIU `rad8=8`；Alma `mgRowRadius=7` 可归并到 8 |
| **10px** | 卡片、弹层、composer、对话面板 | Alma `Palette.Radius=10`；SuperIU `rad12=12` 偏大，可用于大设置卡 |
| **12px** | 大设置卡 / `.list` 卡片 | Alma `sgCardRadius=12`、`mgCardRadius=12` |
| **999px** | 胶囊、状态点、头像 | Alma `sgPill=999`、SuperIU `radFull=999` |

其他几何：Alma 行高 30px、图标按钮 26px、状态点 8px（小 6px）、默认图标 16px、侧栏 260px；SuperIU 原生侧栏 272px、顶栏 52px、图标按钮 28px、按钮高 34px、输入框高 40px。WebUI 可按 260–272px 侧栏、30–34px 行高、16px 图标实现。

## 5. 图标规范

- Alma 的图标来自 Lucide（ISC），经 `desktop-native/scripts/genlucide.py` 生成到 `*_icons_gen.go` 与 `lucide_gen.go`；`desktop-native/internal/app/icons.go` 固定输出 `24×24`、`stroke-width=2`、圆头圆角、`fill=none`、`stroke=currentColor`。
- 本仓库 `web/src/components/icons/Icon.tsx` 按同一规范内联了 58 个线性图标（零第三方运行时依赖，仅依赖 React），`icons.css` 提供 `loader` 旋转与 `StatusDot` 状态色。
- Agent 徽标（claude / codex / agy / pi）复用 `cmd/projects/icons/agent-*.svg` 的单色内联路径（`fill=currentColor`），由 `icons.css` 用 `--agent-*` 变量着色，调用方可用 `style={{ color }}` 覆盖。
- 状态点建议：`working/running` 蓝、`done` 绿、`needs_input/needs_you` 琥珀、`error/failed` 红、`idle/todo/archived` 灰。

## 6. 与旧版 SuperIU `cmd/projects/tokens.go` 的差异摘要

| 角色 | Alma Magpie（推荐） | SuperIU `tokens.go`（旧版紫调） |
| --- | --- | --- |
| 背景 | `#f4f4f6` / `#1a1a1e` | `#FDFCFE` / `#16131A` |
| 侧栏 | `#f4f4f6` / `#1a1a1e` | `#F6F3FB` / `#1D1922` |
| 卡片 | `#ffffff` / `#232327` | `#FFFFFF` / `#1F1B24` |
| 发丝线 | `#e3e3e8` / `#333339` | `#E0DBE7` / `#38323F`（`colorRule` `#C8C0D4` / `#544B5F`） |
| 主文字 | `#1c1c21` / `#ededf1` | `#2C2138` / `#F0EDF5` |
| 次文字 | `#85858d` / `#8b8b94` | `#62596E` / `#AEA7B8` |
| 强调色 | `#45474e` / `#c6c8ce` | `#5D407B` / `#CFB8EC`（紫） |
| 危险色 | `#d64545` / `#f28b82` | `#AB2B51` / `#F8A1B1` |

WebUI 复刻 Alma 时，建议采用左列 Magpie 中性色板；保留旧紫调色板仅用于对照原生客户端与迁移期视觉回归。
