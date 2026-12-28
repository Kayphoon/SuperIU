# SuperIU

`master` 是 Go + Mygo 开发主线。旧版 Electron / TypeScript 工程和原发布流程保存在 `backup/electron-v0.2.84`。本次迁移未发布新版本。

`superiud` 在 Linux dev 上常驻，管理项目、需求看板、项目记忆、主对话和执行线程。它调用 dev 上的 Herdr Core（`hc`）运行 Claude Code、Codex、agy 和 Pi。Mac 只负责界面和 SSH 连接。关闭 Mac 客户端不终止任务，其他客户端可以直连 dev 接管同一条线程。

## 在 Mac 上使用

1. 确保系统 SSH 的 `dev` 别名能免交互登录，且已确认主机公钥。打开 `SuperIU Projects.app`，侧栏显示「dev · 已连接」。断线恢复后点「刷新项目」。连接失败时不会切换到 Mac 本地项目。
2. 点「新增项目」，浏览 dev 上的文件夹或粘贴 Linux 绝对路径。目录和项目名不可重复。Mac 旧版 `~/Library/Application Support/SuperIU Projects/projects.json` 不再被读取。两台机器的工作目录各自独立，切换服务端不会同步未提交的改动。
3. 进入项目默认打开主对话。可先点「仅启动」，在「终端」检查登录和信任提示。直接点「发送」会创建会话并发送一次。若结果不确定，先刷新并检查原线程，避免重复提交。指令和记忆只在手动插入后发送。未发送的草稿和当前浏览位置只在本次客户端进程保留。
4. 需求看板支持手动调整阶段、为一条需求启动多条线程、将现有线程设为项目主对话。切换主对话不会复制会话。归档保留目录、线程和记录，不会停止正在执行的任务。各线程共用项目根目录，并行修改前请自行准备独立目录。
5. Claude Code 启动时绑定显式会话 ID。无法确认结构化记录时，界面显示同一 dev 终端最近 200 行。点「终端」使用常用按键。当前 hc 版本下 Codex、agy、Pi 使用终端输出。已退出的 CLI 不会自动恢复。自研 Agent Loop、自动派工和手机界面尚未实现。

## 在 dev 上部署

以拥有项目和 CLI 的用户在仓库根目录执行以下命令。需要 Go、用户级 systemd、`~/.local/bin/hc` 和相应 CLI。要在退出 SSH 后运行，需用户服务支持 linger。

```sh
sh packaging/dev.sh
systemctl --user status superiu-next.service
```

服务只监听 `~/.local/share/superiu-next/control.sock`，项目状态存入同目录的 `projects.json`。私有文件 `hc.key` 用于校验终端引用，应与项目状态一同妥善保管。服务重启后会重新核对原终端身份。若 Core 或执行器已重启，旧引用会被拒绝。详见 [hc 适配说明](internal/harness/HC.md)。

## 第二台设备接管

客户端直接通过经过验证的 SSH 连接执行 `~/.local/bin/superiud bridge`，在标准输入输出上传输 HTTP/1.1。请求使用 `POST /v1/rpc` 和 `Content-Type: application/json`，结构见 [协议定义](internal/rpc/protocol.go)。也可用 `~/.local/bin/superiud rpc` 读入一条 JSON 请求并输出响应。已有 dev SSH 权限的设备无需经过 Mac。例如读取项目列表可执行以下命令。

```sh
printf '%s\n' '{"Op":"snapshot"}' | ssh -T dev '~/.local/bin/superiud rpc'
```

`snapshot` 返回项目和 `Revision`。提交项目变更或 `start` 需附此前版本，冲突时先刷新。`screen`、`messages`、`send`、`key` 只接受已登记的 `Project` 和 `Thread` ID。执行端句柄不下发。读请求可以重试，消息和写操作不会自动重放。接口依赖 SSH 身份和私有 socket 权限，不应直接转发到公网。将来手机接入时可用独立的受限 SSH 身份，只允许运行桥接命令，或增加支持设备授权的网关。

## 验证和打包

```sh
go test ./...
go vet ./...
SUPERIU_HC_INTEGRATION=1 go test -count=1 -run '^TestHCIntegration$' ./internal/harness
sh packaging/macos.sh
```

集成测试使用隔离的真实 hc 和模拟的四种 CLI，不调用模型。在 Mac 上可指定 `SUPERIU_TEST_DEV_DIR` 为已有 dev 项目目录，运行 `go test -count=1 -run TestDevConnection ./internal/rpc` 实测只读重连。Linux 交叉编译产物为 `dist/SuperIU-Projects-mac-arm64.tar.gz`，在 Mac 解压后用 `codesign --force --sign - 'SuperIU Projects.app'` 签名并用 `codesign --verify --strict 'SuperIU Projects.app'` 验证。此构建未做 Apple 公证。
