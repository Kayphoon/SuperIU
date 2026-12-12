import Testing
@testable import SuperIU

struct ServiceTests {
    @Test func onlySendsCodeToHTTPSOrigin() throws {
        let code = String(repeating: "a_9-", count: 8)
        let path = "/auth/connect/" + code
        let link = try Invitation(" https://server.example:8443\(path)?label=phone\n")
        #expect(link.origin.absoluteString == "https://server.example:8443")
        #expect(link.code == code)
        for invalid in ["http://server.example", "https://a@server.example", "https://server.example/extra"] {
            #expect(throws: ServiceError.link) { try Invitation(invalid + path) }
        }
        #expect(throws: ServiceError.link) { try Invitation("https://server.example" + path + "/more") }
    }

    @Test func streamFrames() throws {
        #expect(try Event.parse(": ping") == nil)
        let chunk = try Event.parse(#"data: {"seqId":7,"type":"chunk","text":"第一行\n下一行"}"#)
        #expect(chunk?.seqId == 7)
        #expect(chunk?.text == "第一行\n下一行")
        let approval = try Event.parse(#"data: {"type":"approval_request","args":{"path":"a/b","options":[1,true]}}"#)
        #expect(approval?.arguments?.contains("a/b") == true)
        #expect(try Event.parse(#"data: {"type":"approval_request"}"#)?.arguments == nil)
        #expect(throws: (any Error).self) { try Event.parse("data: {") }
    }
}
