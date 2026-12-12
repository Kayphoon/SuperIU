import SwiftUI

struct PairView: View {
    let workspace: Workspace
    @State private var link = ""
    @Environment(\.colorScheme) private var scheme
    var body: some View {
        ScrollView {
            VStack(alignment: .leading, spacing: 22) {
                Portrait(size: 80).padding(.top, 48)
                Text("连接 SuperIU").font(.largeTitle.bold())
                Text("在电脑端打开「设置 → 设备配对」，生成一次性链接，复制到这里。")
                    .foregroundStyle(.secondary).lineSpacing(4)
                VStack(alignment: .leading, spacing: 10) {
                    Text("配对链接").font(.subheadline.bold())
                    SecureField("https://…/auth/connect/…", text: $link)
                        .textFieldStyle(.plain).autocorrectionDisabled()
                        #if os(iOS)
                        .keyboardType(.URL).textInputAutocapitalization(.never)
                        #endif
                        .padding(16).background(scheme.card, in: RoundedRectangle(cornerRadius: 16))
                        .onSubmit(connect)
                    if let invitation = try? Invitation(link) {
                        Label(invitation.origin.absoluteString, systemImage: "lock.fill").font(.footnote)
                    }
                }
                if let notice = workspace.notice { Text(notice).font(.callout).foregroundStyle(.red) }
                Button(action: connect) {
                    Text(workspace.loading ? "正在连接…" : "连接服务").font(.headline)
                        .frame(maxWidth: .infinity).padding(.vertical, 16)
                        .foregroundStyle(.white).background(coral, in: Capsule())
                }.disabled(workspace.loading)
                Label("仅通过 HTTPS 连接，设备密钥保存在本机钥匙串。", systemImage: "lock.shield")
                    .font(.footnote).foregroundStyle(.secondary).lineSpacing(3)
            }.padding(26).frame(maxWidth: 520)
        }.background(scheme.canvas.ignoresSafeArea())
    }
    private func connect() { Task { await workspace.connect(link) } }
}

struct SessionList: View {
    let workspace: Workspace
    var selected: () -> Void = {}
    @State private var expanded = false
    @Environment(\.colorScheme) private var scheme
    var body: some View {
        VStack(spacing: 16) {
            HStack {
                Button { workspace.showSessions = false } label: { Image(systemName: "xmark").frame(width: 44, height: 44).floating() }.accessibilityLabel("关闭")
                Spacer()
                Text("会话").font(.headline)
                Spacer()
                Button { workspace.refresh() } label: { Image(systemName: "arrow.clockwise").frame(width: 44, height: 44).floating() }
                    .disabled(workspace.loading).accessibilityLabel("刷新会话")
            }
            ScrollView {
                VStack(alignment: .leading, spacing: 14) {
                    if let notice = workspace.notice { Text(notice).foregroundStyle(.orange).font(.footnote) }
                    Button { workspace.open(nil); selected() } label: {
                        Label("新建会话", systemImage: "plus").frame(maxWidth: .infinity, alignment: .leading).padding(16).background(scheme.card, in: Capsule())
                    }.disabled(!workspace.canSend)
                    Text("当前工作区").foregroundStyle(.secondary).padding(.top, 12)
                    VStack(spacing: 0) {
                        Button { workspace.openMain(); selected() } label: {
                            HStack {
                                Portrait(size: 32); Text("主会话").bold(); Spacer()
                                Image(systemName: workspace.onMain ? "checkmark" : "pin").foregroundStyle(coral)
                            }.padding(.vertical, 14).contentShape(Rectangle())
                        }.disabled(!workspace.onMain && !workspace.canSend)
                        ForEach(workspace.sessions.prefix(expanded ? workspace.sessions.count : 3)) { session in
                            Divider()
                            Button { workspace.open(session); selected() } label: {
                                HStack {
                                    SessionLabel(session: session)
                                    Image(systemName: session.id == workspace.status?.sessionId ? "checkmark" : "chevron.right").foregroundStyle(.secondary)
                                }.padding(.vertical, 14).contentShape(Rectangle())
                            }.disabled(!workspace.canSend && session.id != workspace.status?.sessionId)
                        }
                        if !expanded && workspace.sessions.count > 3 {
                            Divider()
                            Button("显示全部 \(workspace.sessions.count) 个任务") { withAnimation { expanded = true } }
                                .foregroundStyle(.blue).frame(maxWidth: .infinity, alignment: .leading).padding(.vertical, 14)
                        }
                    }.padding(.horizontal, 16).background(scheme.card, in: RoundedRectangle(cornerRadius: 22))
                    Text(workspace.running || workspace.status?.status == "busy" ? "任务结束后可切换会话。" : "打开任务会切换服务端的当前会话。")
                        .font(.footnote).foregroundStyle(.secondary)
                    Text("服务器").foregroundStyle(.secondary).padding(.top, 18)
                    Connection(workspace: workspace).padding(16).background(scheme.card, in: RoundedRectangle(cornerRadius: 20))
                }
            }
        }.padding(20).background(scheme.canvas.ignoresSafeArea())
    }
}

private struct Connection: View {
    let workspace: Workspace
    var body: some View {
        HStack(spacing: 14) {
            Image(systemName: "server.rack").font(.title2)
            VStack(alignment: .leading, spacing: 4) {
                Text(workspace.service?.credential.origin.host() ?? "").lineLimit(1)
                Text(workspace.online ? "已连接" : workspace.loading ? "正在连接" : "离线").font(.caption).foregroundStyle(.secondary)
            }
            Spacer()
            Circle().fill(workspace.online ? .green : .orange).frame(width: 9, height: 9)
        }
    }
}

struct SettingsPanel: View {
    let workspace: Workspace
    @Environment(\.dismiss) private var dismiss
    @AppStorage("appearance") private var appearance = "system"
    @State private var forgetting = false
    var body: some View {
        NavigationStack {
            Form {
                Section("工作区") {
                    Connection(workspace: workspace)
                    LabeledContent("模型", value: workspace.status?.model ?? "正在同步")
                    Button("同步进度") { workspace.refresh(); dismiss() }.disabled(workspace.loading)
                }
                Section("显示") {
                    Picker(selection: $appearance) {
                        Text("跟随系统").tag("system")
                        Text("浅色").tag("light")
                        Text("深色").tag("dark")
                    } label: { Label("外观", systemImage: "circle.lefthalf.filled") }.pickerStyle(.menu)
                }
                Section {
                    Button("断开连接", role: .destructive) { forgetting = true }
                } footer: { Text("仅移除本机密钥，服务器上的会话会保留。") }
            }.formStyle(.grouped).navigationTitle("设置").toolbar {
                ToolbarItem(placement: .confirmationAction) { Button("完成") { dismiss() } }
            }.confirmationDialog("从本机移除连接？", isPresented: $forgetting, titleVisibility: .visible) {
                Button("断开并移除本机密钥", role: .destructive) { workspace.disconnect() }
            }
        }
    }
}

struct Profile: View {
    let workspace: Workspace
    let close: () -> Void
    @Environment(\.colorScheme) private var scheme
    var body: some View {
        ScrollView {
            VStack(spacing: 18) {
                Portrait(size: 88)
                Text("SuperIU").font(.title.bold())
                Connection(workspace: workspace).padding().background(scheme.card, in: RoundedRectangle(cornerRadius: 20))
                LabeledContent("当前模型", value: workspace.status?.model ?? "正在同步")
                LabeledContent("主会话", value: "长期保留")
                LabeledContent("独立任务", value: "\(workspace.sessions.count)")
                Button("同步进度") { workspace.refresh(); close() }.buttonStyle(.bordered).disabled(workspace.loading)
            }.padding(24)
        }.frame(maxWidth: .infinity, maxHeight: .infinity).background(scheme.canvas)
            .overlay(alignment: .topLeading) {
                Button(action: close) { Image(systemName: "chevron.left").frame(width: 44, height: 44).floating() }.padding().accessibilityLabel("返回主会话")
            }
    }
}

struct Plugins: View {
    struct Catalog: Decodable {
        struct Server: Decodable {
            struct Tool: Decodable { let name: String; let description: String }
            let name: String
            let enabled: Bool
            let connected: Bool
            let tools: [Tool]
        }
        let statuses: [Server]
    }
    let workspace: Workspace
    @Environment(\.dismiss) private var dismiss
    @State private var catalog: Catalog?
    @State private var errorMessage: String?
    @State private var search = ""

    var body: some View {
        NavigationStack {
            Group {
                if let catalog {
                    let matches = catalog.statuses.filter { server in
                        search.isEmpty || server.name.localizedCaseInsensitiveContains(search) || server.tools.contains { $0.name.localizedCaseInsensitiveContains(search) }
                    }
                    if matches.isEmpty {
                        ContentUnavailableView(search.isEmpty ? "尚未配置插件" : "未找到插件", systemImage: "square.grid.2x2",
                                               description: Text("这里显示当前服务的 MCP 连接和工具。"))
                    } else {
                        List(matches, id: \.name) { server in
                            DisclosureGroup {
                                ForEach(server.tools, id: \.name) { tool in
                                    VStack(alignment: .leading) { Text(tool.name).bold(); Text(tool.description).font(.caption) }
                                }
                            } label: {
                                LabeledContent(server.name, value: server.connected ? "已连接 · \(server.tools.count)" : server.enabled ? "未连接" : "已停用")
                            }
                        }
                    }
                } else if let errorMessage {
                    VStack { Text(errorMessage); Button("重新加载") { Task { await load() } } }.padding()
                } else { ProgressView() }
            }.navigationTitle("插件").searchable(text: $search, prompt: "搜索插件或工具").toolbar {
                ToolbarItem(placement: .cancellationAction) { Button("关闭") { dismiss() } }
            }.task { await load() }
        }
    }

    private func load() async {
        errorMessage = nil
        do { catalog = try await workspace.service?.json("mcp") }
        catch { errorMessage = error.localizedDescription }
    }
}
