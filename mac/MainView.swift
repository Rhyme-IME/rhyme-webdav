import SwiftUI

struct MainView: View {
    @Bindable var store: Store

    var body: some View {
        Form {
            Section {
                HStack(spacing: 14) {
                    Group {
                        if store.isBusy { ProgressView().controlSize(.small) } else { Image(systemName: store.headline.symbol).font(.system(size: 24)) }
                    }
                    .frame(width: 32, height: 32)
                    VStack(alignment: .leading, spacing: 3) {
                        Text(store.headline.title).font(.headline)
                        if !store.headline.detail.isEmpty {
                            Text(store.headline.detail).font(.callout).foregroundStyle(.secondary).textSelection(.enabled)
                        }
                    }
                    Spacer()
                    Button("立即同步") { Task { await store.sync() } }
                        .buttonStyle(.borderedProminent)
                        .disabled(!store.canSync)
                }
                if let notice = store.notice {
                    Label(notice.message, systemImage: notice.isError ? "exclamationmark.triangle" : "checkmark.circle")
                        .foregroundStyle(notice.isError ? AnyShapeStyle(.red) : AnyShapeStyle(.secondary))
                        .textSelection(.enabled)
                }
            }

            Section {
                toggle("自动同步", "每小时一次，退出程序后仍会运行", isOn: store.status.scheduled) { await store.setSchedule($0) }
                    // 鼠须管不可用时仍允许关闭定时任务。
                    .disabled(store.isBusy || !(store.canSync || store.status.scheduled))
                toggle("同步万象设置", "与其他设备共用模糊音、上下文调频等设置，随词库一起同步，更新后自动重新部署", isOn: store.status.settings) { await store.setSettings($0) }
                    .disabled(store.isBusy || !store.status.configured)
                toggle("同步剪贴板", clipboardDetail, isOn: store.status.clipboard) { await store.setClipboard($0) }
                    .disabled(store.isBusy || !store.status.configured)
                toggle("登录时打开", "登录后在菜单栏显示图标，不打开窗口", isOn: store.startsAtLogin) { store.setStartsAtLogin($0) }
            }

            Section {
                TextField("地址", text: $store.server, prompt: Text("http://192.168.1.10:5005"))
                TextField("用户名", text: $store.username)
                SecureField("密码", text: $store.password, prompt: Text(store.status.configured ? "已保存，留空不修改" : ""))
                TextField("同步目录", text: $store.directory)
                HStack {
                    Spacer()
                    Button("测试并保存") { Task { await store.save() } }.disabled(!store.isUsable)
                }
            } header: {
                Text("服务器")
            } footer: {
                Text("同步目录需要与其他设备相同。").foregroundStyle(.secondary)
            }

            Section {
                HStack {
                    TextField("本机名称", text: $store.name, prompt: Text(store.status.device))
                    Button("保存名称") { Task { await store.rename() } }.disabled(!store.canSync)
                }
                LabeledContent("同步文件夹") {
                    Text(store.status.syncDir).textSelection(.enabled).lineLimit(1).truncationMode(.middle)
                }
                HStack {
                    Spacer()
                    Button("打开文件夹") { store.open(store.status.syncDir) }
                    Button("打开日志") { store.open(store.status.log) }
                    Button("剪贴板记录") { store.open(store.status.clipboardLog) }
                }
            } header: {
                Text("本机信息")
            } footer: {
                Text("本机名称显示在服务器的网页中，不影响同步。留空时使用设备 ID。").foregroundStyle(.secondary)
            }
        }
        .formStyle(.grouped)
        .font(.system(size: 13))
        .environment(\.locale, Locale(identifier: "zh_CN"))
    }

    private var clipboardDetail: String {
        store.status.clipboard && !store.clipboard.problem.isEmpty
            ? "无法同步：\(store.clipboard.problem)"
            : "与其他设备共用最新复制的一条文字，以明文保存在服务器上，复制的密码也可能被上传。退出程序后停止"
    }

    /// 开关显示实际状态，操作失败时自动还原。
    private func toggle(_ title: String, _ detail: String, isOn: Bool, action: @escaping (Bool) async -> Void) -> some View {
        Toggle(isOn: Binding { isOn } set: { value in Task { await action(value) } }) {
            Text(title)
            Text(detail)
        }
        .toggleStyle(.switch)
    }
}
