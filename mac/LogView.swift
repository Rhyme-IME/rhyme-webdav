import AppKit
import SwiftUI
import UniformTypeIdentifiers

/// 最近的同步和剪贴板日志。
struct LogView: View {
    private enum Filter: String, CaseIterable {
        case all = "全部", sync = "同步", clipboard = "剪贴板"
    }

    @Environment(\.dismiss) private var dismiss
    @State private var entries: [LogEntry]
    @State private var filter = Filter.all
    @State private var onlyProblems = false
    @State private var problem = ""
    @State private var isConfirmingClear = false

    init(entries: [LogEntry] = []) { _entries = State(initialValue: entries) }

    private var shown: [LogEntry] {
        entries.filter { (filter == .all || $0.sourceTitle == filter.rawValue) && (!onlyProblems || $0.problem) }
    }

    var body: some View {
        VStack(spacing: 0) {
            HStack(spacing: 12) {
                Picker("来源", selection: $filter) {
                    ForEach(Filter.allCases, id: \.self) { Text($0.rawValue) }
                }
                .pickerStyle(.segmented)
                .labelsHidden()
                .fixedSize()
                Toggle("只看异常", isOn: $onlyProblems)
                Spacer()
                Button("刷新") { Task { await load() } }
            }
            .padding(12)
            Divider()
            if shown.isEmpty {
                Text(problem.isEmpty ? "没有日志" : problem)
                    .foregroundStyle(.secondary)
                    .frame(maxWidth: .infinity, maxHeight: .infinity)
            } else {
                List(Array(shown.enumerated()), id: \.offset) { _, entry in
                    VStack(alignment: .leading, spacing: 2) {
                        Text(entry.text)
                            .foregroundStyle(entry.problem ? AnyShapeStyle(.red) : AnyShapeStyle(.primary))
                            .textSelection(.enabled)
                        Text("\(Self.time(entry))  \(entry.sourceTitle)").font(.caption).foregroundStyle(.secondary)
                    }
                    .padding(.vertical, 2)
                }
            }
            Divider()
            HStack {
                Text("不包含密码、词库和剪贴板内容").font(.caption).foregroundStyle(.secondary)
                Spacer()
                Button("清空") { isConfirmingClear = true }.disabled(entries.isEmpty)
                Button("导出") { export() }.disabled(shown.isEmpty)
                Button("关闭") { dismiss() }.keyboardShortcut(.cancelAction)
            }
            .padding(12)
        }
        .font(.system(size: 13))
        .frame(width: 500, height: 520)
        .task { await load() }
        .confirmationDialog("清空全部日志", isPresented: $isConfirmingClear) {
            Button("清空", role: .destructive) { Task { await clear() } }
            Button("取消", role: .cancel) {}
        }
    }

    private func load() async {
        do {
            entries = try await Engine.log()
            problem = ""
        } catch {
            problem = error.localizedDescription
        }
    }

    private func clear() async {
        do {
            try await Engine.run(["log", "clear"])
        } catch {
            problem = error.localizedDescription
        }
        await load()
    }

    /// 导出当前筛选出的内容，顺序与界面相同。
    private func export() {
        let panel = NSSavePanel()
        panel.allowedContentTypes = [.plainText]
        panel.nameFieldStringValue = "rime-sync-log.txt"
        guard panel.runModal() == .OK, let url = panel.url else { return }
        let header = "RimeSync \(Bundle.main.infoDictionary?["CFBundleShortVersionString"] ?? "")，macOS \(ProcessInfo.processInfo.operatingSystemVersionString)"
        let lines = shown.map { "\(Self.time($0))  \($0.sourceTitle)\($0.problem ? "  异常" : "")  \($0.text)" }
        do {
            try ([header] + lines).joined(separator: "\n").write(to: url, atomically: true, encoding: .utf8)
        } catch {
            NSAlert(error: error).runModal()
        }
    }

    private static let formatter = {
        let formatter = DateFormatter()
        formatter.locale = Locale(identifier: "en_US_POSIX")
        formatter.dateFormat = "MM-dd HH:mm:ss"
        return formatter
    }()

    private static func time(_ entry: LogEntry) -> String { entry.date.map(formatter.string) ?? entry.time }
}
