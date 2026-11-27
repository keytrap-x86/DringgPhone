@testable import DringgAppCore
import Foundation
import Testing

/// URL loading stays entirely in-process; no gateway, credentials or account data are used.
private final class LimitedHostedURLProtocol: URLProtocol, @unchecked Sendable {
    override class func canInit(with request: URLRequest) -> Bool { true }
    override class func canonicalRequest(for request: URLRequest) -> URLRequest { request }
    override func startLoading() {
        guard let url = request.url,
              let response = HTTPURLResponse(url: url, statusCode: 429, httpVersion: "HTTP/1.1", headerFields: ["Retry-After": "120"]) else { return }
        client?.urlProtocol(self, didReceive: response, cacheStoragePolicy: .notAllowed)
        client?.urlProtocol(self, didLoad: Data("{\"error\":\"rate_limited\"}".utf8))
        client?.urlProtocolDidFinishLoading(self)
    }
    override func stopLoading() {}
}

struct HostedRateLimitTests {
    @Test(arguments: [(nil as String?, 60), ("", 60), ("0", 60), ("-1", 60), ("1", 1), ("120", 120),
                       ("86401", 86400), ("9999999999", 86400), ("99999999999999", 60), ("1.5", 60),
                       ("Wed, 21 Oct 2015 07:28:00 GMT", 60), (" 5", 60)])
    func retryAfterIsPositiveBoundedDecimalSeconds(_ raw: String?, _ expected: Int) {
        #expect(HostedGatewayHTTP.retryAfter(raw) == expected)
    }

    @Test func http429RetainsRetryAfterAndDoesNotMasqueradeAsUnreachable() async throws {
        let configuration = URLSessionConfiguration.ephemeral
        configuration.protocolClasses = [LimitedHostedURLProtocol.self]
        let session = URLSession(configuration: configuration)
        defer { session.invalidateAndCancel() }
        let transport = HostedGatewayHTTP(session: session)
        do {
            _ = try await transport.request(method: "POST", path: "/v1/enrollment/begin", bearer: nil, body: Data("{}".utf8))
            Issue.record("Expected HTTP 429")
        } catch let error as HostedGatewayError {
            #expect(error == .rateLimited(retryAfter: 120))
            #expect(error.message.contains("retry automatically"))
        }
    }
}
