import AppKit
import SwiftUI

/// 菜单栏图标和设置窗口。窗口关闭后程序留在菜单栏。
@MainActor
final class AppDelegate: NSObject, NSApplicationDelegate, NSMenuDelegate {
    private let store = Store()
    private var item: NSStatusItem?
    private var window: NSWindow?

    func applicationDidFinishLaunching(_ notification: Notification) {
        // 登录时自动启动不打开窗口。
        let event = NSAppleEventManager.shared().currentAppleEvent
        let isLogin = CommandLine.arguments.contains(LoginItem.argument)
            || event?.paramDescriptor(forKeyword: keyAEPropData)?.enumCodeValue == keyAELaunchedAsLogInItem
        NSApp.mainMenu = mainMenu()
        let item = NSStatusBar.system.statusItem(withLength: NSStatusItem.squareLength)
        item.button?.image = NSImage(systemSymbolName: "arrow.triangle.2.circlepath", accessibilityDescription: "Rime 同步")
        let menu = NSMenu()
        menu.delegate = self
        item.menu = menu
        self.item = item
        do {
            try Engine.install()
        } catch {
            store.notice = Notice(message: "无法安装同步程序：\(error.localizedDescription)", isError: true)
        }
        try? LoginItem.refreshPath()
        Task { await store.start() }
        if !isLogin { showWindow() }
    }

    func applicationShouldHandleReopen(_ sender: NSApplication, hasVisibleWindows: Bool) -> Bool {
        showWindow()
        return false
    }

    func applicationWillTerminate(_ notification: Notification) { store.clipboard.stop() }

    func menuNeedsUpdate(_ menu: NSMenu) {
        menu.removeAllItems()
        let state = menu.addItem(withTitle: store.headline.title, action: nil, keyEquivalent: "")
        state.isEnabled = false
        menu.addItem(.separator())
        let sync = menu.addItem(withTitle: "立即同步", action: store.canSync ? #selector(syncNow) : nil, keyEquivalent: "")
        sync.target = self
        menu.addItem(withTitle: "打开设置", action: #selector(showWindow), keyEquivalent: "").target = self
        menu.addItem(withTitle: "查看日志", action: #selector(showLog), keyEquivalent: "").target = self
        menu.addItem(.separator())
        menu.addItem(withTitle: "退出", action: #selector(NSApplication.terminate), keyEquivalent: "")
    }

    @objc private func syncNow() { Task { await store.sync() } }

    @objc private func showLog() {
        showWindow()
        store.showsLog = true
    }

    @objc private func showWindow() {
        if window == nil {
            let window = NSWindow(contentRect: NSRect(x: 0, y: 0, width: 520, height: 680),
                                  styleMask: [.titled, .closable, .miniaturizable, .resizable], backing: .buffered, defer: false)
            window.title = "Rime 同步"
            window.contentView = NSHostingView(rootView: MainView(store: store))
            window.contentMinSize = NSSize(width: 440, height: 400)
            window.isReleasedWhenClosed = false
            window.center()
            self.window = window
        }
        Task { await store.refresh() }
        NSApp.activate(ignoringOtherApps: true)
        window?.makeKeyAndOrderFront(nil)
    }

    /// 只在菜单栏显示的程序没有菜单，但输入框的复制、粘贴快捷键依赖“编辑”菜单。
    private func mainMenu() -> NSMenu {
        let app = NSMenu()
        app.addItem(withTitle: "退出 Rime 同步", action: #selector(NSApplication.terminate), keyEquivalent: "q")
        let edit = NSMenu(title: "编辑")
        edit.addItem(withTitle: "撤销", action: Selector(("undo:")), keyEquivalent: "z")
        edit.addItem(withTitle: "剪切", action: #selector(NSText.cut), keyEquivalent: "x")
        edit.addItem(withTitle: "拷贝", action: #selector(NSText.copy(_:)), keyEquivalent: "c")
        edit.addItem(withTitle: "粘贴", action: #selector(NSText.paste), keyEquivalent: "v")
        edit.addItem(withTitle: "全选", action: #selector(NSText.selectAll), keyEquivalent: "a")
        let view = NSMenu(title: "窗口")
        view.addItem(withTitle: "关闭", action: #selector(NSWindow.performClose), keyEquivalent: "w")
        let main = NSMenu()
        for menu in [app, edit, view] { main.addItem(withTitle: menu.title, action: nil, keyEquivalent: "").submenu = menu }
        return main
    }
}
