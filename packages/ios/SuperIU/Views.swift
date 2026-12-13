import SwiftUI

let coral = Color(red: 0.78, green: 0.32, blue: 0.19)

extension ColorScheme {
    var canvas: Color { Color(white: self == .dark ? 0.055 : 0.97) }
    var card: Color { self == .dark ? Color(white: 0.13) : Color(red: 0.93, green: 0.925, blue: 0.92) }
}

extension View {
    @ViewBuilder func floating() -> some View {
        #if os(iOS) && compiler(>=6.2)
        if #available(iOS 26, *) {
            glassEffect(.regular, in: Capsule())
        } else { frosted }
        #else
        frosted
        #endif
    }

    private var frosted: some View {
        background {
            Capsule().fill(.thinMaterial)
                .overlay(Capsule().fill(LinearGradient(colors: [.white.opacity(0.09), .clear, .white.opacity(0.03)], startPoint: .top, endPoint: .bottom)))
                .overlay(Capsule().stroke(.primary.opacity(0.12), lineWidth: 0.7))
                .shadow(color: .black.opacity(0.09), radius: 8, y: 3)
        }
    }
}

struct Portrait: View {
    var size: CGFloat
    var body: some View {
        Image("Portrait").resizable().scaledToFit().frame(width: size, height: size)
            .clipShape(Circle()).accessibilityHidden(true)
    }
}

struct RootView: View {
    let workspace: Workspace
    @AppStorage("appearance") private var appearance = "system"

    var body: some View {
        Group {
            if workspace.service == nil { PairView(workspace: workspace) }
            else { Home(workspace: workspace) }
        }
        .preferredColorScheme(appearance == "system" ? nil : appearance == "dark" ? .dark : .light)
        .tint(coral).buttonStyle(.plain).font(.body)
    }
}

enum Page: Int, CaseIterable {
    case chat, tasks, create
    var title: String { ["主会话", "任务", "创建"][rawValue] }
    var icon: String { ["bubble.left", "checklist", "square.and.pencil"][rawValue] }
}

struct Home: View {
    @Bindable var workspace: Workspace
    @Environment(\.colorScheme) private var scheme
    @Environment(\.scenePhase) private var phase
    @Environment(\.accessibilityReduceMotion) private var reduceMotion
    @Namespace private var highlight
    @State var page = Page.chat
    @State var drawer = false
    @GestureState(resetTransaction: Transaction(animation: .snappy(duration: 0.3))) private var drag: CGFloat = 0
    @State private var forward = true
    @State private var reading = false
    @FocusState private var editing: Bool
    @State private var panel: Panel?
    @State private var profile = false
    enum Panel: String, Identifiable {
        case settings, plugins
        var id: String { rawValue }
    }

    private var detail: Bool { page == .chat && !workspace.onMain }
    private var motion: Animation { reduceMotion ? .linear(duration: 0.1) : .snappy(duration: 0.34) }
    private var compact: Bool { page == .chat && (reading || editing) }

    var body: some View {
        GeometryReader { frame in
            let width = min(360, frame.size.width * 0.83)
            let slide = max(0, min(width, (drawer ? width : 0) + drag))
            ZStack(alignment: .leading) {
                if slide > 0 {
                    sidebar.frame(width: width).accessibilityHidden(!drawer)
                }
                screen
                    .allowsHitTesting(!drawer && !profile).accessibilityHidden(drawer || profile)
                    .overlay {
                        if slide > 0 {
                            Color.black.opacity(0.49 * slide / width).onTapGesture { toggleDrawer(false) }
                        }
                    }
                    .clipShape(RoundedRectangle(cornerRadius: slide / width * 46, style: .continuous))
                    .shadow(color: .black.opacity(slide / width * 0.27), radius: 22)
                    .offset(x: slide)
                if profile {
                    Profile(workspace: workspace) { withAnimation(motion) { profile = false } }
                        .transition(reduceMotion ? .opacity : .scale(scale: 0.12, anchor: .top).combined(with: .opacity))
                }
            }
            .frame(width: frame.size.width, height: frame.size.height, alignment: .leading)
            .background(scheme.canvas.ignoresSafeArea()).clipped()
            .simultaneousGesture(drawerSwipe(width), including: profile ? .subviews : .all)
        }
        .animation(motion, value: drawer)
        .onChange(of: workspace.status?.sessionId) { old, _ in
            if old != nil { navigate(.chat) }
            reading = false
        }
        .sheet(isPresented: $workspace.showSessions) {
            SessionList(workspace: workspace) { navigate(.chat) }
                .blur(radius: phase == .active ? 0 : 20)
        }
        .sheet(item: $panel) { item in
            Group {
                switch item {
                case .settings: SettingsPanel(workspace: workspace)
                case .plugins: Plugins(workspace: workspace)
                }
            }.presentationDragIndicator(.visible).blur(radius: phase == .active ? 0 : 20)
        }
    }

    private func toggleDrawer(_ open: Bool) {
        editing = false
        withAnimation(motion) { drawer = open }
    }

    private func drawerSwipe(_ width: CGFloat) -> some Gesture {
        DragGesture(minimumDistance: 14)
            .updating($drag) { value, offset, transaction in
                guard drawer || value.startLocation.x < 28,
                      abs(value.translation.width) > abs(value.translation.height) else { return }
                transaction.animation = nil
                offset = value.translation.width
            }
            .onEnded { value in
                guard drawer || value.startLocation.x < 28,
                      abs(value.translation.width) > abs(value.translation.height) else { return }
                toggleDrawer((drawer ? width : 0) + value.predictedEndTranslation.width > width / 2)
            }
    }

    private func navigate(_ target: Page) {
        editing = false
        forward = target.rawValue > page.rawValue
        withAnimation(motion) {
            drawer = false
            if target != page { reading = false }
            page = target
        }
    }

    private func select(_ target: Page) {
        if target == .chat, !workspace.onMain, workspace.canSend {
            toggleDrawer(false)
            workspace.openMain()
            return
        }
        navigate(target)
    }

    private func choose(_ session: Session?) {
        if let session, session.id == workspace.status?.sessionId { navigate(.chat); return }
        toggleDrawer(false)
        workspace.open(session)
    }

    private var screen: some View {
        VStack(spacing: 0) {
            header.padding(.horizontal, 16).padding(.vertical, 6)
            if let notice = workspace.notice {
                HStack {
                    Text(notice).frame(maxWidth: .infinity, alignment: .leading)
                    Button("刷新") { workspace.refresh() }.bold().disabled(workspace.loading)
                }.font(.footnote).padding(12).background(.orange.opacity(0.12), in: RoundedRectangle(cornerRadius: 14)).padding(.horizontal)
            }
            if workspace.status?.status == "busy" {
                Button { workspace.watchTask(); navigate(.chat) } label: {
                    Label("其他任务正在运行，查看进度", systemImage: "waveform").font(.subheadline.bold()).padding(12)
                }.disabled(workspace.loading)
            }
            ZStack {
                Group {
                    switch page {
                    case .chat:
                        Conversation(workspace: workspace, reading: $reading, editing: $editing)
                            .id(workspace.status?.sessionId)
                    case .tasks: TaskList(workspace: workspace, choose: choose)
                    case .create: Create(workspace: workspace, choose: choose)
                    }
                }.id(page).transition(reduceMotion ? .opacity : .push(from: forward ? .trailing : .leading))
            }.frame(maxWidth: .infinity, maxHeight: .infinity).clipped()
            VStack(spacing: 11) {
                if page == .chat, let id = workspace.status?.sessionId {
                    HStack(alignment: .bottom, spacing: 8) {
                        if compact && !detail {
                            Button { reading = false; editing = false } label: {
                                Image(systemName: "bubble.left").frame(width: 50, height: 50).floating()
                            }.accessibilityLabel("展开导航").transition(.scale.combined(with: .opacity))
                        }
                        Composer(workspace: workspace, id: id, editing: $editing, compact: compact) {
                            reading = false
                            editing = false
                            workspace.send()
                        }
                    }
                }
                if !detail && !compact {
                    dock.transition(reduceMotion ? .opacity : .move(edge: .bottom).combined(with: .opacity))
                }
            }.padding(.horizontal, 16).padding(.vertical, 6).animation(motion, value: compact)
        }.background(scheme.canvas)
    }

    private var header: some View {
        ZStack {
            HStack(spacing: 10) {
                Button { if detail { navigate(.tasks) } else { toggleDrawer(true) } } label: {
                    Image(systemName: detail ? "chevron.left" : "line.3.horizontal.decrease").frame(width: 46, height: 46).floating()
                }.accessibilityLabel(detail ? "返回任务" : "打开侧栏")
                if detail {
                    Button { workspace.showSessions = true } label: {
                        HStack {
                            Image(systemName: "text.alignleft").foregroundStyle(.secondary)
                            VStack(alignment: .leading, spacing: 3) {
                                Text(workspace.current?.name ?? "新任务").font(.subheadline.bold()).lineLimit(1)
                                Text(workspace.running ? workspace.progress : "\(workspace.messages.count) 条消息").font(.caption).foregroundStyle(.secondary)
                            }.frame(maxWidth: .infinity, alignment: .leading)
                        }.padding(.horizontal, 16).frame(minHeight: 52).floating()
                    }
                    Button { select(.chat) } label: {
                        Image(systemName: "bubble.left").frame(width: 46, height: 46).floating()
                    }.disabled(!workspace.canSend).accessibilityLabel("回到主会话")
                } else {
                    Spacer()
                    HStack(spacing: 0) {
                        Button { panel = .plugins } label: { Image(systemName: "square.grid.2x2").frame(width: 46, height: 46) }
                            .accessibilityLabel("插件")
                        Button { panel = .settings } label: {
                            Image(systemName: "person.crop.circle").font(.title2).frame(width: 46, height: 46)
                        }.accessibilityLabel("设置")
                    }.floating()
                }
            }
            if !detail {
                if page == .chat {
                    Button { editing = false; withAnimation(motion) { profile = true } } label: {
                        Portrait(size: 38).frame(width: 58, height: 58).floating()
                    }.accessibilityLabel("主会话，查看 SuperIU 信息")
                } else { Text(page.title).font(.headline) }
            }
        }.frame(minHeight: 58)
    }

    private var dock: some View {
        HStack(spacing: 8) {
            HStack(spacing: 0) {
                ForEach(Page.allCases, id: \.self) { tab in
                    Button { select(tab) } label: {
                        Image(systemName: tab.icon).symbolVariant(page == tab ? .fill : .none)
                            .font(.title3).foregroundStyle(page == tab ? .primary : .secondary)
                            .frame(maxWidth: .infinity).frame(height: 48).contentShape(Capsule())
                            .background {
                                if page == tab {
                                    Capsule().fill(.primary.opacity(0.105)).matchedGeometryEffect(id: "tab", in: highlight)
                                }
                            }
                    }.accessibilityLabel(tab.title).accessibilityAddTraits(page == tab ? .isSelected : [])
                }
            }.padding(4).floating()
            Button { workspace.showSessions = true } label: {
                Image(systemName: "laptopcomputer").font(.title3).frame(width: 56, height: 56).floating()
            }.accessibilityLabel("会话与服务器")
        }
    }

    private var sidebar: some View {
        VStack(alignment: .leading, spacing: 14) {
            HStack { Portrait(size: 34); Text("SuperIU").font(.title2.bold()) }.padding(.top, 24)
            Divider()
            Button { select(.chat) } label: {
                HStack(spacing: 14) {
                    Image(systemName: "square.3.layers.3d").foregroundStyle(coral)
                    VStack(alignment: .leading) {
                        Text("主会话").font(.headline)
                        Text("长期保留").font(.caption).foregroundStyle(.secondary)
                    }
                    Spacer()
                }.padding(14).background(.primary.opacity(0.12), in: RoundedRectangle(cornerRadius: 18))
            }.disabled(!workspace.onMain && !workspace.canSend)
            Button { choose(nil) } label: { Label("新建任务", systemImage: "plus").padding(12) }.disabled(!workspace.canSend)
            ScrollView {
                LazyVStack(alignment: .leading, spacing: 0) {
                    ForEach(workspace.sessions) { session in
                        Button { choose(session) } label: {
                            Label(session.name, systemImage: "bubble.left").lineLimit(1).padding(12).frame(maxWidth: .infinity, alignment: .leading)
                        }.disabled(!workspace.canSend && session.id != workspace.status?.sessionId)
                    }
                }
            }
            Button { panel = .settings } label: { Label("设置", systemImage: "gearshape").padding(12) }
        }.padding(16)
    }
}
