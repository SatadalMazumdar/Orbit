// SPDX-License-Identifier: GPL-3.0-or-later
import Foundation
import Security

/// Device tokens, one per paired agent, in the Keychain (this device only, after first unlock).
enum TokenStore {
    private static let service = "dev.orbit.ios.token"

    static func set(_ token: String, for agentId: String) {
        delete(agentId)
        let q: [String: Any] = [
            kSecClass as String: kSecClassGenericPassword,
            kSecAttrService as String: service,
            kSecAttrAccount as String: agentId,
            kSecAttrAccessible as String: kSecAttrAccessibleAfterFirstUnlockThisDeviceOnly,
            kSecValueData as String: Data(token.utf8),
        ]
        SecItemAdd(q as CFDictionary, nil)
    }

    static func get(_ agentId: String) -> String? {
        let q: [String: Any] = [
            kSecClass as String: kSecClassGenericPassword,
            kSecAttrService as String: service,
            kSecAttrAccount as String: agentId,
            kSecReturnData as String: true,
            kSecMatchLimit as String: kSecMatchLimitOne,
        ]
        var out: CFTypeRef?
        guard SecItemCopyMatching(q as CFDictionary, &out) == errSecSuccess, let d = out as? Data else { return nil }
        return String(data: d, encoding: .utf8)
    }

    static func delete(_ agentId: String) {
        let q: [String: Any] = [
            kSecClass as String: kSecClassGenericPassword,
            kSecAttrService as String: service,
            kSecAttrAccount as String: agentId,
        ]
        SecItemDelete(q as CFDictionary)
    }
}

struct APIError: LocalizedError {
    var message: String
    var status: Int?
    var errorDescription: String? { message }
}

/// HTTP client for one Orbit agent (docs/PROTOCOL.md 19.7).
struct AgentClient {
    var host: String
    var port: Int
    var token: String?

    static let session: URLSession = {
        let c = URLSessionConfiguration.ephemeral
        c.timeoutIntervalForRequest = 6
        c.timeoutIntervalForResource = 15
        c.waitsForConnectivity = false
        return URLSession(configuration: c)
    }()

    var base: URL {
        let h = host.contains(":") && !host.hasPrefix("[") ? "[\(host)]" : host
        return URL(string: "http://\(h):\(port)")!
    }

    func ping() async throws -> Ping {
        try await send("GET", "/api/ping", body: Optional<Ping>.none)
    }

    func pair(_ req: PairRequest) async throws -> PairResponse {
        try await send("POST", "/api/pair", body: req)
    }

    func devices() async throws -> DevicesResponse {
        try await send("GET", "/api/devices", body: Optional<Ping>.none)
    }

    func report(_ rep: Report) async throws {
        let _: ActionResponse = try await send("POST", "/api/report", body: rep)
    }

    /// `POST /api/action` runs on this agent itself; `POST /api/devices/{id}/action` reaches its phones,
    /// accessories and Wake-on-LAN targets.
    func action(_ action: String, device: String?) async throws -> ActionResponse {
        let path: String
        if let device, let enc = device.addingPercentEncoding(withAllowedCharacters: .urlPathAllowed.subtracting(CharacterSet(charactersIn: "/"))) {
            path = "/api/devices/\(enc)/action"
        } else {
            path = "/api/action"
        }
        let id = UUID().uuidString.replacingOccurrences(of: "-", with: "").prefix(24)
        return try await send("POST", path, body: ActionRequest(action: action, actionId: String(id)))
    }

    private func send<In: Encodable, Out: Decodable>(_ method: String, _ path: String, body: In?) async throws -> Out {
        // Checked again on every request, not only when pairing: the token goes to a tailnet address or nowhere.
        guard Tailnet.isTailnet(host), let url = URL(string: base.absoluteString + path) else { throw APIError(message: "Bad address") }
        var req = URLRequest(url: url)
        req.httpMethod = method
        req.setValue("application/json", forHTTPHeaderField: "Accept")
        if let token { req.setValue("Bearer \(token)", forHTTPHeaderField: "Authorization") }
        if let body {
            req.setValue("application/json", forHTTPHeaderField: "Content-Type")
            req.httpBody = try JSONEncoder().encode(body)
        }
        let data: Data, resp: URLResponse
        do {
            (data, resp) = try await Self.session.data(for: req)
        } catch {
            throw APIError(message: "Can't reach \(host). Is Tailscale connected on this iPhone and the PC?")
        }
        let status = (resp as? HTTPURLResponse)?.statusCode ?? 0
        guard (200..<300).contains(status) else {
            let msg = (try? JSONDecoder().decode([String: String].self, from: data))?["error"]
            throw APIError(message: Self.explain(status, msg), status: status)
        }
        return try JSONDecoder().decode(Out.self, from: data)
    }

    static func explain(_ status: Int, _ msg: String?) -> String {
        switch status {
        case 401: return msg == "unauthorized" || msg == nil ? "Not paired any more. Pair this PC again." : msg!
        case 403: return msg ?? "Refused. Is this iPhone on the same Tailscale account as the PC?"
        case 429: return "Too many tries. Wait a minute."
        default: return msg ?? "Request failed (\(status))"
        }
    }
}
