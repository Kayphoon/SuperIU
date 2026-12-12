import SwiftUI

struct Composer: View {
    let workspace: Workspace
    let id: String
    var editing: FocusState<Bool>.Binding
    let compact: Bool
    let send: () -> Void
    @Environment(\.colorScheme) private var scheme

    var body: some View {
        let draft = Binding(get: { workspace.drafts[id] ?? "" }, set: { workspace.drafts[id] = $0 })
        let enabled = workspace.canSend && !draft.wrappedValue.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty
        HStack(alignment: .bottom, spacing: 0) {
            Button { editing.wrappedValue = false; workspace.showSessions = true } label: {
                Image(systemName: "plus").font(.title3).frame(width: 44, height: 44)
            }.accessibilityLabel("新建或切换会话")
            TextField(workspace.onMain ? (compact ? "消息" : "给 SuperIU 发消息") : "添加回复", text: draft, axis: .vertical)
                .textFieldStyle(.plain).lineLimit(1...5).focused(editing).padding(.vertical, 10).frame(minHeight: 44)
            Button(action: send) {
                Image(systemName: "arrow.up").font(.headline.bold()).foregroundStyle(scheme.canvas)
                    .frame(width: 36, height: 36).background(.primary, in: Circle()).padding(4)
            }.disabled(!enabled).opacity(enabled ? 1 : 0.55).accessibilityLabel("发送")
        }.padding(3).floating()
    }
}

private struct EndPosition: PreferenceKey {
    static let defaultValue: CGFloat = 0
    static func reduce(value: inout CGFloat, nextValue: () -> CGFloat) { value = nextValue() }
}

struct Conversation: View {
    let workspace: Workspace
    @Binding var reading: Bool
    var editing: FocusState<Bool>.Binding
    @Environment(\.colorScheme) private var scheme
    @Environment(\.accessibilityReduceMotion) private var reduceMotion
    @State private var scrolled = false

    var body: some View {
        ScrollViewReader { reader in
            GeometryReader { viewport in
                ScrollView {
                    LazyVStack(alignment: .leading, spacing: 10) {
                        if workspace.status == nil {
                            if workspace.loading { ProgressView("正在同步主会话").frame(maxWidth: .infinity).padding(.top, 48) }
                        } else if workspace.messages.isEmpty && !workspace.running {
                            welcome
                        }
                        ForEach(workspace.messages) { message in
                            if message.role == "tool" {
                                let tools = message.toolResults ?? []
                                ForEach(tools.indices, id: \.self) { index in
                                    let tool = tools[index]
                                    Label(tool.name, systemImage: tool.isError == true ? "exclamationmark.circle" : "checkmark.circle")
                                        .font(.caption.monospaced()).foregroundStyle(.secondary).padding(.leading, 12)
                                }
                            } else if !message.content.isEmpty && message.role != "system" {
                                bubble(message.content, user: message.role == "user")
                            }
                        }
                        if !workspace.reply.isEmpty { bubble(workspace.reply, user: false) }
                        if workspace.running {
                            Label(workspace.progress, systemImage: "waveform").font(.subheadline).foregroundStyle(.secondary)
                                .symbolEffect(.variableColor.iterative, isActive: !reduceMotion && workspace.approval == nil)
                        }
                        if let event = workspace.approval { approval(event) }
                        Color.clear.frame(height: 2).id("end")
                    }.padding(.horizontal, 16).padding(.top, 8)
                        .background(GeometryReader { content in
                            Color.clear.preference(key: EndPosition.self, value: content.frame(in: .named("timeline")).maxY)
                        })
                }
                .coordinateSpace(name: "timeline").scrollDismissesKeyboard(.interactively)
                .simultaneousGesture(DragGesture(minimumDistance: 6).onChanged { value in
                    if value.translation.height > 4 { scrolled = true }
                })
                .onPreferenceChange(EndPosition.self) { bottom in
                    let distance = bottom - viewport.size.height
                    if scrolled && distance > 100 { reading = true }
                    if distance < 10 { reading = false; scrolled = false }
                }
                .onChange(of: viewport.size.height) { _, _ in if !reading { reader.scrollTo("end", anchor: .bottom) } }
                .onChange(of: workspace.messages.last?.id, initial: true) { _, _ in if !reading { reader.scrollTo("end", anchor: .bottom) } }
                .onChange(of: workspace.reply) { _, _ in if !reading { reader.scrollTo("end", anchor: .bottom) } }
                .onChange(of: workspace.approval?.toolCallId) { _, _ in if !reading { reader.scrollTo("end", anchor: .bottom) } }
                .onChange(of: reading) { _, away in
                    if !away { scrolled = false; reader.scrollTo("end", anchor: .bottom) }
                }
                .overlay(alignment: .bottomTrailing) {
                    if reading {
                        Button { withAnimation(reduceMotion ? nil : .snappy) { reading = false } } label: {
                            Image(systemName: "arrow.down").frame(width: 44, height: 44).floating()
                        }.padding(.trailing, 16).padding(.bottom, 6).accessibilityLabel("回到最新消息")
                    }
                }
            }
        }
    }

    private var welcome: some View {
        VStack(alignment: .leading, spacing: 16) {
            Portrait(size: 58).padding(.top, 40)
            Text(workspace.onMain ? "今天想聊什么？" : "今天要做什么？").font(.title.bold())
            Text(workspace.onMain ? "这里是你的主会话。新建任务后，随时可以回来接着聊。" : "编辑好内容，点发送开始任务。")
                .foregroundStyle(.secondary).lineSpacing(4)
            if let id = workspace.status?.sessionId, (workspace.drafts[id] ?? "").isEmpty {
                TemplateStrip { template in
                    workspace.drafts[id] = template.text
                    editing.wrappedValue = true
                }.padding(.top, 12)
            }
        }
    }

    @ViewBuilder private func bubble(_ text: String, user: Bool) -> some View {
        if user {
            Text(verbatim: text).lineSpacing(4).textSelection(.enabled).padding(.horizontal, 14).padding(.vertical, 9)
                .background(scheme == .dark ? Color(red: 0.28, green: 0.13, blue: 0.09) : Color(red: 1, green: 0.78, blue: 0.70), in: RoundedRectangle(cornerRadius: 21))
                .padding(.leading, 34).frame(maxWidth: .infinity, alignment: .trailing).padding(.vertical, 5)
        } else {
            let blocks = ReplyBlock.parse(text)
            VStack(alignment: .leading, spacing: 12) {
                ForEach(blocks.indices, id: \.self) { index in
                    switch blocks[index] {
                    case .text(let body):
                        Text(verbatim: body).lineSpacing(5).textSelection(.enabled).fixedSize(horizontal: false, vertical: true)
                    case .code(let language, let code):
                        CodeCard(language: language, code: code)
                    }
                }
            }.frame(maxWidth: .infinity, alignment: .leading).padding(14).background(scheme.card, in: RoundedRectangle(cornerRadius: 21))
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

enum ReplyBlock: Equatable {
    case text(String), code(String, String)

    static func parse(_ reply: String) -> [Self] {
        guard reply.contains("```") else { return [.text(reply)] }
        var result: [Self] = []
        var lines: [Substring] = []
        var language: String?
        func flush() {
            let body = lines.joined(separator: "\n")
            if let language { result.append(.code(language, body)) }
            else if !body.isEmpty { result.append(.text(body)) }
            lines.removeAll(keepingCapacity: true)
        }
        for line in reply.split(omittingEmptySubsequences: false, whereSeparator: \.isNewline) {
            let trimmed = line.trimmingCharacters(in: .whitespaces)
            if language == nil, trimmed.hasPrefix("```"), !trimmed.dropFirst(3).contains("`") {
                flush()
                language = trimmed.dropFirst(3).trimmingCharacters(in: .whitespaces)
            } else if language != nil, trimmed == "```" {
                flush()
                language = nil
            } else { lines.append(line) }
        }
        flush()
        return result
    }
}

private struct CodeCard: View {
    let language: String
    let code: String
    @State private var expanded = false
    @State private var copied = false
    @Environment(\.colorScheme) private var scheme

    var body: some View {
        VStack(alignment: .leading, spacing: 2) {
            HStack {
                Text(language.isEmpty ? "代码" : language).font(.caption).lineLimit(1)
                Spacer()
                Button {
                    #if os(iOS)
                    UIPasteboard.general.string = code
                    #else
                    NSPasteboard.general.clearContents()
                    NSPasteboard.general.setString(code, forType: .string)
                    #endif
                    copied = true
                } label: { Image(systemName: copied ? "checkmark" : "doc.on.doc").frame(width: 44, height: 44) }
                    .accessibilityLabel(copied ? "已复制" : "复制代码")
                    .task(id: copied) {
                        if copied { try? await Task.sleep(for: .seconds(2)); copied = false }
                    }
                Button { expanded.toggle() } label: {
                    Image(systemName: expanded ? "arrow.down.right.and.arrow.up.left" : "arrow.up.left.and.arrow.down.right").frame(width: 44, height: 44)
                }.accessibilityLabel(expanded ? "收起代码" : "换行显示全部代码")
            }.foregroundStyle(.secondary)
            let snippet = Text(verbatim: code).font(.footnote.monospaced()).textSelection(.enabled).lineSpacing(4)
            if expanded { snippet.fixedSize(horizontal: false, vertical: true) }
            else { ScrollView(.horizontal) { snippet } }
        }.padding(.horizontal, 12).padding(.bottom, 14).background(scheme.canvas, in: RoundedRectangle(cornerRadius: 14))
    }
}
