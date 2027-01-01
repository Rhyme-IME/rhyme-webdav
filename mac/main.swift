import AppKit

MainActor.assumeIsolated {
    let application = NSApplication.shared
    let delegate = AppDelegate()
    application.delegate = delegate
    // delegate 是弱引用，运行期间要一直持有。
    withExtendedLifetime(delegate) { application.run() }
}
