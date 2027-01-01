import Foundation
import ServiceManagement

/// 登录后自动启动，只作用于当前用户。
///
/// 程序使用临时签名，`SMAppService.mainApp` 注册时会被系统拒绝，所以改用 launchd 的配置文件。
enum LoginItem {
    /// 启动后只显示菜单栏图标，不打开窗口。
    static let argument = "--background"

    // cmd/rime-sync 的 uninstall 命令会删除同名的文件。
    private static let label = "dev.sor85.rime-sync.app"
    private static let file = FileManager.default.homeDirectoryForCurrentUser
        .appending(components: "Library", "LaunchAgents", "\(label).plist")

    /// 用户可能在系统设置的“登录项与扩展”中停用。
    static var isBlocked: Bool { exists && SMAppService.statusForLegacyPlist(at: file) == .requiresApproval }

    static var isEnabled: Bool { exists && !isBlocked }

    private static var exists: Bool { FileManager.default.fileExists(atPath: file.path) }

    /// 只写入或删除文件，下次登录时生效，不影响正在运行的程序。
    static func set(_ isOn: Bool) throws {
        guard isOn else {
            if exists { try FileManager.default.removeItem(at: file) }
            return
        }
        try FileManager.default.createDirectory(at: file.deletingLastPathComponent(), withIntermediateDirectories: true)
        try content().write(to: file, options: .atomic)
    }

    /// 程序移动后，重新打开一次即可更新启动路径。
    static func refreshPath() throws {
        if exists, try Data(contentsOf: file) != content() { try set(true) }
    }

    private static func content() throws -> Data {
        try PropertyListSerialization.data(fromPropertyList: [
            "Label": label,
            "ProgramArguments": [Bundle.main.executablePath ?? "", argument],
            "RunAtLoad": true,
            "AssociatedBundleIdentifiers": [label],
            "LimitLoadToSessionType": "Aqua",
        ] as [String: Any], format: .xml, options: 0)
    }
}
