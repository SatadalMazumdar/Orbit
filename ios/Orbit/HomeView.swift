// SPDX-License-Identifier: GPL-3.0-or-later
import SwiftUI

struct HomeView: View {
    @EnvironmentObject var store: Store
    @State private var showPair = false
    @State private var showSettings = false

    var body: some View {
        NavigationStack {
            Group {
                if store.agents.isEmpty {
                    WelcomeView(showPair: $showPair)
                } else {
                    deviceList
                }
            }
            .navigationTitle("Orbit")
            .toolbar {
                ToolbarItem(placement: .topBarTrailing) {
                    Button { showPair = true } label: { Image(systemName: "plus") }
                        .accessibilityLabel("Pair a PC")
                }
                ToolbarItem(placement: .topBarLeading) {
                    Button { showSettings = true } label: { Image(systemName: "gearshape") }
                        .accessibilityLabel("Settings")
                }
            }
            .sheet(isPresented: $showPair) { PairView() }
            .sheet(isPresented: $showSettings) { SettingsView() }
            .sheet(item: Binding(get: { store.pendingLink.map(LinkBox.init) },
                                 set: { if $0 == nil { store.pendingLink = nil } })) { box in
                ConfirmPairView(link: box.link)
            }
            .overlay(alignment: .bottom) { ToastView() }
        }
    }

    private var deviceList: some View {
        List {
            if let err = store.lastError {
                Section {
                    Label(err, systemImage: "exclamationmark.triangle")
                        .font(.footnote)
                        .foregroundStyle(.orange)
                }
            }
            let top = store.devices.filter { !$0.isAccessory }
            ForEach(top) { d in
                Section {
                    DeviceRow(device: d)
                    ForEach(store.devices.filter { $0.parentId == d.id }) { acc in
                        DeviceRow(device: acc)
                    }
                }
            }
            let orphans = store.devices.filter { $0.isAccessory && !top.map(\.id).contains($0.parentId ?? "") }
            if !orphans.isEmpty {
                Section("Accessories") {
                    ForEach(orphans) { DeviceRow(device: $0) }
                }
            }
            if store.devices.isEmpty {
                Text(store.refreshing ? "Loading…" : "No devices yet. Pull to refresh.")
                    .foregroundStyle(.secondary)
            }
        }
        .listStyle(.insetGrouped)
        .refreshable { await store.refresh() }
    }
}

private struct LinkBox: Identifiable {
    var link: PairLink
    var id: String { link.id + link.code }
}

struct WelcomeView: View {
    @Binding var showPair: Bool

    var body: some View {
        VStack(spacing: 20) {
            Image(systemName: "circle.circle")
                .font(.system(size: 64, weight: .light))
                .foregroundStyle(.secondary)
            Text("Control your PCs and Macs")
                .font(.title2.weight(.semibold))
            Text("Install Orbit on a Windows PC or Mac, connect this iPhone to the same Tailscale account, then open **Pair a device** on the PC and scan its QR code with the Camera.")
                .multilineTextAlignment(.center)
                .foregroundStyle(.secondary)
            Button { showPair = true } label: {
                Text("Pair a PC").frame(maxWidth: .infinity)
            }
            .buttonStyle(.borderedProminent)
            .controlSize(.large)
        }
        .padding(32)
    }
}

struct ToastView: View {
    @EnvironmentObject var store: Store

    var body: some View {
        if let t = store.toast {
            Text(t)
                .font(.subheadline.weight(.medium))
                .padding(.horizontal, 16).padding(.vertical, 10)
                .background(.thinMaterial, in: Capsule())
                .padding(.bottom, 24)
                .transition(.move(edge: .bottom).combined(with: .opacity))
                .task(id: t) {
                    try? await Task.sleep(nanoseconds: 2_500_000_000)
                    withAnimation { store.toast = nil }
                }
        }
    }
}
