import AppKit
import Observation
import ServiceManagement

struct Notice: Equatable {
    var message: String
    var isError: Bool
}

/// 窗口和菜单共用的状态。
@MainActor
@Observable
final class Store {
    struct Headline {
        var symbol: String
        var title: String
        var detail: String
    }

    private(set) var status = Status()
    private(set) var isLoaded = false
    private(set) var isBusy = false
    /// 正在进行的步骤，为空时没有在同步。
    private(set) var step = ""
    private(set) var startsAtLogin = SMAppService.mainApp.status == .enabled
    var notice: Notice?

    // 表单内容。定时刷新时不覆盖正在填写的内容。
    var server = ""
    var username = ""
    var password = ""
    var directory = ""
    var name = ""

    let clipboard = ClipboardSync()

    var isUsable: Bool { !isBusy && isLoaded && status.problem.isEmpty }
    var canSync: Bool { isUsable && status.configured }

    var headline: Headline {
        if !step.isEmpty { return Headline(symbol: "arrow.triangle.2.circlepath", title: "正在同步", detail: step) }
        if !isLoaded { return Headline(symbol: "arrow.triangle.2.circlepath", title: "正在读取状态", detail: "") }
        if !status.problem.isEmpty { return Headline(symbol: "exclamationmark.triangle", title: "无法使用鼠须管", detail: status.problem) }
        if !status.configured { return Headline(symbol: "network.slash", title: "未设置服务器", detail: "填写服务器和账号后开始同步。") }
        guard let last = status.last else { return Headline(symbol: "icloud", title: "尚未同步", detail: "") }
        let time = last.date?.formatted(.dateTime.month().day().hour().minute().locale(Locale(identifier: "zh_CN"))) ?? ""
        switch last.result {
        case "done":
            let settings = last.settings ?? 0
            return Headline(symbol: "checkmark.circle", title: "同步完成",
                            detail: "\(time)\n下载 \(last.downloaded) 个词库，上传 \(last.uploaded) 个词库" + (settings > 0 ? "，更新 \(settings) 项设置" : ""))
        case "interrupted":
            return Headline(symbol: "pause.circle", title: "同步已推迟", detail: "\(time)\n一直在打字，下次同步会重新合并")
        default:
            return Headline(symbol: "exclamationmark.triangle", title: "同步失败", detail: "\(time)\n\(last.message)")
        }
    }

    func start() async {
        await refresh(fillsForm: true)
        if status.clipboard { clipboard.start() }
        // 定时任务可能在窗口打开期间完成，需要定时更新结果。
        while true {
            try? await Task.sleep(for: .seconds(30))
            await refresh()
        }
    }

    func refresh(fillsForm: Bool = false) async {
        startsAtLogin = SMAppService.mainApp.status == .enabled
        do {
            let latest = try await Engine.status()
            if fillsForm {
                (server, username, directory, password) = (latest.server, latest.username, latest.directory, "")
            }
            if fillsForm || name == status.name { name = latest.name }
            status = latest
            isLoaded = true
        } catch {
            if !isLoaded { notice = Notice(message: error.localizedDescription, isError: true) }
        }
    }

    func sync() async {
        await perform { try await self.synchronize() }
    }

    func save() async {
        await perform {
            let isFirst = !self.status.configured
            func trimmed(_ text: String) -> String { text.trimmingCharacters(in: .whitespacesAndNewlines) }
            try await Engine.run(["configure"], input: [
                "server": trimmed(self.server), "username": trimmed(self.username),
                "password": self.password, "directory": trimmed(self.directory),
            ])
            if isFirst { try await Engine.run(["schedule", "on"]) }
            await self.refresh(fillsForm: true)
            // 账号或服务器可能已经改变。
            if self.status.clipboard { self.clipboard.start() }
            if isFirst { try await self.synchronize() } else { self.notice = Notice(message: "设置已保存", isError: false) }
        }
    }

    func rename() async {
        await perform {
            try await Engine.run(["rename"], input: ["name": self.name.trimmingCharacters(in: .whitespacesAndNewlines)])
            await self.refresh(fillsForm: false)
            self.name = self.status.name
            self.notice = Notice(message: "本机名称已保存", isError: false)
        }
    }

    func setSchedule(_ isOn: Bool) async {
        await perform { try await Engine.run(["schedule", isOn ? "on" : "off"]) }
    }

    func setSettings(_ isOn: Bool) async {
        await perform { try await Engine.run(["settings", isOn ? "on" : "off"]) }
    }

    func setClipboard(_ isOn: Bool) async {
        await perform {
            // 先停止，再由引擎删除同步状态。
            if !isOn { self.clipboard.stop() }
            try await Engine.run(["clipboard", isOn ? "on" : "off"])
            if isOn { self.clipboard.start() }
        }
    }

    func setStartsAtLogin(_ isOn: Bool) {
        do {
            if isOn { try SMAppService.mainApp.register() } else { try SMAppService.mainApp.unregister() }
        } catch {
            notice = Notice(message: "无法修改登录时打开：\(error.localizedDescription)", isError: true)
        }
        if SMAppService.mainApp.status == .requiresApproval { SMAppService.openSystemSettingsLoginItems() }
        startsAtLogin = SMAppService.mainApp.status == .enabled
    }

    func open(_ path: String) {
        guard FileManager.default.fileExists(atPath: path) else {
            notice = Notice(message: "还没有内容，完成一次同步后才会生成。", isError: false)
            return
        }
        NSWorkspace.shared.open(URL(filePath: path))
    }

    private func synchronize() async throws {
        step = "正在下载其他设备的词库"
        defer { step = "" }
        try await Engine.run(["sync"]) { stage in
            self.step = switch stage {
            case "download": "正在下载其他设备的词库"
            case "wait": "等待打字停顿"
            case "merge": "鼠须管正在合并词库"
            case "upload": "正在上传本机词库"
            case "settings": "正在同步万象设置"
            case "deploy": "鼠须管正在重新部署"
            default: self.step
            }
        }
    }

    /// 执行一项操作，其间禁用按钮，结束后刷新状态。
    private func perform(_ action: () async throws -> Void) async {
        guard !isBusy else { return }
        isBusy = true
        notice = nil
        do {
            try await action()
        } catch {
            notice = Notice(message: error.localizedDescription, isError: true)
        }
        await refresh()
        isBusy = false
    }
}
