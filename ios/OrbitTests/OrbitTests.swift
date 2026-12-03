// SPDX-License-Identifier: GPL-3.0-or-later
import XCTest
@testable import Orbit

final class OrbitTests: XCTestCase {
    func testPairLinkParses() throws {
        let url = URL(string: "orbit://pair?v=2&id=a1b2c3d4e5f60718&name=Desk%20PC&host=100.64.100.16&port=17800&code=ABCD2345")!
        let link = try XCTUnwrap(PairLink(url: url))
        XCTAssertEqual(link, PairLink(id: "a1b2c3d4e5f60718", name: "Desk PC", host: "100.64.100.16", port: 17800, code: "ABCD2345"))
    }

    func testPairLinkRefusesNonTailnetHost() {
        XCTAssertNil(PairLink(url: URL(string: "orbit://pair?v=2&id=x&host=192.168.1.2&code=ABCD2345")!))
        XCTAssertNil(PairLink(url: URL(string: "orbit://pair?v=2&id=x&host=evil.example&code=ABCD2345")!))
        XCTAssertNil(PairLink(url: URL(string: "orbit://pair?v=1&id=x&host=100.64.0.1&key=K")!))
    }

    func testTailnetRanges() {
        XCTAssertTrue(Tailnet.isTailnet("100.64.0.1"))
        XCTAssertTrue(Tailnet.isTailnet("100.127.255.255"))
        XCTAssertFalse(Tailnet.isTailnet("100.128.0.1"))
        XCTAssertFalse(Tailnet.isTailnet("100.63.0.1"))
        XCTAssertTrue(Tailnet.isTailnet("fd7a:115c:a1e0::1"))
        XCTAssertTrue(Tailnet.isTailnet("[fd7a:115c:a1e0::1]"))
        // Parsed as addresses, never matched as text.
        XCTAssertFalse(Tailnet.isTailnet("fd7a:115c:a1e0:x@evil.example"))
        XCTAssertFalse(Tailnet.isTailnet("fd7a:115c:a1e0::1%en0"))
        XCTAssertFalse(Tailnet.isTailnet("fd7a:115c:a1e1::1"))
        XCTAssertFalse(Tailnet.isTailnet("100.64.0.1@evil.example"))
        XCTAssertFalse(Tailnet.isTailnet("100.64.0.1.evil.example"))
        XCTAssertFalse(Tailnet.isTailnet("100.64.1"))
        XCTAssertFalse(Tailnet.isTailnet("100.64.0.1/x"))
        XCTAssertFalse(Tailnet.isTailnet(""))
    }

    func testDevicesDecodeIgnoresUnknownFields() throws {
        let json = """
        {"self":"a1","devices":[
          {"id":"a1","name":"Desk PC","kind":"pc","source":"self","agent":true,"online":true,
           "actions":["shutdown","lock","sleep"],"caps":["power"],"primary":"lock","wake":{"mac":"AA:BB"},"future":1},
          {"id":"acc:bt:F8DF15A1B2C3","name":"WH-1000XM5","kind":"headphones","source":"accessory","agent":false,
           "parentId":"a1","connected":true,"online":true,"battery":{"level":70},"actions":["ring","ring_stop"]}
        ],"time":"2026-11-01T10:00:00Z"}
        """
        let r = try JSONDecoder().decode(DevicesResponse.self, from: Data(json.utf8))
        XCTAssertEqual(r.devices.count, 2)
        XCTAssertTrue(r.devices[1].isAccessory)
        XCTAssertEqual(r.devices[1].battery?.level, 70)
        XCTAssertEqual(Actions.sorted(r.devices[0].actions ?? []), ["lock", "sleep", "shutdown"])
    }
}
