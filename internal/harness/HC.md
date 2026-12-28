# Linux dev 上的 hc 0.1.23

`superiud` 使用 `$HOME/.local/bin/hc`。适配器移除继承的 `HC_*`（包括 `HC_SOCKET` 和父终端身份），再设置 `HC_SESSION=${SUPERIU_HC_SESSION:-superiu}`。为服务独占此名称，测试另用随机名称。不要把变量指到用户的 Core。使用相同用户、HOME 和 XDG 目录时，`hc run --bg` 会连接已有专用 Core，冷启动也会按需拉起，无需 `ExecStartPre`、另装服务或 Mac。

## systemd

实际配置见 `packaging/superiu-next.service`。用户服务使用独立 `superiu-next` 会话，依赖本用户的 HOME、XDG 目录、可信 PATH、Node、PTY 和 Linux procfs。用户开启 linger 后退出最后一次 SSH 登录，服务也可以保留。

`packaging/dev.sh` 在首次安装时生成仅当前用户可读写的 `hc.key`。服务启动时加载它，才能在升级后重新校验原终端。手工运行时如未设置 `SUPERIU_KEY_FILE`，进程使用临时密钥，退出后旧句柄失效。配置了无效密钥时拒绝启动。

## 派工

`superiud lead` 用 hc 注入的 `HC_TERMINAL_ID` 识别当前主对话。hc 0.1.23 的测试终端没有继承 `TEST_SUPERIUD` 或 `SUPERIU_HOME`，不能依赖任意环境变量传递服务地址。默认使用 `~/.local/share/superiu-next/control.sock`。服务端交接说明给出可执行文件路径。

四种 agent 都能做主对话。`lead start --agent codex "标题" "说明"` 直接派工，可选 `--model`、`--effort` 和 `--read-only`，线程数量不限。`lead send 编号 "补充"` 和 `start` 都接受 `--file -`。用带引号的 here-document 传长说明时去掉结束标记前的一次换行，保留缩进、空行、引号和反引号。`lead status` 查看任务，`lead read 编号|main` 查看线程或之前的主对话，`lead stop 编号` 中断当前轮，`lead remember "一句话"` 记入项目记忆。回答和验收留给用户。

只读线程在项目目录运行。写代码的线程使用 `<服务数据目录>/worktrees/<项目短名>-<小写 ID 前六位>/<编号>` 和 `superiu/<编号>-<标题短名>`，从项目 HEAD 开始，遇到重名追加数字。项目是仓库子目录时，线程也进入新 worktree 的对应子目录。没有可用提交就拒绝写代码的派工。

执行器沿用用户自己的审批设置。Claude Code 主对话禁用编辑和派子代理的工具，`PreToolUse` 调用 `superiud guard`，放行派工，读命令走原权限规则。Pi 主对话收窄工具列表，仍保留 shell。Codex 和 agy 依靠交接说明约束。命令检查和终端编号都只用于防误用，同一用户下没有安全隔离。

## 回报和恢复

回合结束后等待 4 秒确认状态稳定。线程的结果和忙碌标记一起存盘，最后一个结果到达 8 秒后才合并投递。`Report.Sent` 表示回报已经进入持久队列。开始输入前队列变为 `sending`，确认后移除。重启时 `sending` 变为 `uncertain`，等用户用 `resend` 或 `discard` 处理。连续 10 份回报后，下一份等用户在主对话发言或继续。

`hold` 请求中断工作中的线程，阻止 `lead start` 和 `lead send`，保留已排队和晚到的回报，`resume` 后再送。`switchLead` 等新会话就绪再交接，失败保留旧主对话。只有待送的回报随主对话迁移，投递中的消息和未确认的消息不能当成未发送处理。交接后旧终端不能再派工。

单条停止和全部停止都先记下中断请求，等待这一轮的结束证据。Claude Code 的用户中断标记、Codex 的 `turn_aborted` 和 Pi 的 `aborted` 都会让线程回到空闲。agy 只在回复或错误记录明确标为 `CANCELED` 或 `INTERRUPTED` 时按中断处理，单个工具取消不算。中断的任务留在进行中，半截回复保留在原对话，不作为结果或回报。直接在终端按 Esc 后出现同样的记录也这样处理。

如果一轮实际上已经正常结束，仍保留结果。点过停止但没有结束记录时，执行器报告空闲或屏幕回到空输入提示符后，等 8 秒仍没有结果就按已停处理。只有静止输出时不推断已经停下。

Core 重启后旧线程标为 `ended`。`revive` 先按保存的编号找可读消息，有记录时 Claude Code 用 `--resume`，Codex 用 `resume`，agy 用 `--conversation`，支持该参数的 Pi 用 `--session-id`。已经输入过的消息不重放。无记录时另开会话，第一条新消息带完整说明。主对话说明包括项目指令、记忆、派工规则、当前线程和能读到的前任对话。

## 线程状态

`superiud` 每秒用一次 `hc server status` 和一次 `hc connect` 里的 `terminal.list` 看全部线程（`hc ls` 只输出简表，缺少身份字段），按可信程度取第一个能用的依据：hc 说终端已结束，agent 自己的报告，会话记录末尾，屏幕。屏幕用于检查输入准备情况和选择题。只有空闲或静止的屏幕不能证明任务已完成。没有依据时显示“看不出来”。

回答时每次移动光标后重新读取屏幕，题目变了就停止。提交后短时间内拒绝对同一题的重复点击。多选、登录和看不清的提问交给用户在终端处理。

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

## 验证范围

测试只在 [GitHub Actions](../../.github/workflows/ci.yml) 上跑。`Real hc with simulated CLIs` 使用临时 HOME、XDG 目录、随机 `HC_SESSION` 和 Python 模拟程序，启动、重启和停止的都是独立测试 Core。覆盖真实终端的身份校验、派工、长说明、回报、换主对话、全部停止、恢复和逐键回答。暂停期间还会用 SIGKILL 终止临时 superiud，再用同一把私钥启动，检查待送回报只交给新的主对话一次。`Go tests and Linux server` 另用 SIGKILL 中断运行服务逻辑的测试子进程，模拟终端用独立文件记录输入，检查回报入盘和发送各阶段的恢复。

没有用真实 Claude Code、Codex、agy、Pi 跑过上述全流程。Claude Code 钩子与用户配置的共存、Codex 持续打开记录、agy 的 Linux 锁文件、Pi 版本对会话参数的支持，以及四种 CLI 的真实审批界面、快捷键和恢复行为仍需验证。
