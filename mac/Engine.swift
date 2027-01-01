import Foundation

/// 同步引擎返回的错误，内容可以直接显示。
struct EngineError: LocalizedError {
    let message: String
    var errorDescription: String? { message }
}

struct Outcome: Decodable, Equatable {
    var time = ""
    var result = ""
    var message = ""
    var downloaded = 0
    var uploaded = 0
    var settings: Int? = 0

    var date: Date? {
        // Go 输出的小数位数不固定，系统的解析器不接受，所以去掉。
        ISO8601DateFormatter().date(from: time.replacingOccurrences(of: #"\.\d+"#, with: "", options: .regularExpression))
    }
}

struct Status: Decodable, Equatable {
    var device = ""
    var name = ""
    var userDir = ""
    var syncDir = ""
    var problem = ""
    var server = ""
    var username = ""
    var directory = ""
    var configured = false
    var scheduled = false
    var clipboard = false
    /// 是否同步万象设置。
    var settings = false
    var last: Outcome?
}

/// 一条日志，由引擎从文件中读出。
struct LogEntry: Decodable, Equatable {
    var time = ""
    var source = ""
    var problem = false
    var text = ""

    var date: Date? { Outcome(time: time).date }
    var sourceTitle: String { source == "clipboard" ? "剪贴板" : "同步" }
}

/// 引擎输出的一行。
struct EngineLine: Decodable {
    var stage: String?
    var error: String?
    var text: String?
    var problem: String?
}

/// 调用同步引擎。引擎是独立的命令行程序，本程序退出后定时任务仍能运行它。
enum Engine {
    private static let home = FileManager.default.urls(for: .applicationSupportDirectory, in: .userDomainMask)[0].appending(component: "rime-sync")
    private static let program = home.appending(component: "rime-sync")

    /// 把内嵌的引擎复制到固定位置，App 移动或删除后定时任务不受影响。
    static func install() throws {
        guard let source = Bundle.main.url(forAuxiliaryExecutable: "rime-sync") else { throw EngineError(message: "程序不完整，缺少同步引擎") }
        let files = FileManager.default
        try files.createDirectory(at: home, withIntermediateDirectories: true, attributes: [.posixPermissions: 0o700])
        if files.contentsEqual(atPath: source.path, andPath: program.path) { return }
        let temporary = home.appending(component: "rime-sync.new")
        try? files.removeItem(at: temporary)
        try files.copyItem(at: source, to: temporary)
        // 定时任务可能正在运行旧版本，改名替换不影响它。
        guard rename(temporary.path, program.path) == 0 else { throw EngineError(message: String(cString: strerror(errno))) }
    }

    static func status() async throws -> Status {
        try JSONDecoder().decode(Status.self, from: Data(try await run(["status"]).utf8))
    }

    static func log() async throws -> [LogEntry] {
        struct Page: Decodable { let entries: [LogEntry] }
        return try JSONDecoder().decode(Page.self, from: Data(try await run(["log"]).utf8)).entries
    }

    /// 运行一个命令，返回最后一行输出。密码只经过标准输入，不出现在进程参数中。
    @discardableResult
    static func run(_ arguments: [String], input: [String: String]? = nil, onStage: @MainActor (String) -> Void = { _ in }) async throws -> String {
        let process = try EngineProcess(program, arguments)
        if let input { process.write(try JSONEncoder().encode(input)) }
        process.closeInput()
        var last = ""
        for await line in process.lines {
            last = line
            if let stage = decode(line)?.stage { await onStage(stage) }
        }
        guard process.waitForExit() == 0 else { throw EngineError(message: decode(last)?.error ?? "同步程序意外退出") }
        return last
    }

    /// 启动剪贴板同步。剪贴板内容只经过标准输入输出，关闭标准输入后进程退出。
    static func startClipboard() throws -> EngineProcess { try EngineProcess(program, ["clipboard", "run"]) }

    static func decode(_ line: String) -> EngineLine? { try? JSONDecoder().decode(EngineLine.self, from: Data(line.utf8)) }
}

/// 运行中的引擎，逐行读取输出。
final class EngineProcess: @unchecked Sendable {
    let lines: AsyncStream<String>
    private let process = Process()
    private let input = Pipe()

    init(_ program: URL, _ arguments: [String]) throws {
        let output = Pipe()
        process.executableURL = program
        process.arguments = arguments
        process.standardInput = input
        process.standardOutput = output
        process.standardError = FileHandle.nullDevice
        // 引擎提前退出时写入会触发 SIGPIPE，默认会结束本程序。
        _ = fcntl(input.fileHandleForWriting.fileDescriptor, F_SETNOSIGPIPE, 1)
        let (stream, continuation) = AsyncStream.makeStream(of: String.self)
        lines = stream
        try process.run()
        let handle = output.fileHandleForReading
        Thread.detachNewThread {
            var buffer = Data()
            while case let data = handle.availableData, !data.isEmpty {
                buffer.append(data)
                while let end = buffer.firstIndex(of: 0x0A) {
                    continuation.yield(String(decoding: buffer[buffer.startIndex..<end], as: UTF8.self))
                    buffer = Data(buffer[buffer.index(after: end)...])
                }
            }
            continuation.finish()
        }
    }

    func write(_ data: Data) { try? input.fileHandleForWriting.write(contentsOf: data) }

    func closeInput() { try? input.fileHandleForWriting.close() }

    /// 输出已经结束，进程随即退出，等待时间很短。
    func waitForExit() -> Int32 {
        process.waitUntilExit()
        return process.terminationStatus
    }
}
