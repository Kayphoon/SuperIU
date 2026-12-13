import Foundation
import Observation

@Observable @MainActor
final class Workspace {
    private(set) var service: Service?
    private(set) var sessions: [Session] = []
    private(set) var status: Status?
    private(set) var messages: [Message] = []
    private(set) var loading = false
    private(set) var online = false
    private(set) var running = false
    private(set) var progress = ""
    private(set) var reply = ""
    private(set) var approval: Event?
    private(set) var deciding = false
    var notice: String?
    var showSessions = false
    var drafts: [String: String] = [:]

    private var observer: Task<Void, Never>?
    private var turn: String?
    private var cursor = 0
    private var pending: (session: String, prompt: String, previousUser: String?)?
    private var foreground = false

    var onMain: Bool { status?.isMain ?? true }
    var current: Session? { sessions.first { $0.id == status?.sessionId } }
    var canSend: Bool { online && !running && !loading && status?.status == "idle" }

    func activate() {
        guard !foreground else { return }
        foreground = true
        do {
            if service == nil, let saved = try Credential.load() { service = Service(credential: saved) }
            refresh()
        } catch { notice = error.localizedDescription }
    }

    func background() {
        foreground = false
        observer?.cancel()
        online = false
    }

    func connect(_ link: String) async {
        guard !loading else { return }
        loading = true
        notice = nil
        do {
            let credential = try await Service.pair(Invitation(link))
            try credential.save()
            service = Service(credential: credential)
            loading = false
            refresh()
        } catch {
            loading = false
            notice = error.localizedDescription
        }
    }

    func disconnect() {
        do { try Credential.delete() } catch { notice = error.localizedDescription; return }
        observer?.cancel()
        service = nil
        status = nil
        sessions = []
        messages = []
        drafts = [:]
        pending = nil
        loading = false
        online = false
        showSessions = false
        notice = nil
        resetTurn()
    }

    func open(_ session: Session?, draft: String = "") {
        if let session, session.id == status?.sessionId { showSessions = false; return }
        guard canSend else { return }
        observe(.select(session?.id, draft))
    }

    func openMain() {
        if onMain { showSessions = false; return }
        guard canSend else { return }
        observe(.viewMain)
    }

    func watchTask() {
        guard status?.status == "busy", !loading else { return }
        observe(.watch)
    }

    func send() {
        guard canSend, let id = status?.sessionId, let text = drafts[id]?.trimmingCharacters(in: .whitespacesAndNewlines),
              !text.isEmpty else { return }
        pending = (id, text, messages.last(where: { $0.role == "user" })?.id)
        drafts[id] = nil
        observe(.submit(id, text))
    }

    func refresh() { observe(.sync) }

    private enum Action { case sync, viewMain, watch, select(String?, String), submit(String, String) }

    // Only reads are retried. A dropped POST may already have started a turn.
    private func observe(_ action: Action) {
        guard foreground, let api = service else { return }
        observer?.cancel()
        loading = true
        notice = nil
        observer = Task {
            var next = action
            var delay = 1
            while !Task.isCancelled {
                do {
                    var main = onMain
                    switch next {
                    case .viewMain: main = true
                    case .watch: main = false
                    case .select(let id, let draft):
                        let snapshot: Snapshot = try await api.json(id == nil ? "sessions/new" : "sessions/load",
                                                                   body: id.map { ["sessionIdOrPath": $0] } ?? [:])
                        try Task.checkCancellation()
                        status = snapshot.status
                        messages = snapshot.messages
                        if id == nil, !draft.isEmpty { drafts[snapshot.status.sessionId] = draft }
                        main = snapshot.status.isMain
                        showSessions = false
                    case .submit(let id, let text):
                        var latest: Status = try await api.json("status")
                        try Task.checkCancellation()
                        if main, latest.sessionId != id, latest.status == "idle", latest.activeTurn == nil {
                            let snapshot: Snapshot = try await api.json("sessions/load", body: ["sessionIdOrPath": "main"])
                            try Task.checkCancellation()
                            latest = snapshot.status
                        }
                        guard latest.sessionId == id, latest.status == "idle", latest.activeTurn == nil else {
                            throw ServiceError.http(409)
                        }
                        messages.append(Message(id: UUID().uuidString, role: "user", content: text, toolResults: nil))
                        running = true
                        progress = "正在发送"
                        try await api.stream(session: id, prompt: text, turn: nil, after: 0, receive: consume)
                    case .sync: break
                    }
                    next = .sync
                    try Task.checkCancellation()
                    try await synchronize(api, main: main)
                    delay = 1
                } catch {
                    guard !Task.isCancelled else { return }
                    next = .sync
                    loading = false
                    online = false
                    if let problem = error as? ServiceError {
                        notice = problem.localizedDescription
                        if problem == .http(401) {
                            disconnect()
                            notice = problem.localizedDescription
                            return
                        }
                        if problem == .http(404), status == nil {
                            notice = "此服务未提供独立主会话，请更新 SuperIU 服务端后刷新。"
                            return
                        }
                        if problem == .http(429) { delay = 60 }
                    } else { notice = "连接中断，正在重连。已发送的任务不会自动重发。" }
                    try? await Task.sleep(for: .seconds(delay))
                    delay = min(15, delay * 2)
                }
            }
        }
    }

    private func synchronize(_ api: Service, main: Bool) async throws {
        let history: [Message]
        let latest: Status
        if main {
            let snapshot: Snapshot = try await api.json("sessions/main")
            guard snapshot.status.isMain else { throw ServiceError.invalidResponse }
            latest = snapshot.status
            history = snapshot.messages
        } else {
            let before: Status = try await api.json("status")
            // Another device can switch away and back between the two status reads.
            history = try await api.json("messages", expectedSessionId: before.sessionId)
            latest = try await api.json("status")
            // A leaf can be a reset or compaction entry, not a visible message.
            guard before.sessionId == latest.sessionId, before.activeTurn?.turnId == latest.activeTurn?.turnId,
                  latest.activeTurn != nil || before.leafId == latest.leafId else { return }
        }
        try Task.checkCancellation()
        let list: [Session] = try await api.json("sessions")
        try Task.checkCancellation()
        if !online, notice?.hasPrefix("连接中断") == true { notice = nil }
        if let pending {
            let lastUser = history.last(where: { $0.role == "user" })
            if latest.sessionId != pending.session || lastUser?.id == pending.previousUser || lastUser?.content != pending.prompt {
                let draft = drafts[pending.session] ?? ""
                drafts[pending.session] = draft.isEmpty ? pending.prompt : pending.prompt + "\n" + draft
                notice = "未确认送达，已保留原会话草稿。请核对记录后再发送。"
            }
            self.pending = nil
        }
        if main != onMain {
            showSessions = false
        } else if let previous = status, previous.sessionId != latest.sessionId, !showSessions {
            showSessions = true
            notice = "另一台设备切换了会话，请重新选择。" + (notice ?? "")
        }
        sessions = list.filter { !$0.isMain }
        status = latest
        online = true
        loading = false
        if let active = latest.activeTurn {
            if turn != active.turnId || cursor > active.lastSeqId {
                resetTurn()
                turn = active.turnId
                // The journal replays this entire turn including intermediate steps.
                messages = history.lastIndex(where: { $0.role == "user" }).map { Array(history[...$0]) } ?? history
            }
            running = true
            progress = approval == nil ? "正在处理" : "等待确认"
            try await api.stream(session: latest.sessionId, prompt: nil, turn: turn, after: cursor, receive: consume)
            return
        }
        resetTurn()
        messages = history
        while !Task.isCancelled {
            try await Task.sleep(for: .seconds(5))
            let check: Status = try await api.json("status")
            if latest.isMain && !check.isMain {
                let busy = check.activeTurn != nil || check.status != "idle"
                if busy != (latest.status == "busy") { return }
            } else if check.activeTurn != nil || check.sessionId != latest.sessionId || check.leafId != latest.leafId ||
                check.status != latest.status || check.model != latest.model { return }
            if showSessions || current?.title.isEmpty == true {
                let updated: [Session] = try await api.json("sessions")
                try Task.checkCancellation()
                sessions = updated.filter { !$0.isMain }
            }
        }
    }

    private func resetTurn() {
        turn = nil
        cursor = 0
        running = false
        reply = ""
        progress = ""
        approval = nil
    }

    private func consume(_ event: Event) {
        guard !Task.isCancelled else { return }
        if let seq = event.seqId {
            guard seq > cursor else { return }
            if seq != cursor + 1 { notice = "部分实时内容已过期，结束后将同步完整记录。" }
            cursor = seq
        }
        switch event.type {
        case "chunk": reply += event.text ?? ""; progress = "正在回复"
        case "step": progress = "正在思考"
        case "tool_call": progress = "正在调用 \(event.name ?? "工具")"
        case "approval_request": approval = event; progress = "等待确认"
        case "tool_result": approval = nil; progress = "正在整理结果"
        case "error": notice = event.message ?? "任务执行失败"
        case "done", "sync": approval = nil; progress = "同步记录中"
        default: break
        }
    }

    func decide(_ allow: Bool) async {
        guard !deciding, let api = service, let id = approval?.toolCallId,
              !allow || approval?.arguments != nil else { return }
        deciding = true
        defer { deciding = false }
        do {
            struct Result: Decodable { let ok: Bool }
            let _: Result = try await api.json("approve", body: ["toolCallId": id, "approved": allow])
            if approval?.toolCallId == id { approval = nil }
        } catch {
            if approval?.toolCallId == id { notice = "未能确认审批状态，请刷新核对。" }
        }
    }
}
