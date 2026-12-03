// SPDX-License-Identifier: GPL-3.0-or-later
import SwiftUI

@main
struct OrbitApp: App {
    @StateObject private var store = Store()
    @Environment(\.scenePhase) private var phase

    var body: some Scene {
        WindowGroup {
            HomeView()
                .environmentObject(store)
                // The iPhone Camera scans the PC's QR code and opens orbit://pair here. Never pairs silently:
                // the confirmation sheet shows the PC's name and address first (docs/PROTOCOL.md 19.2).
                .onOpenURL { url in
                    if let link = PairLink(url: url) {
                        store.pendingLink = link
                    } else if url.scheme == "orbit" {
                        store.toast = "That pairing code isn't valid. Show a new code on the PC."
                    }
                }
                .task(id: phase) {
                    // Foreground refresh every 10 s (docs/PROTOCOL.md 8); iOS suspends the app in the background.
                    guard phase == .active else { return }
                    while !Task.isCancelled {
                        await store.refresh()
                        try? await Task.sleep(nanoseconds: 10_000_000_000)
                    }
                }
        }
    }
}
