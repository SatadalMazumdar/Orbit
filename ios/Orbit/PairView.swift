// SPDX-License-Identifier: GPL-3.0-or-later
import SwiftUI

/// Manual pairing: the PC's Tailscale address and the code from its *Pair a device* screen.
struct PairView: View {
    @EnvironmentObject var store: Store
    @Environment(\.dismiss) private var dismiss
    @State private var host = ""
    @State private var code = ""
    @State private var working = false
    @State private var error: String?

    var body: some View {
        NavigationStack {
            Form {
                Section {
                    Text("Easiest: on the PC open **Pair a device** and scan the QR code with this iPhone's Camera app. Or type what the PC shows:")
                        .font(.callout)
                        .foregroundStyle(.secondary)
                }
                Section("PC") {
                    TextField("Tailscale address (100.x.y.z)", text: $host)
                        .keyboardType(.numbersAndPunctuation)
                        .textInputAutocapitalization(.never)
                        .autocorrectionDisabled()
                    TextField("Pairing code (ABCD-EFGH)", text: $code)
                        .textInputAutocapitalization(.characters)
                        .autocorrectionDisabled()
                }
                if let error {
                    Section { Text(error).foregroundStyle(.red).font(.callout) }
                }
                Section {
                    Button {
                        Task { await lookup() }
                    } label: {
                        HStack {
                            Text("Continue")
                            if working { Spacer(); ProgressView() }
                        }
                    }
                    .disabled(working || host.isEmpty || code.isEmpty)
                }
            }
            .navigationTitle("Pair a PC")
            .navigationBarTitleDisplayMode(.inline)
            .toolbar {
                ToolbarItem(placement: .cancellationAction) { Button("Cancel") { dismiss() } }
            }
        }
    }

    private func lookup() async {
        working = true
        defer { working = false }
        error = nil
        do {
            let link = try await store.lookup(host: host, code: code)
            dismiss()
            // Let this sheet finish closing before the confirmation sheet opens.
            try? await Task.sleep(nanoseconds: 600_000_000)
            store.pendingLink = link
        } catch {
            self.error = error.localizedDescription
        }
    }
}

/// "Pair with Desk PC (100.x.y.z)?" — shown for every pairing, scanned or typed.
struct ConfirmPairView: View {
    @EnvironmentObject var store: Store
    @Environment(\.dismiss) private var dismiss
    let link: PairLink
    @State private var working = false
    @State private var error: String?

    var body: some View {
        VStack(spacing: 18) {
            Image(systemName: "desktopcomputer").font(.system(size: 44)).padding(.top, 28)
            Text("Pair with \(link.name)?").font(.title2.weight(.semibold)).multilineTextAlignment(.center)
            Text(link.host).font(.body.monospaced()).foregroundStyle(.secondary)
            if store.agents.contains(where: { $0.id == link.id }) {
                Text("This iPhone is already paired with \(link.name). Pairing again replaces the old pairing.")
                    .font(.callout).foregroundStyle(.orange).multilineTextAlignment(.center)
            }
            if let error { Text(error).font(.callout).foregroundStyle(.red).multilineTextAlignment(.center) }
            Spacer()
            Button {
                Task {
                    working = true
                    defer { working = false }
                    do { try await store.pair(link); dismiss() } catch { self.error = error.localizedDescription }
                }
            } label: {
                HStack {
                    if working { ProgressView() }
                    Text("Pair")
                }
                .frame(maxWidth: .infinity)
            }
            .buttonStyle(.borderedProminent).controlSize(.large).disabled(working)
            Button("Cancel", role: .cancel) { dismiss() }
        }
        .padding(24)
        .presentationDetents([.medium])
    }
}

struct SettingsView: View {
    /// What the experimental iPhone app can't do (README "iPhone (experimental)" lists the same).
    static let iPhoneLimits = [
        "Runs only while open: no background status, no widgets",
        "No notification sync, clipboard, links or file sharing",
        "No calls or SMS from your PCs",
        "No screen view or remote control",
        "No left-behind alerts or location sharing",
        "No Orbit Notes, agent questions or agent calls",
        "Not in the App Store: sideload it or build it with Xcode",
    ]

    @EnvironmentObject var store: Store
    @Environment(\.dismiss) private var dismiss

    var body: some View {
        NavigationStack {
            List {
                Section("Paired PCs") {
                    if store.agents.isEmpty { Text("None yet").foregroundStyle(.secondary) }
                    ForEach(store.agents) { a in
                        VStack(alignment: .leading) {
                            Text(a.name)
                            Text(a.host).font(.caption.monospaced()).foregroundStyle(.secondary)
                        }
                        .swipeActions {
                            Button("Remove", role: .destructive) { store.unpair(a) }
                        }
                    }
                }
                Section("This iPhone") {
                    LabeledContent("Name", value: store.phoneName)
                    LabeledContent("Orbit id", value: store.phoneId)
                    LabeledContent("Version", value: Bundle.main.object(forInfoDictionaryKey: "CFBundleShortVersionString") as? String ?? "")
                }
                Section {
                    HStack {
                        Text("Orbit for iPhone")
                        Spacer()
                        Text("Experimental")
                            .font(.caption.weight(.semibold))
                            .padding(.horizontal, 8).padding(.vertical, 3)
                            .background(Capsule().fill(Color.orange.opacity(0.18)))
                            .foregroundStyle(.orange)
                            .accessibilityLabel("Experimental app")
                    }
                    Text("It shows your devices with battery and online state, and runs lock, sleep, media, power, wake and ring while it is open.")
                        .font(.footnote).foregroundStyle(.secondary)
                    VStack(alignment: .leading, spacing: 4) {
                        Text("Not available on iPhone").font(.footnote.weight(.semibold))
                        ForEach(SettingsView.iPhoneLimits, id: \.self) { l in
                            Label(l, systemImage: "minus.circle").font(.footnote).foregroundStyle(.secondary)
                        }
                    }
                } header: {
                    Text("About")
                }
            }
            .navigationTitle("Settings")
            .navigationBarTitleDisplayMode(.inline)
            .toolbar { ToolbarItem(placement: .confirmationAction) { Button("Done") { dismiss() } } }
        }
    }
}
