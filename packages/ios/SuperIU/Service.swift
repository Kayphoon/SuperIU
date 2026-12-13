import Foundation
import Security

enum ServiceError: LocalizedError, Equatable {
    case link, unprotected, keychain, invalidResponse, http(Int)

    var errorDescription: String? {
        switch self {
        case .link: return "请粘贴以 https:// 开头的完整配对链接。"
        case .unprotected: return "服务允许匿名访问。请先启用严格配对并检查反向代理。"
        case .keychain: return "无法访问本机钥匙串，请解锁后重试。"
        case .invalidResponse: return "服务返回了无法识别的内容，请检查地址和服务版本。"
        case .http(401): return "配对已失效，请在 SuperIU 中生成新链接。"
        case .http(409): return "会话已切换或有任务正在运行，请刷新后确认。"
        case .http(429): return "尝试次数过多，请稍后再连接。"
        case .http(let code): return "服务暂时无法完成请求（HTTP \(code)）。"
        }
    }
}

struct Invitation {
    let origin: URL
    let code: String

    init(_ raw: String) throws {
        let link = raw.trimmingCharacters(in: .whitespacesAndNewlines)
        let prefix = "/auth/connect/"
        guard var parts = URLComponents(string: link), parts.scheme?.lowercased() == "https",
              parts.host?.isEmpty == false, parts.user == nil, parts.password == nil,
              parts.fragment == nil, parts.percentEncodedPath.hasPrefix(prefix) else { throw ServiceError.link }
        code = String(parts.percentEncodedPath.dropFirst(prefix.count))
        guard code.range(of: "^[A-Za-z0-9_-]{32}$", options: .regularExpression) != nil else { throw ServiceError.link }
        parts.path = ""
        parts.query = nil
        guard let url = parts.url else { throw ServiceError.link }
        origin = url
    }
}

struct Credential: Codable {
    let origin: URL
    let key: String

    private static let query: [String: Any] = [
        kSecClass as String: kSecClassGenericPassword,
        kSecAttrService as String: "com.kayphoon.superiu.ios",
        kSecAttrAccount as String: "paired-service"
    ]

    static func load() throws -> Self? {
        var request = query
        request[kSecReturnData as String] = true
        var result: CFTypeRef?
        let status = SecItemCopyMatching(request as CFDictionary, &result)
        if status == errSecItemNotFound { return nil }
        guard status == errSecSuccess, let data = result as? Data else { throw ServiceError.keychain }
        return try JSONDecoder().decode(Self.self, from: data)
    }

    func save() throws {
        let attributes: [String: Any] = [
            kSecValueData as String: try JSONEncoder().encode(self),
            kSecAttrAccessible as String: kSecAttrAccessibleWhenUnlockedThisDeviceOnly
        ]
        let status = SecItemUpdate(Self.query as CFDictionary, attributes as CFDictionary)
        if status == errSecItemNotFound {
            let item = Self.query.merging(attributes) { _, new in new }
            guard SecItemAdd(item as CFDictionary, nil) == errSecSuccess else { throw ServiceError.keychain }
        } else if status != errSecSuccess { throw ServiceError.keychain }
    }

    static func delete() throws {
        let status = SecItemDelete(query as CFDictionary)
        guard status == errSecSuccess || status == errSecItemNotFound else { throw ServiceError.keychain }
    }
}

struct Session: Decodable, Identifiable {
    let id: String
    let isMain: Bool
    let title: String
    let summary: String?
    let updatedAt: String
    var name: String { title.isEmpty ? "会话 · \(id.prefix(6))" : title }
}

struct Message: Decodable, Identifiable {
    let id: String
    let role: String
    let content: String
    let toolResults: [Tool]?
    struct Tool: Decodable {
        let name: String
        let isError: Bool?
    }
}

struct Status: Decodable {
    struct Turn: Decodable { let turnId: String; let lastSeqId: Int }
    let activeTurn: Turn?
    let sessionId: String
    let isMain: Bool
    let status: String
    let model: String
    let leafId: String?
}

struct Snapshot: Decodable {
    let status: Status
    let messages: [Message]
}

struct Event: Decodable {
    let type: String
    let seqId: Int?
    let text: String?
    let message: String?
    let name: String?
    let toolCallId: String?
    let reason: String?
    let riskLevel: String?
    var arguments: String? = nil

    static func parse(_ line: String) throws -> Event? {
        guard line.hasPrefix("data:") else { return nil }
        let data = Data(line.dropFirst(5).utf8)
        var event = try JSONDecoder().decode(Self.self, from: data)
        if event.type == "approval_request",
           let object = try JSONSerialization.jsonObject(with: data) as? [String: Any],
           let args = object["args"] as? [String: Any] {
            let json = try JSONSerialization.data(withJSONObject: args, options: [.prettyPrinted, .sortedKeys, .withoutEscapingSlashes])
            event.arguments = String(decoding: json, as: UTF8.self)
        }
        return event
    }
}

private final class NoRedirects: NSObject, URLSessionTaskDelegate {
    func urlSession(_ session: URLSession, task: URLSessionTask,
                    willPerformHTTPRedirection response: HTTPURLResponse, newRequest request: URLRequest,
                    completionHandler: @escaping (URLRequest?) -> Void) {
        completionHandler(nil)
    }
}

struct Service {
    let credential: Credential
    private static let transport: URLSession = {
        let configuration = URLSessionConfiguration.ephemeral
        configuration.httpCookieStorage = nil
        configuration.urlCredentialStorage = nil
        configuration.urlCache = nil
        configuration.timeoutIntervalForRequest = 35
        return URLSession(configuration: configuration, delegate: NoRedirects(), delegateQueue: nil)
    }()

    static func pair(_ invitation: Invitation) async throws -> Credential {
        let anonymous = Service(credential: Credential(origin: invitation.origin, key: ""))
        let (_, probe) = try await transport.data(for: anonymous.request("status"))
        guard (probe as? HTTPURLResponse)?.statusCode == 401 else {
            try validate(probe)
            throw ServiceError.unprotected
        }
        let request = try anonymous.request("pair", body: ["code": invitation.code, "label": "iPhone"])
        let (_, response) = try await transport.data(for: request)
        try validate(response)
        guard let header = (response as? HTTPURLResponse)?.value(forHTTPHeaderField: "Set-Cookie"),
              let key = HTTPCookie.cookies(withResponseHeaderFields: ["Set-Cookie": header], for: invitation.origin)
                .first(where: { $0.name == "superiu_pair" })?.value,
              key.range(of: "^[a-f0-9]{64}$", options: .regularExpression) != nil else { throw ServiceError.invalidResponse }
        return Credential(origin: invitation.origin, key: key)
    }

    private static func validate(_ response: URLResponse) throws {
        guard let http = response as? HTTPURLResponse else { throw ServiceError.invalidResponse }
        guard http.statusCode == 200 else { throw ServiceError.http(http.statusCode) }
    }

    private func request(_ path: String, body: [String: Any]? = nil) throws -> URLRequest {
        var request = URLRequest(url: credential.origin.appending(path: "api/\(path)"))
        if !credential.key.isEmpty { request.setValue("Bearer \(credential.key)", forHTTPHeaderField: "Authorization") }
        if let body {
            request.httpMethod = "POST"
            request.httpBody = try JSONSerialization.data(withJSONObject: body)
            request.setValue("application/json", forHTTPHeaderField: "Content-Type")
        }
        return request
    }

    func json<T: Decodable>(_ path: String, body: [String: Any]? = nil, expectedSessionId: String? = nil) async throws -> T {
        var req = try request(path, body: body)
        if let expectedSessionId {
            req.url?.append(queryItems: [.init(name: "expectedSessionId", value: expectedSessionId)])
        }
        let (data, response) = try await Self.transport.data(for: req)
        try Self.validate(response)
        return try JSONDecoder().decode(T.self, from: data)
    }

    func stream(session: String, prompt: String?, turn: String?, after: Int,
                receive: @MainActor (Event) -> Void) async throws {
        var req: URLRequest
        if let prompt {
            req = try request("chat", body: ["prompt": prompt, "expectedSessionId": session])
        } else if let turn {
            req = try request("chat/stream")
            req.url?.append(queryItems: [.init(name: "fromSeqId", value: String(after)), .init(name: "turnId", value: turn)])
        } else { throw ServiceError.invalidResponse }
        req.setValue("text/event-stream", forHTTPHeaderField: "Accept")
        let (bytes, response) = try await Self.transport.bytes(for: req)
        defer { bytes.task.cancel() }
        try Self.validate(response)
        guard response.mimeType == "text/event-stream" else { throw ServiceError.invalidResponse }
        for try await line in bytes.lines {
            try Task.checkCancellation()
            guard let frame = try Event.parse(line) else { continue }
            await receive(frame)
            if frame.type == "done" || frame.type == "sync" { return }
        }
        throw URLError(.networkConnectionLost)
    }
}
