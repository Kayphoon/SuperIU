import SwiftUI

struct TaskTemplate {
    let title: String
    let icon: String
    let color: Color
    let text: String

    static let all = [
        TaskTemplate(title: "每日待办", icon: "checklist", color: .orange, text: "帮我把今天的待办按优先级排好。"),
        TaskTemplate(title: "工作周报", icon: "calendar", color: .blue, text: "总结这周的进展和下周的安排。"),
        TaskTemplate(title: "代码审查", icon: "chevron.left.forwardslash.chevron.right", color: coral, text: "检查工作区的改动，列出可能的风险。"),
        TaskTemplate(title: "资料整理", icon: "doc.text", color: .green, text: "将下面的资料整理成提纲并标明出处。")
    ]
}

struct TemplateStrip: View {
    let pick: (TaskTemplate) -> Void
    @Environment(\.colorScheme) private var scheme
    var body: some View {
        ScrollView(.horizontal, showsIndicators: false) {
            HStack(spacing: 9) {
                ForEach(TaskTemplate.all, id: \.title) { item in
                    Button { pick(item) } label: {
                        VStack(alignment: .leading, spacing: 6) {
                            HStack {
                                Image(systemName: item.icon).foregroundStyle(item.color).frame(width: 32, height: 32)
                                    .background(item.color.opacity(0.13), in: RoundedRectangle(cornerRadius: 12))
                                Spacer()
                                Image(systemName: "plus").foregroundStyle(.secondary)
                            }.padding(.bottom, 5)
                            Text(item.title).font(.subheadline.bold())
                            Text(item.text).font(.footnote).foregroundStyle(.secondary).lineLimit(2, reservesSpace: true)
                        }.padding(13).frame(width: 164, alignment: .leading)
                            .background(scheme == .dark ? scheme.card : .white, in: RoundedRectangle(cornerRadius: 19))
                    }
                }
            }.scrollTargetLayout()
        }.scrollTargetBehavior(.viewAligned).scrollClipDisabled()
    }
}

struct TaskList: View {
    let workspace: Workspace
    let choose: (Session?) -> Void
    @State private var query = ""
    @State private var searching = false
    @State private var expanded = true
    @State private var recentFirst = true
    @State private var draft = ""
    @FocusState private var searchFocus: Bool

    private var matches: [Session] {
        let hits = workspace.sessions.filter {
            query.isEmpty || $0.name.localizedCaseInsensitiveContains(query) || ($0.summary ?? "").localizedCaseInsensitiveContains(query)
        }
        return recentFirst ? hits : hits.reversed()
    }

    var body: some View {
        VStack(spacing: 10) {
            HStack {
                if searching {
                    TextField("搜索任务和摘要", text: $query).textFieldStyle(.plain).focused($searchFocus)
                } else { Text("全部任务").font(.title3.bold()) }
                Spacer()
                if workspace.loading { ProgressView().controlSize(.small) }
                Button {
                    searching.toggle(); query = ""; searchFocus = searching
                } label: { Image(systemName: searching ? "xmark" : "magnifyingglass").frame(width: 44, height: 44) }.accessibilityLabel("搜索")
                Button { recentFirst.toggle() } label: {
                    Image(systemName: recentFirst ? "line.3.horizontal.decrease" : "arrow.up").frame(width: 36, height: 44)
                }.accessibilityLabel(recentFirst ? "最早优先" : "最近优先")
            }
            ScrollView {
                LazyVStack(alignment: .leading, spacing: 0) {
                    let results = matches
                    Button { withAnimation { expanded.toggle() } } label: {
                        HStack {
                            Text("\(recentFirst ? "最近更新" : "最早更新") · \(results.count)")
                            Image(systemName: "chevron.right").font(.caption).rotationEffect(.degrees(expanded ? 90 : 0))
                        }.font(.subheadline).foregroundStyle(.secondary).frame(height: 44)
                    }
                    if expanded {
                        ForEach(results) { session in
                            let active = session.id == workspace.status?.sessionId
                            Button { choose(session) } label: {
                                HStack(alignment: .top, spacing: 12) {
                                    Image(systemName: active ? "circle.inset.filled" : "circle.dashed").foregroundStyle(active ? Color.green : .secondary)
                                    SessionLabel(session: session, progress: active && workspace.running ? workspace.progress : nil)
                                }.padding(.vertical, 14).contentShape(Rectangle())
                            }.disabled(!workspace.canSend && !active)
                        }
                        if results.isEmpty && !workspace.loading {
                            ContentUnavailableView(query.isEmpty ? "还没有独立任务" : "没有匹配的任务", systemImage: "checklist")
                        }
                    }
                }
            }.refreshable { workspace.refresh() }.scrollDismissesKeyboard(.interactively)
            if !workspace.canSend && workspace.online { Text("当前任务结束后可切换会话。").font(.footnote).foregroundStyle(.secondary) }
            HStack {
                TextField("添加任务…", text: $draft).textFieldStyle(.plain).padding(.leading, 14)
                Button { workspace.open(nil, draft: draft) } label: {
                    Image(systemName: draft.isEmpty ? "plus.circle.fill" : "arrow.right.circle.fill").font(.title).frame(width: 44, height: 44)
                }.disabled(!workspace.canSend).accessibilityLabel("新建任务并编辑")
            }.padding(3).floating()
        }.padding(.horizontal, 16).padding(.bottom, 6)
    }
}

struct Create: View {
    let workspace: Workspace
    let choose: (Session?) -> Void
    @State private var banner = true
    @State private var grid = false
    @Environment(\.colorScheme) private var scheme
    @Environment(\.accessibilityReduceMotion) private var reduceMotion
    var body: some View {
        ScrollView {
            VStack(alignment: .leading, spacing: 16) {
                if banner {
                    VStack(spacing: 10) {
                        Image(systemName: "doc.text").font(.system(size: 82, weight: .ultraLight)).foregroundStyle(coral)
                            .symbolEffect(.pulse, isActive: !reduceMotion)
                        Button { workspace.open(nil, draft: "帮我起草一份项目计划，包含目标、里程碑和风险。") } label: {
                            HStack {
                                Label("文档", systemImage: "doc").foregroundStyle(coral)
                                Text("起草一份项目计划").lineLimit(1)
                                Spacer()
                                Image(systemName: "arrow.up.circle.fill").font(.title2).foregroundStyle(coral)
                            }.font(.subheadline).padding(8).background(scheme.card, in: Capsule())
                        }.disabled(!workspace.canSend)
                    }.padding(12).background(coral.opacity(0.13), in: RoundedRectangle(cornerRadius: 21))
                        .overlay(alignment: .topTrailing) {
                            Button { withAnimation { banner = false } } label: { Image(systemName: "xmark").frame(width: 44, height: 44) }.accessibilityLabel("关闭推荐")
                        }
                }
                Text("模板").font(.headline)
                TemplateStrip { workspace.open(nil, draft: $0.text) }.disabled(!workspace.canSend)
                HStack {
                    Text("最近任务").font(.headline)
                    Spacer()
                    Button { grid.toggle() } label: { Image(systemName: grid ? "list.bullet" : "square.grid.2x2").frame(width: 44, height: 44) }
                        .accessibilityLabel("切换布局")
                }
                LazyVGrid(columns: Array(repeating: GridItem(.flexible()), count: grid ? 2 : 1), spacing: 16) {
                    ForEach(workspace.sessions.prefix(8)) { session in
                        Button { choose(session) } label: {
                            HStack(spacing: 12) {
                                Image(systemName: "doc.text").foregroundStyle(.blue).frame(width: grid ? 38 : 80, height: 50)
                                    .background(.blue.opacity(0.12), in: RoundedRectangle(cornerRadius: 10))
                                Text(session.name).lineLimit(2).frame(maxWidth: .infinity, alignment: .leading)
                                if !grid { Image(systemName: "chevron.right").font(.caption).foregroundStyle(.secondary) }
                            }.font(.subheadline).contentShape(Rectangle())
                        }.disabled(!workspace.canSend && session.id != workspace.status?.sessionId)
                    }
                }
            }.padding(.horizontal, 16).padding(.bottom, 72)
        }.overlay(alignment: .bottomTrailing) {
            Button { choose(nil) } label: {
                Image(systemName: "plus").font(.title2).foregroundStyle(.white).frame(width: 52, height: 52).background(coral, in: Circle())
            }.padding(16).disabled(!workspace.canSend).accessibilityLabel("新建空白任务")
        }
    }
}

struct SessionLabel: View {
    let session: Session
    var progress: String? = nil
    var body: some View {
        VStack(alignment: .leading, spacing: 5) {
            HStack(alignment: .firstTextBaseline) {
                Text(session.name).font(.body.weight(.medium)).lineLimit(1)
                Spacer(minLength: 6)
                if let date = try? Date.ISO8601FormatStyle(includingFractionalSeconds: true).parse(session.updatedAt) {
                    Text(date, style: .relative).font(.caption).foregroundStyle(.secondary)
                }
            }
            Text(progress ?? session.summary ?? "继续会话").font(.subheadline).foregroundStyle(.secondary).lineLimit(1)
        }.contentShape(Rectangle())
    }
}
