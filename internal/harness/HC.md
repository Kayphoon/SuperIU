# Linux dev 上的 hc 0.1.23

`superiud` 使用 `$HOME/.local/bin/hc`。适配器移除继承的 `HC_*`（包括 `HC_SOCKET` 和父终端身份），再设置 `HC_SESSION=${SUPERIU_HC_SESSION:-superiu}`。为服务独占此名称，测试另用随机名称。不要把变量指到用户的 Core。使用相同用户、HOME 和 XDG 目录时，`hc run --bg` 会连接已有专用 Core，冷启动也会按需拉起，无需 `ExecStartPre`、另装服务或 Mac。

## systemd

实际配置见 `packaging/superiu-next.service`。用户服务使用独立 `superiu-next` 会话，依赖本用户的 HOME、XDG 目录、可信 PATH、Node、PTY 和 Linux procfs。用户开启 linger 后退出最后一次 SSH 登录，服务也可以保留。

`packaging/dev.sh` 在首次安装时生成仅当前用户可读写的 `hc.key`。服务启动时加载它，才能在升级后重新校验原终端。手工运行时如未设置 `SUPERIU_KEY_FILE`，进程使用临时密钥，退出后旧句柄失效。配置了无效密钥时拒绝启动。

## 实测

在仓库根目录下执行以下命令。集成测试只在显式开启时运行，使用独立的临时 XDG、随机 session 和临时 PATH 下的同名模拟程序，需要 Python 3。测试结束只停止该测试 Core。

```sh
go test ./internal/harness
SUPERIU_HC_INTEGRATION=1 go test -count=1 -v -run '^TestHCIntegration$' ./internal/harness
```

## 线程状态

`superiud` 每秒用一次 `hc server status` 和一次 `hc connect` 里的 `terminal.list` 看全部线程（`hc ls` 只输出简表，缺少身份字段），按可信程度取第一个能用的依据：hc 说终端已结束，agent 自己的报告，会话记录末尾，屏幕。屏幕只用来认“正在等选择”，不用来判断完成。没有依据时显示“看不出来”。

agent 自己的报告有两个来源：hc 收到的 OSC 7501，以及 Claude Code 的会话级钩子。钩子随 `--settings` 只交给 superiud 启动的会话，运行 `superiud hook`，不输出任何内容，也不改用户的设置文件。钩子与用户自己的钩子能否并存，尚未在真实 Claude Code 上验证。

## 是哪个会话

- Claude Code 和 Pi 在启动时指定 `--session-id`。装的 Pi 不认识这个参数时不加，退回终端视图。
- Codex 看进程（含子进程）打开着哪个 `sessions/年/月/日/rollout-*.jsonl`，排除审批助手和子代理的记录。agy 看进程占着哪个 `presence/<会话>.lock`。
- 恰好找到一个才用。没有、不止一个或第一行还没写完时，返回 `errRecord`，不按目录里最新的文件猜。

步骤来自 agent 自己的待办清单。Claude Code 在较新的模型上默认没有这组工具，所以启动时用 `--allowedTools` 点名 `TaskCreate` 等四个。没有清单就只显示最近一步。Codex 是否一直打开记录、agy 在 Linux 上是否占着锁，尚未用真实 CLI 验证。

`internal/harness/testdata/screens` 的屏幕样本来自 Alma（MIT）。

## 身份与限制

服务直接用绝对路径执行 `hc run --bg --no-parent --no-notify`，不开启 keep。Codex 加 `--no-daemon`。写入前校验签名、Core 身份、终端地址、名称、创建时间、目录、启动参数、前台进程组和可执行文件。服务重启后若原 Core 和执行器仍在运行且身份吻合，可继续接管。Core 重启、退回 shell 或身份不明时拒绝旧句柄。`send` 自动回车，最多等 75 秒，因为 hc 会为没发完的草稿最多等 60 秒。hc 在输入前拒绝（退出码 2 到 11）时可以安全重试，其余失败标为“未确认送达”，不自动重发。

hc 没有将进程校验和写入合并为原子操作的选项。校验后到实际投递之间（包括等待草稿期间）仍有竞态。仅供可信程序、独占 Core 使用，不允许外部复用名称或开启恢复。`get` 不含提供商会话 ID。不要在同一进程里切换会话，hc 无法检测应用内部切换。其他 CLI 或记录无法验证时返回 `errRecord`，请使用终端视图。
