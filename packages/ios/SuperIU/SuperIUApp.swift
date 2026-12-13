import SwiftUI

@main
struct SuperIUApp: App {
    @Environment(\.scenePhase) private var phase
    @State private var workspace = Workspace()

    var body: some Scene {
        WindowGroup {
            RootView(workspace: workspace)
                .onChange(of: phase, initial: true) { _, phase in
                    if phase == .active { workspace.activate() }
                    if phase == .background { workspace.background() }
                }
                .privacySensitive()
                .blur(radius: phase == .active ? 0 : 20)
        }
    }
}
