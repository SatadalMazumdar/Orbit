// SPDX-License-Identifier: GPL-3.0-or-later
import SwiftUI

struct DeviceRow: View {
    @EnvironmentObject var store: Store
    let device: Device
    @State private var confirm: String?

    var body: some View {
        let actions = store.actions(for: device)
        VStack(alignment: .leading, spacing: 10) {
            HStack(spacing: 12) {
                Image(systemName: Self.icon(device.kind))
                    .font(.title3)
                    .frame(width: 32)
                    .foregroundStyle(device.isOnline ? .primary : .secondary)
                VStack(alignment: .leading, spacing: 2) {
                    Text(device.name).font(.body.weight(.semibold))
                    Text(meta).font(.caption).foregroundStyle(.secondary)
                }
                Spacer()
                if let b = device.battery, let lvl = b.level {
                    BatteryBadge(level: lvl, charging: b.charging ?? false)
                }
            }
            if !actions.isEmpty {
                ScrollView(.horizontal, showsIndicators: false) {
                    HStack(spacing: 8) {
                        ForEach(actions, id: \.self) { a in
                            ActionChip(action: a, busy: store.busy.contains("\(device.id)/\(a)")) {
                                if Actions.destructive.contains(a) { confirm = a } else {
                                    Task { await store.run(a, on: device) }
                                }
                            }
                        }
                    }
                }
            }
        }
        .padding(.vertical, 4)
        .padding(.leading, device.isAccessory ? 16 : 0)
        .confirmationDialog(confirm.map { "\(Actions.label($0)) \(device.name)?" } ?? "",
                            isPresented: Binding(get: { confirm != nil }, set: { if !$0 { confirm = nil } }),
                            titleVisibility: .visible) {
            if let a = confirm {
                Button(Actions.label(a), role: .destructive) { Task { await store.run(a, on: device) } }
            }
        }
    }

    private var meta: String {
        var parts: [String] = []
        if let n = device.note, !n.isEmpty { parts.append(n) }
        if device.isAccessory {
            parts.append(device.connected == true ? "Connected" : "Not connected")
        } else {
            parts.append(device.isOnline ? "Online" : "Offline")
        }
        if device.isAgent && !store.isPaired(device) && device.id != "" { parts.append("not paired") }
        if let ms = device.network?.latencyMs { parts.append("\(ms) ms") }
        return parts.joined(separator: " · ")
    }

    static func icon(_ kind: String?) -> String {
        switch kind {
        case "pc": return "desktopcomputer"
        case "laptop": return "laptopcomputer"
        case "server": return "server.rack"
        case "phone": return "iphone"
        case "tablet": return "ipad"
        case "watch": return "applewatch"
        case "earbuds": return "earbuds"
        case "headphones": return "headphones"
        case "speaker": return "hifispeaker"
        case "mouse": return "computermouse"
        case "keyboard": return "keyboard"
        case "controller": return "gamecontroller"
        case "tag": return "tag"
        default: return "dot.radiowaves.left.and.right"
        }
    }
}

struct ActionChip: View {
    let action: String
    let busy: Bool
    let tap: () -> Void

    var body: some View {
        Button(action: tap) {
            HStack(spacing: 6) {
                if busy {
                    ProgressView().controlSize(.small)
                } else {
                    Image(systemName: Actions.icons[action] ?? "bolt.fill")
                }
                Text(Actions.label(action))
            }
            .font(.subheadline.weight(.medium))
            .padding(.horizontal, 12).padding(.vertical, 8)
        }
        .buttonStyle(.bordered)
        .buttonBorderShape(.capsule)
        .tint(Actions.destructive.contains(action) ? .red : .primary)
        .disabled(busy)
    }
}

struct BatteryBadge: View {
    let level: Int
    let charging: Bool

    var body: some View {
        HStack(spacing: 4) {
            Image(systemName: charging ? "battery.100.bolt" : Self.symbol(level))
            Text("\(level)%").monospacedDigit()
        }
        .font(.caption.weight(.medium))
        .foregroundStyle(level <= 15 && !charging ? .red : (level <= 30 && !charging ? .orange : .secondary))
    }

    static func symbol(_ l: Int) -> String {
        switch l {
        case ..<13: return "battery.0"
        case ..<38: return "battery.25"
        case ..<63: return "battery.50"
        case ..<88: return "battery.75"
        default: return "battery.100"
        }
    }
}
