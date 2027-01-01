import AppKit
import Observation

/// 监听本机剪贴板，交给同步引擎上传，并写入其他设备的新内容。
@MainActor
@Observable
final class ClipboardSync {
    /// 无法同步的原因，正常时为空。
    private(set) var problem = ""

    @ObservationIgnored private var engine: EngineProcess?
    @ObservationIgnored private var task: Task<Void, Never>?
    @ObservationIgnored private var timer: Timer?
    /// 已经处理过的剪贴板序号，包括本程序写入的。
    @ObservationIgnored private var seen = 0
    @ObservationIgnored private var isReading = false

    private nonisolated static let maxLength = 256 << 10
    /// 密码管理器等程序用这些类型要求不记录内容，见 nspasteboard.org。
    private nonisolated static let hidden = ["org.nspasteboard.ConcealedType", "org.nspasteboard.TransientType"].map { NSPasteboard.PasteboardType($0) }

    private struct Copied: Encodable { let text: String; let initial: Bool }
    private struct Event: Encodable { let event: String }

    func start() {
        stop()
        task = Task { [weak self] in
            while !Task.isCancelled {
                await self?.run()
                if Task.isCancelled { return }
                try? await Task.sleep(for: .seconds(30))
            }
        }
        // 系统没有剪贴板变化的通知，只能定时比较序号，这不会读取内容。
        timer = Timer.scheduledTimer(withTimeInterval: 0.5, repeats: true) { [weak self] _ in
            MainActor.assumeIsolated { self?.check() }
        }
    }

    func stop() {
        task?.cancel()
        task = nil
        timer?.invalidate()
        timer = nil
        // 关闭标准输入后引擎会自行退出。本程序异常结束时也是如此。
        engine?.closeInput()
        engine = nil
        problem = ""
    }

    private func run() async {
        do {
            let engine = try Engine.startClipboard()
            self.engine = engine
            seen = NSPasteboard.general.changeCount
            await send(to: engine, initial: true)
            for await line in engine.lines {
                if Task.isCancelled { return }
                let message = Engine.decode(line)
                if let text = message?.text {
                    write(text)
                } else if let latest = message?.problem ?? message?.error {
                    problem = latest
                }
            }
            if Task.isCancelled { return }
            self.engine = nil
            if problem.isEmpty { problem = "同步程序意外退出" }
        } catch {
            if !Task.isCancelled { problem = error.localizedDescription }
        }
    }

    private func check() {
        guard let engine, !isReading, NSPasteboard.general.changeCount != seen else { return }
        seen = NSPasteboard.general.changeCount
        Task { await send(to: engine, initial: false) }
    }

    private func send(to engine: EngineProcess, initial: Bool) async {
        isReading = true
        // 系统可能询问是否允许读取，其间会阻塞，不能放在主线程。
        let (text, reason) = await Task.detached { Self.read() }.value
        isReading = false
        guard engine === self.engine else { return }
        if !reason.isEmpty, !initial { send(Event(event: reason), to: engine) }
        if !text.isEmpty || initial { send(Copied(text: text, initial: initial), to: engine) }
    }

    private func send(_ value: some Encodable, to engine: EngineProcess) {
        guard var data = try? JSONEncoder().encode(value) else { return }
        data.append(0x0A)
        engine.write(data)
    }

    private nonisolated static func read() -> (text: String, reason: String) {
        let pasteboard = NSPasteboard.general
        let types = pasteboard.types ?? []
        if types.contains(where: hidden.contains) { return ("", "电脑 → 服务器：内容标记为保密，没有上传") }
        guard types.contains(.string) else { return ("", "电脑 → 服务器：复制的内容不是文字，没有上传") }
        guard let text = pasteboard.string(forType: .string) else { return ("", "电脑 → 服务器：系统没有允许读取剪贴板") }
        return text.utf8.count > maxLength ? ("", "电脑 → 服务器：内容过长，没有上传") : (text, "")
    }

    private func write(_ text: String) {
        let pasteboard = NSPasteboard.general
        pasteboard.clearContents()
        let isWritten = pasteboard.setString(text, forType: .string)
        seen = pasteboard.changeCount
        if let engine { send(Event(event: isWritten ? "服务器 → 电脑：已写入剪贴板" : "服务器 → 电脑：没有写入剪贴板"), to: engine) }
    }
}
