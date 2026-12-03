// SPDX-License-Identifier: GPL-3.0-or-later
import Foundation
import SwiftUI
import UIKit

/// App state: paired agents, the merged device list, and the action in flight.
@MainActor
final class Store: ObservableObject {
    @Published private(set) var agents: [PairedAgent] = []
    @Published private(set) var devices: [Device] = []
    @Published private(set) var lastError: String?
    @Published private(set) var refreshing = false
    @Published var toast: String?
    @Published var pendingLink: PairLink?
    @Published var busy: Set<String> = [] // "<deviceId>/<action>"

    /// Which paired agent listed each device (the one asked to run its actions).
    private var via: [String: String] = [:]
    private let defaults = UserDefaults.standard

    /// This iPhone's Orbit id, generated once: "ios-" + 16 hex.
    let phoneId: String

    init() {
        if let id = defaults.string(forKey: "phoneId") {
            phoneId = id
        } else {
            let hex = (0..<8).map { _ in String(format: "%02x", UInt8.random(in: 0...255)) }.joined()
            phoneId = "ios-" + hex
            defaults.set(phoneId, forKey: "phoneId")
        }
        if let d = defaults.data(forKey: "agents"), let a = try? JSONDecoder().decode([PairedAgent].self, from: d) {
            agents = a
        }
        if let d = defaults.data(forKey: "devicesCache"), let c = try? JSONDecoder().decode([Device].self, from: d) {
            devices = c
        }
        UIDevice.current.isBatteryMonitoringEnabled = true
    }

    var phoneName: String { UIDevice.current.name }

    private func save() {
        defaults.set(try? JSONEncoder().encode(agents), forKey: "agents")
    }

    func client(_ a: PairedAgent) -> AgentClient {
        AgentClient(host: a.host, port: a.port, token: TokenStore.get(a.id))
    }

    // MARK: pairing

    /// Manual entry: ask the PC who it is, then show the same confirmation as a scanned link.
    func lookup(host: String, code: String) async throws -> PairLink {
        let h = host.trimmingCharacters(in: .whitespaces)
        guard Tailnet.isTailnet(h) else {
            throw APIError(message: "Use the PC's Tailscale address (100.x.y.z), shown under its pairing code.")
        }
        let ping = try await AgentClient(host: h, port: 17800).ping()
        guard ping.app == "orbit" else { throw APIError(message: "That address isn't running Orbit.") }
        return PairLink(id: ping.id, name: ping.name, host: h, port: 17800, code: code)
    }

    func pair(_ link: PairLink) async throws {
        let req = PairRequest(code: link.code, id: phoneId, name: phoneName, kind: "phone", os: "ios")
        let res = try await AgentClient(host: link.host, port: link.port).pair(req)
        TokenStore.set(res.token, for: res.agentId)
        let a = PairedAgent(id: res.agentId, name: res.agentName, host: link.host, port: link.port)
        agents.removeAll { $0.id == a.id }
        agents.append(a)
        save()
        toast = "Paired with \(a.name)"
        await refresh()
    }

    func unpair(_ a: PairedAgent) {
        TokenStore.delete(a.id)
        agents.removeAll { $0.id == a.id }
        devices.removeAll { via[$0.id] == a.id || $0.id == a.id }
        save()
    }

    // MARK: sync (docs/PROTOCOL.md 8)

    func refresh() async {
        guard !agents.isEmpty, !refreshing else { return }
        refreshing = true
        defer { refreshing = false }
        let rep = currentReport()
        let paired = agents
        var results: [(PairedAgent, Result<[Device], Error>)] = []
        await withTaskGroup(of: (PairedAgent, Result<[Device], Error>).self) { g in
            for a in paired {
                let c = AgentClient(host: a.host, port: a.port, token: TokenStore.get(a.id))
                g.addTask {
                    try? await c.report(rep)
                    do { return (a, .success(try await c.devices().devices)) } catch { return (a, .failure(error)) }
                }
            }
            for await r in g { results.append(r) }
        }
        merge(results)
    }

    private func merge(_ results: [(PairedAgent, Result<[Device], Error>)]) {
        var byId: [String: Device] = [:]
        var order: [String] = []
        var newVia: [String: String] = [:]
        var errors: [String] = []
        // Paired agents in pairing order, so the first PC's view wins ties.
        let ranked = results.sorted { a, b in
            (agents.firstIndex(of: a.0) ?? 0) < (agents.firstIndex(of: b.0) ?? 0)
        }
        for (agent, r) in ranked {
            switch r {
            case .failure(let e):
                errors.append("\(agent.name): \(e.localizedDescription)")
            case .success(let list):
                for d in list where d.id != phoneId && !(d.hidden ?? false) {
                    if let old = byId[d.id] {
                        // An agent describes itself best; otherwise prefer the copy that is online.
                        if d.id == agent.id || (!old.isOnline && d.isOnline) { byId[d.id] = d; newVia[d.id] = agent.id }
                    } else {
                        byId[d.id] = d; order.append(d.id); newVia[d.id] = agent.id
                    }
                }
            }
        }
        if !byId.isEmpty {
            devices = order.compactMap { byId[$0] }
            via = newVia
            defaults.set(try? JSONEncoder().encode(devices), forKey: "devicesCache")
        }
        lastError = errors.isEmpty ? nil : errors.joined(separator: "\n")
    }

    private func currentReport() -> Report {
        let lvl = UIDevice.current.batteryLevel
        let st = UIDevice.current.batteryState
        let battery: Battery? = lvl < 0 ? nil : Battery(level: Int((lvl * 100).rounded()),
                                                       charging: st == .charging,
                                                       plugged: st == .charging || st == .full)
        let version = Bundle.main.object(forInfoDictionaryKey: "CFBundleShortVersionString") as? String ?? "0"
        return Report(id: phoneId, name: phoneName, kind: "phone", os: "ios", version: version, battery: battery,
                      time: ISO8601DateFormatter().string(from: Date()))
    }

    // MARK: actions

    func isPaired(_ d: Device) -> Bool { agents.contains { $0.id == d.id } }

    /// The actions this app offers for a device. PCs the iPhone isn't paired with get only wake (any paired PC
    /// sends the magic packet); everything else is what the device itself lists.
    func actions(for d: Device) -> [String] {
        let list = d.actions ?? []
        if d.isAgent && !isPaired(d) { return list.filter { $0 == "wake" } }
        return Actions.sorted(list.filter { $0 != "cancel" || isPaired(d) })
    }

    func run(_ action: String, on d: Device) async {
        let key = "\(d.id)/\(action)"
        guard !busy.contains(key) else { return }
        busy.insert(key)
        defer { busy.remove(key) }
        let target: PairedAgent?
        let device: String?
        if let self_ = agents.first(where: { $0.id == d.id }) {
            target = self_; device = nil // the PC runs it on itself
        } else {
            target = agents.first { $0.id == via[d.id] } ?? agents.first
            device = d.id
        }
        guard let target else { toast = "Pair a PC first"; return }
        do {
            let r = try await client(target).action(action, device: device)
            toast = r.message ?? "\(Actions.label(action)) sent"
            UINotificationFeedbackGenerator().notificationOccurred(.success)
        } catch {
            toast = error.localizedDescription
            UINotificationFeedbackGenerator().notificationOccurred(.error)
        }
        Task { try? await Task.sleep(nanoseconds: 1_500_000_000); await refresh() }
    }
}
