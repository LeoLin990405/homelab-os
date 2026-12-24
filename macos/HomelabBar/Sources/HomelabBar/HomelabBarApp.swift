import AppKit
import SwiftUI

@main
struct HomelabBarApp: App {
    @StateObject private var store = HomelabStore()

    var body: some Scene {
        MenuBarExtra {
            MenuPopoverView(store: store)
        } label: {
            HStack(spacing: 4) {
                Image(systemName: menuSymbolName)
                    .symbolRenderingMode(.palette)
                    .foregroundStyle(symbolPrimaryColor, .primary)
                Text(store.menuBarTitle)
                    .font(.caption.monospacedDigit())
            }
        }
        .menuBarExtraStyle(.window)
    }

    private var menuSymbolName: String {
        switch store.healthLevel {
        case .critical: return "exclamationmark.triangle.fill"
        case .warning: return "server.rack"
        case .healthy, .loading: return "server.rack"
        }
    }

    private var symbolPrimaryColor: Color {
        switch store.healthLevel {
        case .critical: return .red
        case .warning: return .orange
        case .healthy: return .green
        case .loading: return .secondary
        }
    }
}
