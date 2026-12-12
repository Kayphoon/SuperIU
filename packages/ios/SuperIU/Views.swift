import SwiftUI

private let iris = Color(red: 0.32, green: 0.28, blue: 0.79)
private let mintInk = Color(red: 0.09, green: 0.62, blue: 0.43)

struct RootView: View {
    @Bindable var workspace: Workspace
    @Environment(\.scenePhase) private var phase
    var body: some View {
        Group {
            if workspace.service == nil {
                PairView(workspace: workspace)
            } else {
                Conversation(workspace: workspace)
                    .sheet(isPresented: $workspace.showSessions) {
                        SessionList(workspace: workspace)
                            .presentationDragIndicator(.visible)
                            .blur(radius: phase == .active ? 0 : 20)
                    }
            }
        }
        .tint(iris)
        .buttonStyle(.plain)
        .font(.body)
    }
}

private struct Portrait: View {
    var size: CGFloat
    var body: some View {
        Image("Portrait").resizable().scaledToFit().frame(width: size, height: size)
            .clipShape(Circle()).overlay(Circle().stroke(.primary.opacity(0.08)))
            .accessibilityHidden(true)
    }
}

struct PairView: View {
    let workspace: Workspace
    @State private var link = ""
    var body: some View {
        ScrollView {
            VStack(alignment: .leading, spacing: 22) {
                Portrait(size: 80).padding(.top, 48)
                VStack(alignment: .leading, spacing: 10) {
                    Text("连接 SuperIU").font(.largeTitle.bold())
                    Text("在电脑端打开「设置 → 设备配对」，生成一次性链接，复制到这里。")
                        .foregroundStyle(.secondary).lineSpacing(4)
                }
                VStack(alignment: .leading, spacing: 10) {
                    Text("配对链接").font(.subheadline.bold())
                    SecureField("https://…/auth/connect/…", text: $link)
                        .textFieldStyle(.plain).autocorrectionDisabled()
                        #if os(iOS)
                        .keyboardType(.URL).textInputAutocapitalization(.never)
                        #endif
                        .padding(16).background(.primary.opacity(0.05), in: RoundedRectangle(cornerRadius: 16))
                        .onSubmit(connect)
                    if let invitation = try? Invitation(link) {
                        Label(invitation.origin.absoluteString, systemImage: "lock.fill").font(.footnote)
                    }
                }
                if let notice = workspace.notice { Text(notice).font(.callout).foregroundStyle(.red) }
                Button(action: connect) {
                    Text(workspace.loading ? "正在连接…" : "连接服务").font(.headline)
                        .frame(maxWidth: .infinity).padding(.vertical, 16)
                        .foregroundStyle(.white).background(iris, in: Capsule())
                }.disabled(workspace.loading)
                Label("仅通过 HTTPS 连接，设备密钥保存在本机钥匙串。", systemImage: "lock.shield")
                    .font(.footnote).foregroundStyle(.secondary).lineSpacing(3)
            }.padding(26).frame(maxWidth: 520)
        }.background(LinearGradient(colors: [iris.opacity(0.10), .clear], startPoint: .topLeading, endPoint: .center))
    }

    private func connect() { Task { await workspace.connect(link) } }
}

private struct Notice: View {
    let workspace: Workspace
    var body: some View {
        if let text = workspace.notice {
            HStack {
                Image(systemName: "exclamationmark.circle")
                Text(text).frame(maxWidth: .infinity, alignment: .leading)
                Button("刷新") { workspace.refresh() }.bold().disabled(workspace.loading)
            }.font(.footnote).padding(14).background(.orange.opacity(0.12), in: RoundedRectangle(cornerRadius: 14))
        }
    }
}

struct SessionList: View {
    let workspace: Workspace
    @State private var forgetting = false
    var body: some View {
        VStack(spacing: 0) {
            HStack(spacing: 10) {
                Portrait(size: 44)
                VStack(alignment: .leading, spacing: 4) {
                    Text("SuperIU").font(.headline)
                    HStack(spacing: 6) {
                        Circle().fill(workspace.online ? mintInk : .orange).frame(width: 7, height: 7)
                        Text(workspace.service?.credential.origin.host() ?? "").lineLimit(1)
                        if !workspace.online { Text(workspace.loading ? "连接中" : "离线") }
                    }.font(.caption).foregroundStyle(.secondary)
                }
                Spacer()
                Menu {
                    Button("刷新会话", systemImage: "arrow.clockwise") { workspace.refresh() }.disabled(workspace.loading)
                    Button("断开连接", systemImage: "rectangle.portrait.and.arrow.right", role: .destructive) { forgetting = true }
                } label: { Image(systemName: "ellipsis").frame(width: 44, height: 44).background(.primary.opacity(0.05), in: Circle()) }
                .menuStyle(.borderlessButton).fixedSize().accessibilityLabel("连接设置")
                Button { workspace.showSessions = false } label: {
                    Image(systemName: "xmark").frame(width: 44, height: 44).background(.primary.opacity(0.05), in: Circle())
                }.accessibilityLabel("关闭会话列表")
            }.padding(.vertical, 12)
            ScrollView {
                LazyVStack(alignment: .leading, spacing: 0) {
                    HStack {
                        Text("会话").font(.largeTitle.bold())
                        Spacer()
                        Button { workspace.open(nil) } label: {
                            Label("新任务", systemImage: "plus").font(.subheadline.bold()).padding(.horizontal, 16)
                                .frame(minHeight: 44).foregroundStyle(.white).background(iris, in: Capsule())
                        }.disabled(!workspace.canSend).opacity(workspace.canSend ? 1 : 0.55)
                    }.padding(.vertical, 20)
                    Notice(workspace: workspace)
                    Button { workspace.openMain() } label: {
                        HStack(spacing: 12) {
                            Portrait(size: 42)
                            VStack(alignment: .leading, spacing: 4) {
                                Label("主会话", systemImage: "pin.fill").font(.headline)
                                Text(workspace.onMain && workspace.running ? workspace.progress : "与 SuperIU 的长期对话")
                                    .font(.subheadline).foregroundStyle(.secondary)
                            }
                            Spacer()
                            Image(systemName: workspace.onMain ? "checkmark.circle.fill" : "chevron.right").foregroundStyle(iris)
                        }.padding(16).background(iris.opacity(0.09), in: RoundedRectangle(cornerRadius: 20))
                    }.disabled(!workspace.onMain && !workspace.canSend)
                    if let current = workspace.current {
                        row(current, active: true).padding(.top, 8)
                    } else if workspace.running && !workspace.onMain {
                        Button("查看当前任务") { workspace.showSessions = false }.padding()
                    }
                    let others = workspace.sessions.filter { $0.id != workspace.status?.sessionId }
                    if !others.isEmpty {
                        Text("最近任务").font(.subheadline.bold()).foregroundStyle(.secondary).padding(.top, 28)
                        Text(workspace.running || workspace.status?.status == "busy" ? "任务结束后可切换会话。" : "打开任务会切换服务端的当前会话。")
                            .font(.caption).foregroundStyle(.secondary).padding(.top, 6)
                        ForEach(others) { session in
                            row(session, active: false)
                            Divider()
                        }
                    } else if workspace.sessions.isEmpty && !workspace.running {
                        if workspace.loading { ProgressView().frame(maxWidth: .infinity).padding(40) }
                        else if workspace.online {
                            ContentUnavailableView("还没有独立任务", systemImage: "bubble.left.and.text.bubble.right",
                                                   description: Text("点「新任务」另开对话，主会话会保留。"))
                        }
                    }
                }.padding(.bottom, 24)
            }.refreshable { if !workspace.loading { workspace.refresh() } }
        }.padding(.horizontal, 20).frame(maxWidth: 700)
        .confirmationDialog("从本机移除连接？服务器上的会话会保留。", isPresented: $forgetting, titleVisibility: .visible) {
            Button("断开并移除本机密钥", role: .destructive) { workspace.disconnect() }
        }
    }

    private func row(_ session: Session, active: Bool) -> some View {
        Button { workspace.open(session) } label: {
            VStack(alignment: .leading, spacing: 9) {
                if active {
                    Label(workspace.running ? workspace.progress : "当前会话", systemImage: workspace.running ? "waveform" : "bubble.left.fill")
                        .font(.caption.bold()).foregroundStyle(iris)
                }
                HStack(alignment: .firstTextBaseline) {
                    Text(session.name).font(.headline).lineLimit(2)
                    Spacer(minLength: 8)
                    if let date = try? Date.ISO8601FormatStyle(includingFractionalSeconds: true).parse(session.updatedAt) {
                        Text(date, format: .dateTime.month(.defaultDigits).day().locale(Locale(identifier: "zh_CN")))
                            .font(.caption).foregroundStyle(.secondary)
                    }
                }
                if let summary = session.summary, !summary.isEmpty {
                    Text(summary).font(.subheadline).lineLimit(2).lineSpacing(3).foregroundStyle(.secondary)
                }
                if active { Label("继续会话", systemImage: "arrow.right").font(.subheadline.bold()).foregroundStyle(iris).padding(.top, 6) }
            }.padding(.vertical, 18).padding(.horizontal, active ? 17 : 2).frame(maxWidth: .infinity, alignment: .leading)
                .background(iris.opacity(active ? 0.09 : 0), in: RoundedRectangle(cornerRadius: 20)).contentShape(Rectangle())
        }.disabled(!active && !workspace.canSend)
    }
}

struct Conversation: View {
    let workspace: Workspace
    @FocusState private var editing: Bool
    var body: some View {
        VStack(spacing: 0) {
            HStack(spacing: 10) {
                Button { editing = false; workspace.showSessions = true } label: {
                    Image(systemName: "sidebar.left").font(.headline).frame(width: 44, height: 44)
                }.accessibilityLabel("会话列表和新任务")
                VStack(alignment: .leading, spacing: 3) {
                    Text(workspace.onMain ? "主会话" : workspace.current?.name ?? "新任务").font(.headline).lineLimit(1)
                    Text(workspace.online ? workspace.status?.model ?? "" : workspace.status == nil ? "连接中" : "正在重连")
                        .font(.caption).foregroundStyle(.secondary)
                }
                Spacer()
                Button { workspace.refresh() } label: {
                    Image(systemName: "arrow.clockwise").frame(width: 44, height: 44)
                }.disabled(workspace.loading).accessibilityLabel("同步进度")
            }.padding(8)
            Divider()
            Notice(workspace: workspace)
            if workspace.status?.status == "busy" {
                Button { workspace.watchTask() } label: {
                    Label("其他任务正在运行，查看进度", systemImage: "waveform")
                        .font(.subheadline.bold()).foregroundStyle(iris).padding(14)
                }.disabled(workspace.loading)
            }
            ScrollViewReader { reader in
                ScrollView {
                    LazyVStack(alignment: .leading, spacing: 22) {
                        if workspace.status == nil {
                            if workspace.loading { ProgressView("正在同步主会话").frame(maxWidth: .infinity).padding(.top, 48) }
                        } else if workspace.messages.isEmpty && !workspace.running {
                            VStack(alignment: .leading, spacing: 12) {
                                Portrait(size: 56)
                                Text(workspace.onMain ? "今天想聊什么？" : "今天要做什么？").font(.title2.bold())
                                Text(workspace.onMain ? "这里是你的主会话。新建任务不会打断这段对话。" : "任务会在已连接的服务上执行。")
                                    .foregroundStyle(.secondary)
                            }.padding(.top, 48)
                        }
                        ForEach(workspace.messages) { message in historyRow(message) }
                        if !workspace.reply.isEmpty { bubble(workspace.reply, user: false) }
                        if workspace.running {
                            Label(workspace.progress, systemImage: "waveform").font(.subheadline.bold()).foregroundStyle(iris)
                        }
                        if let event = workspace.approval { approval(event) }
                        Color.clear.frame(height: 1).id("end")
                    }.padding(20)
                }.scrollDismissesKeyboard(.interactively)
                    .onChange(of: workspace.messages.last?.id, initial: true) { _, _ in reader.scrollTo("end") }
                    .onChange(of: workspace.reply) { _, _ in reader.scrollTo("end") }
                    .onChange(of: workspace.approval?.toolCallId) { _, _ in reader.scrollTo("end") }
            }
            if let id = workspace.status?.sessionId {
                HStack(alignment: .bottom, spacing: 8) {
                    TextField("给 SuperIU 发消息", text: Binding(get: { workspace.drafts[id] ?? "" },
                            set: { workspace.drafts[id] = $0 }), axis: .vertical)
                        .textFieldStyle(.plain).lineLimit(1...6).focused($editing).padding(.leading, 10).padding(.vertical, 10)
                    let enabled = workspace.canSend && !(workspace.drafts[id] ?? "").trimmingCharacters(in: .whitespacesAndNewlines).isEmpty
                    Button { editing = false; workspace.send() } label: {
                        Image(systemName: "arrow.up").font(.title3.bold()).frame(width: 44, height: 44)
                            .foregroundStyle(.white).background(iris.opacity(enabled ? 1 : 0.42), in: Circle())
                    }.disabled(!enabled).accessibilityLabel("发送")
                }.padding(8).background(.primary.opacity(0.055), in: RoundedRectangle(cornerRadius: 28)).padding(14)
            }
        }.frame(maxWidth: 760)
    }

    @ViewBuilder private func historyRow(_ message: Message) -> some View {
        if message.role == "tool" {
            let results = message.toolResults ?? []
            ForEach(results.indices, id: \.self) { index in
                let result = results[index]
                let icon = result.isError == true ? "exclamationmark.circle" : "checkmark.circle"
                Label(result.name, systemImage: icon).font(.caption.monospaced()).foregroundStyle(.secondary)
            }
        } else if !message.content.isEmpty && message.role != "system" {
            bubble(message.content, user: message.role == "user")
        }
    }

    @ViewBuilder private func bubble(_ text: String, user: Bool) -> some View {
        if user {
            Text(verbatim: text).lineSpacing(4).textSelection(.enabled).padding(14)
                .background(iris.opacity(0.11), in: RoundedRectangle(cornerRadius: 18))
                .padding(.leading, 34).frame(maxWidth: .infinity, alignment: .trailing)
        } else {
            VStack(alignment: .leading, spacing: 10) {
                HStack(spacing: 8) { Portrait(size: 30); Text("SuperIU").font(.subheadline.bold()) }
                Text(verbatim: text).lineSpacing(5).textSelection(.enabled).fixedSize(horizontal: false, vertical: true)
            }
        }
    }

    private func approval(_ event: Event) -> some View {
        VStack(alignment: .leading, spacing: 12) {
            Text("\(event.name ?? "工具") · \(event.riskLevel ?? "未知风险")").bold()
            Text(event.reason ?? "请核对以下操作").font(.callout)
            Text(verbatim: event.arguments ?? "无法读取参数").font(.footnote.monospaced()).textSelection(.enabled)
            HStack {
                Button("拒绝", role: .destructive) { Task { await workspace.decide(false) } }.buttonStyle(.bordered)
                Spacer()
                Button("仅允许一次") { Task { await workspace.decide(true) } }.buttonStyle(.borderedProminent)
                    .disabled(event.arguments == nil)
            }.disabled(workspace.deciding || !workspace.online)
        }.padding(16).background(.orange.opacity(0.10), in: RoundedRectangle(cornerRadius: 16))
    }
}
