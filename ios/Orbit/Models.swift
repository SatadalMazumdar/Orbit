// SPDX-License-Identifier: GPL-3.0-or-later
import Foundation
import Network

// Wire models: the subset of docs/PROTOCOL.md 3 and docs/V3-API.md 3 the iPhone app reads. Every field the app
// doesn't strictly need is optional, so newer agents with more fields still decode.

struct Battery: Codable, Hashable {
    var level: Int?
    var charging: Bool?
    var plugged: Bool?
}

struct Network: Codable, Hashable {
    var type: String?
    var ssid: String?
    var tailscaleIp: String?
    var latencyMs: Int?
}

struct Device: Codable, Hashable, Identifiable {
    var id: String
    var name: String
    var kind: String?
    var os: String?
    var source: String?
    var agent: Bool?
    var online: Bool?
    var host: String?
    var port: Int?
    var battery: Battery?
    var network: Network?
    var parentId: String?
    var connected: Bool?
    var actions: [String]?
    var caps: [String]?
    var primary: String?
    var note: String?
    var hidden: Bool?

    var isOnline: Bool { online ?? false }
    var isAccessory: Bool { parentId != nil || source == "accessory" }
    var isAgent: Bool { agent ?? false }
}

struct DevicesResponse: Codable {
    var `self`: String?
    var devices: [Device]
}

struct Ping: Codable {
    var app: String
    var id: String
    var name: String
    var kind: String?
    var os: String?
    var version: String?
}

struct PairRequest: Codable {
    var code: String
    var id: String
    var name: String
    var kind: String
    var os: String
}

struct PairResponse: Codable {
    var token: String
    var agentId: String
    var agentName: String
}

struct ActionRequest: Codable {
    var action: String
    var actionId: String
}

struct ActionResponse: Codable {
    var ok: Bool?
    var action: String?
    var message: String?
}

struct Report: Codable {
    var id: String
    var name: String
    var kind: String
    var os: String
    var version: String
    var battery: Battery?
    var time: String
}

/// A PC or Mac this iPhone is paired with (its token lives in the Keychain, not here).
struct PairedAgent: Codable, Hashable, Identifiable {
    var id: String
    var name: String
    var host: String
    var port: Int
}

/// An `orbit://pair?v=2&id=…&name=…&host=…&port=…&code=…` link (docs/PROTOCOL.md 19.2), from the PC's QR code.
struct PairLink: Equatable {
    var id: String
    var name: String
    var host: String
    var port: Int
    var code: String

    init?(url: URL) {
        guard url.scheme?.lowercased() == "orbit", url.host?.lowercased() == "pair",
              let items = URLComponents(url: url, resolvingAgainstBaseURL: false)?.queryItems else { return nil }
        func q(_ k: String) -> String? { items.first { $0.name == k }?.value?.trimmingCharacters(in: .whitespaces) }
        guard q("v") == "2", let id = q("id"), !id.isEmpty, id.count <= 64,
              let host = q("host"), Tailnet.isTailnet(host), let code = q("code"), !code.isEmpty else { return nil }
        self.id = id
        self.name = q("name") ?? id
        self.host = host
        self.port = Int(q("port") ?? "") ?? 17800
        self.code = code
    }

    init(id: String, name: String, host: String, port: Int, code: String) {
        self.id = id; self.name = name; self.host = host; self.port = port; self.code = code
    }
}

enum Tailnet {
    /// 100.64.0.0/10 or fd7a:115c:a1e0::/48 — the only hosts a pairing link may point at (PROTOCOL 19.2).
    /// Address literals only, parsed as addresses: a name, a zone id or anything a URL could read differently
    /// ("fd7a:115c:a1e0:x@other.host") is refused. The request URL is built from the same string, so the bearer
    /// token can only ever go to the address checked here.
    static func isTailnet(_ host: String) -> Bool {
        var h = host
        if h.hasPrefix("[") && h.hasSuffix("]") { h = String(h.dropFirst().dropLast()) }
        guard !h.isEmpty, h.count <= 45, h.allSatisfy({ $0.isASCII && ($0.isHexDigit || $0 == "." || $0 == ":") }) else { return false }
        if h.contains(":") {
            guard let v6 = IPv6Address(h) else { return false }
            let b = [UInt8](v6.rawValue)
            return b.count == 16 && Array(b[0..<6]) == [0xfd, 0x7a, 0x11, 0x5c, 0xa1, 0xe0]
        }
        guard h.split(separator: ".", omittingEmptySubsequences: false).count == 4, let v4 = IPv4Address(h) else { return false }
        let b = [UInt8](v4.rawValue)
        return b.count == 4 && b[0] == 100 && (64...127).contains(b[1])
    }
}

/// Human labels for agent action ids (docs/PROTOCOL.md 4.1).
enum Actions {
    static let labels: [String: String] = [
        "lock": "Lock", "sleep": "Sleep", "screen_off": "Screen off", "shutdown": "Shut down",
        "restart": "Restart", "hibernate": "Hibernate", "logoff": "Sign out", "cancel": "Cancel shutdown",
        "play_pause": "Play / Pause", "next": "Next", "previous": "Previous", "mute": "Mute",
        "volume_up": "Volume up", "volume_down": "Volume down", "wake": "Wake", "ring": "Ring",
        "ring_stop": "Stop ringing",
    ]
    static let icons: [String: String] = [
        "lock": "lock.fill", "sleep": "moon.fill", "screen_off": "display", "shutdown": "power",
        "restart": "arrow.clockwise", "hibernate": "zzz", "logoff": "rectangle.portrait.and.arrow.right",
        "cancel": "xmark.circle", "play_pause": "playpause.fill", "next": "forward.fill",
        "previous": "backward.fill", "mute": "speaker.slash.fill", "volume_up": "speaker.plus.fill",
        "volume_down": "speaker.minus.fill", "wake": "sunrise.fill", "ring": "bell.and.waves.left.and.right",
        "ring_stop": "bell.slash.fill",
    ]
    /// Destructive actions need a confirmation first (PROTOCOL 4.1).
    static let destructive: Set<String> = ["shutdown", "restart", "hibernate", "logoff"]
    /// The order actions are offered in; anything else the agent lists comes after, by name.
    static let order = ["lock", "sleep", "screen_off", "play_pause", "previous", "next", "volume_down", "volume_up",
                        "mute", "ring", "ring_stop", "wake", "cancel", "restart", "shutdown", "hibernate", "logoff"]

    static func label(_ id: String) -> String {
        labels[id] ?? (id.hasPrefix("custom:") ? String(id.dropFirst(7)) : id)
    }

    static func sorted(_ ids: [String]) -> [String] {
        ids.sorted { a, b in
            let ia = order.firstIndex(of: a) ?? Int.max, ib = order.firstIndex(of: b) ?? Int.max
            return ia == ib ? a < b : ia < ib
        }
    }
}
