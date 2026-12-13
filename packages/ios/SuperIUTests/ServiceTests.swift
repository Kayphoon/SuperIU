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

    @Test func codeBlocksPreserveIndentationAndStreamingText() {
        let partial = "说明\n```swift\n  let x = 1\n\n  print(x)"
        let first: [ReplyBlock] = [.text("说明"), .code("swift", "  let x = 1\n\n  print(x)")]
        #expect(ReplyBlock.parse(partial) == first)
        #expect(ReplyBlock.parse(partial + "\n```\n继续\n```\n42\n```") == first + [.text("继续"), .code("", "42")])
        #expect(ReplyBlock.parse("行内 ```示例``` 不拆分") == [.text("行内 ```示例``` 不拆分")])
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
