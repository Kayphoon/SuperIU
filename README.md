# SuperIU

`master` 是 Go + Mygo 开发主线。旧版 Electron / TypeScript 工程和原发布流程保存在 `backup/electron-v0.2.84`。本次迁移未发布新版本。

`superiud` 在 Linux dev 上常驻，管理项目、需求看板、项目记忆、主对话和执行线程。它调用 dev 上的 Herdr Core（`hc`）运行 Claude Code、Codex、agy 和 Pi。Mac 只负责界面和 SSH 连接。关闭 Mac 客户端不终止任务，其他客户端可以直连 dev 接管同一条线程。

## 在 Mac 上使用

1. 确保系统 SSH 的 `dev` 别名能免交互登录，且已确认主机公钥。打开 `SuperIU Projects.app`，侧栏底部显示「dev · 已连接」。连接失败时不会切换到 Mac 本地项目。
2. 点「新增项目」，浏览 dev 上的文件夹或粘贴 Linux 绝对路径。目录和项目名不可重复。Mac 旧版 `~/Library/Application Support/SuperIU Projects/projects.json` 不再被读取。两台机器的工作目录各自独立，切换服务端不会同步未提交的改动。
3. 进入项目默认打开主对话。可以先启动会话，在终端检查登录和信任提示。直接发送会把第一条消息存在 dev，等 CLI 准备好再输入。主对话和任务线程会在首次收到消息时一并收到项目指令、记忆和各自的职责。未发送的草稿只在本次客户端进程保留。

侧栏最上面是「SuperIU 助手」，下面依次是「任务」和「项目」分组（连接旧版服务端时不显示助手）。助手看得到所有项目的进展，可以把事转给对应项目并接收项目回报。「任务」不分项目，把要你定的、出错停下的和待验收的排在最前，旁边的数字是等你批阅的件数。点一条在旁边打开，处理完点「下一条」继续，待验收的也可以直接点「通过」。右上角的按钮把这一页开成单独的窗口。右键项目可置顶或取消置顶，置顶项目排在最前且不会被「显示全部」收起。项目里的任务放在右侧任务栏，点开一条在原处展开，左上角可返回列表。

## 派工和回报

Claude Code、Codex、agy 和 Pi 都能当主对话。主对话按项目的派工规则拆任务，可以直接派给多条线程，没有数量上限。执行器沿用各自的权限设置。只有用户能回答线程的问题和标记任务完成。

下面的命令在当前主对话的终端里使用。`--model` 和 `--effort` 可选，长说明用 `--file -` 从标准输入读，给结束标记加引号可以保留反引号等原文。

```sh
superiud lead start --agent codex --effort high "登录限流" --file - <<'EOF'
每分钟最多五次。保留 "旧入口" 的响应格式。
检查 `/login` 和登录失败的情况，报告验证结果。
EOF
superiud lead start --agent agy --read-only "查日志" "找出登录失败的记录"
superiud lead status
superiud lead read 1 --limit 20
superiud lead send 1 "再检查一下并发请求"
superiud lead stop 1
superiud lead remember "登录限流按账号统计"
```

在「SuperIU 助手」的终端里，用 `superiud lead projects` 看项目一览，`superiud lead status` 看未完成任务，附上项目名可看该项目的完整状态。用 `superiud lead tell "项目名" "目标、范围和完成标准"` 转交给项目主对话，长说明同样支持 `--file -`。项目还没有主对话时默认启动 claude，只有这时可指定 `--agent`、`--model` 和 `--effort`。项目忙完后，最后一条回复会自动送回助手。

助手用 `superiud lead read "项目名" --limit 20` 看主对话，用 `superiud lead read "项目名#3"` 看第 3 号线程。`superiud lead stop "项目名"` 会全部停止，需用户点「继续」。`superiud lead remember "一句话"` 记进助手自己的记忆。

只读线程使用项目目录。写代码的线程从项目当前提交建立独立 worktree，默认放在 `~/.local/share/superiu-next/worktrees/<项目名短名>-<项目 ID 前六位>/<线程编号>`，分支为 `superiu/<编号>-<标题短名>`。同名时追加数字。未提交的文件和本地依赖不会跟过去。没有可用的 Git 提交时，写代码的派工会报错。归档保留会话和工作目录，不自动合并或推送。

线程停下后，服务等 8 秒收集其他结果。每有新结果就重新计时，主对话空闲时一起送达。有明确结果的任务可以进入待验收，没有依据时不推断完成。连续送出 10 份回报且用户没有在主对话说话，下一份会暂停，用户在主对话发言或点继续后再送。

## 换主对话和恢复

换 agent 时先启动新会话，准备好后才交接。启动失败仍用原来的主对话。正在工作或有未处理的用户消息时需先等它停下或处理消息。待送回报跟到新的主对话，旧会话失去派工权。交接说明包含当前任务和能读到的上一段主对话，`superiud lead read main` 可再查看。

「全部停止」会请求中断正在工作的一轮，暂停自动派工和回报。晚到的回报留在 dev，点「继续」后才送。已经进入终端的内容无法撤回。

`superiud` 重启后会重新核对原终端。hc 重启或执行器退出时，线程显示已退出。用户点恢复后，有可读消息记录就按原会话编号继续，不再输入旧消息。没有记录时启动新会话，在第一条新消息上附交接说明。送达不确定时先看原会话，由用户选择重发或丢弃。无法确认记录时可以查看终端最近 200 行，详见 [hc 适配说明](internal/harness/HC.md)。

## 在 dev 上部署

以拥有项目和 CLI 的用户在仓库根目录执行以下命令。需要 Go、用户级 systemd、`~/.local/bin/hc` 和相应 CLI。要在退出 SSH 后运行，需用户服务支持 linger。

```sh
sh packaging/dev.sh
systemctl --user status superiu-next.service
```

## 发版和自动更新

版本号只在 `packages/desktop/package.json`。在 `master` 上改版本号、补 `CHANGELOG.md`，推 `v<版本>` 标签，[发版流水线](.github/workflows/release.yml) 会测试、构建、签名，全部文件到齐后发布到 GitHub Releases。`claude/**` 和 `master` 的每次推送都会用一次性密钥把同一套文件构建一遍（不发布）。

签名密钥只需生成一次，私钥放进仓库 secret `MYGO_UPDATER_PRIVATE_KEY`，公钥由构建时从私钥推出。私钥丢了或换了，已装好的版本会拒绝新版，只能手动重装。

```sh
go run github.com/egoist/mygo/cmd/mygo@v1.0.0-beta.17 keygen -o ~/superiu-update-keys
gh secret set MYGO_UPDATER_PRIVATE_KEY -R kayphoon/superiu < ~/superiu-update-keys/mygo-update.key
```

第一个带更新功能的版本要手动装一次。dev 上下载 release 里的 `superiud-linux-amd64` 后运行 `sh packaging/dev.sh ./superiud-linux-amd64`。Mac 上运行下面的命令，它会校验签名再装进「应用程序」。

```sh
curl -fsSL https://github.com/kayphoon/superiu/releases/latest/download/install.sh | sh
```

之后两边自己更新：

- **superiud**：只有发版构建、由 systemd 启动时才更新。启动 1 分钟后查一次，之后每小时。新版下载并验签后，等所有 agent 停下、没有正在投递的消息和整理任务时换上并重启。终端里的 agent 不受影响，agy ACP 会话会断开，需要点「恢复」。旧程序留在 `superiud.previous`。新版启动 30 秒内退出的，下次启动自动换回，且不再装这个版本；如果它已经升级了 `projects.json` 的格式，则不换回，只记日志。`superiud update` 立即查一次，`superiud version` 看版本。要关掉自动检查，用 `systemctl --user edit superiu-next.service` 加 `Environment=SUPERIU_AUTO_UPDATE=0`。日志看 `journalctl --user -u superiu-next.service`。
- **Mac 客户端**：由 Mygo 的更新器完成，只认同一把密钥签名的包。

服务只监听 `~/.local/share/superiu-next/control.sock`，项目状态存入同目录的 `projects.json`。私有文件 `hc.key` 用于校验终端引用，应与项目状态一同妥善保管。服务重启后会重新核对原终端身份。若 Core 或执行器已重启，旧引用会被拒绝。详见 [hc 适配说明](internal/harness/HC.md)。

## 第二台设备接管

客户端直接通过经过验证的 SSH 连接执行 `~/.local/bin/superiud bridge`，在标准输入输出上传输 HTTP/1.1。请求使用 `POST /v1/rpc` 和 `Content-Type: application/json`，结构见 [协议定义](internal/rpc/protocol.go)。也可用 `~/.local/bin/superiud rpc` 读入一条 JSON 请求并输出响应。已有 dev SSH 权限的设备无需经过 Mac。例如读取项目列表可执行以下命令。

```sh
printf '%s\n' '{"Op":"snapshot"}' | ssh -T dev '~/.local/bin/superiud rpc'
```

`snapshot` 返回项目、`Revision`、协议版本 `Protocol` 和每条线程的实时状态 `Live`。`watch` 带上次的 `Cursor` 等最多 25 秒，有变化立刻返回同样的内容。编辑项目或任务时附上对应的 `Rev`，冲突时先刷新。`messages` 返回 `Next`，下次放进 `After` 就只取新增，`Reset` 为真时要整份替换。`screen`、`messages`、`send`、`key` 只接受已登记的 `Project` 和 `Thread` ID。执行端句柄不下发。读请求可以重试。写请求用同一 `RequestID` 查询先前结果，返回 `result unknown` 时先查看实际状态。接口依赖 SSH 身份和私有 socket 权限，不应直接转发到公网。将来手机接入时可用独立的受限 SSH 身份，只允许运行桥接命令，或增加支持设备授权的网关。

## 验证和打包

测试只在 GitHub Actions 上运行。推送 `claude/**` 分支会触发 [CI](.github/workflows/ci.yml)，检查 `go vet`、带竞态检测的 Go 测试、Linux 服务端构建、真实 hc 0.1.23 终端交互，以及 macOS 客户端打包和验签。

终端测试使用四种模拟 CLI，不调用模型。尚未使用真实 Claude Code、Codex、agy 或 Pi 验证登录与审批、钩子、对话记录、恢复和问答交互。

每次检查都会上传 `superiud-linux`（amd64 和 arm64）与 `SuperIU-Projects-mac-arm64`。Mac 客户端下载解压后即可打开，未做 Apple 公证。在 dev 上安装下载好的服务端时，把文件路径传给安装脚本：

```sh
sh packaging/dev.sh ./superiud-linux-amd64
```
