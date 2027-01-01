using System;
using System.ComponentModel;
using System.Diagnostics;
using System.Globalization;
using System.IO;
using System.Threading.Tasks;
using System.Windows;
using System.Windows.Threading;
using Wpf.Ui.Controls;

namespace RimeSync;

public partial class MainWindow
{
    private readonly DispatcherTimer timer = new() { Interval = TimeSpan.FromSeconds(30) };
    private Status status = new();
    private bool isBusy;

    private readonly ClipboardSync clipboard;

    public MainWindow(ClipboardSync clipboard)
    {
        this.clipboard = clipboard;
        InitializeComponent();
        clipboard.Changed += ShowClipboard;
        Loaded += async (_, _) => await RunAsync(() => RefreshAsync(true));
        // 计划任务可能在窗口打开期间完成，需要定时更新结果。隐藏时不更新，重新显示时立即更新。
        timer.Tick += async (_, _) => await PollAsync();
        IsVisibleChanged += async (_, _) =>
        {
            timer.IsEnabled = IsVisible;
            if (!IsVisible) return;
            AutostartSwitch.IsChecked = Autostart.IsEnabled;
            if (IsLoaded) await PollAsync();
        };
    }

    /// <summary>为 false 时，关闭窗口只会隐藏到通知区域。</summary>
    public bool IsExiting { get; set; }

    protected override void OnClosing(CancelEventArgs e)
    {
        base.OnClosing(e);
        if (IsExiting) return;
        e.Cancel = true;
        Hide();
    }

    private async Task PollAsync()
    {
        if (isBusy) return;
        try
        {
            var latest = await Engine.StatusAsync();
            // 读取期间可能已经开始同步，这时不能覆盖进度。
            if (!isBusy) Show(latest);
        }
        catch (Exception)
        {
            // 定时更新失败时保留现有内容，下次再试。
        }
    }

    public void Reveal()
    {
        Show();
        if (WindowState == WindowState.Minimized) WindowState = WindowState.Normal;
        Activate();
    }

    /// <param name="fillForm">是否用已保存的设置覆盖表单。同步后不能覆盖正在填写的内容。</param>
    private async Task RefreshAsync(bool fillForm)
    {
        var latest = await Engine.StatusAsync();
        if (fillForm)
        {
            ServerBox.Text = latest.Server;
            UsernameBox.Text = latest.Username;
            DirectoryBox.Text = latest.Directory;
            PasswordInput.Password = "";
        }
        Show(latest);
    }

    private void Show(Status latest)
    {
        // 定时更新时不覆盖正在填写的名称。
        if (DeviceBox.Text == status.DisplayName) DeviceBox.Text = latest.DisplayName;
        status = latest;
        PasswordInput.PlaceholderText = status.Configured ? "已保存，留空不修改" : "";
        DeviceId.Text = $"显示在服务器的网页中，不影响同步。留空时使用设备 ID：{status.Device}";
        FolderBox.Text = status.SyncDir;
        ScheduleSwitch.IsChecked = status.Scheduled;
        SettingsSwitch.IsChecked = status.Settings;
        ClipboardSwitch.IsChecked = status.Clipboard;
        ShowClipboard();
        ShowState();
        UpdateButtons();
    }

    private void ShowClipboard()
    {
        ClipboardDetail.Text = status.Clipboard && clipboard.Problem != ""
            ? "无法同步：" + clipboard.Problem
            : "与手机共用最新复制的一条文字，以明文保存在服务器上，复制的密码也可能被上传。退出程序后停止";
    }

    private void ShowState()
    {
        if (status.Problem != "")
        {
            SetState(SymbolRegular.ErrorCircle24, "无法使用小狼毫", status.Problem);
            return;
        }
        if (!status.Configured)
        {
            SetState(SymbolRegular.PlugDisconnected24, "未设置服务器", "填写服务器和账号后开始同步。");
            return;
        }
        if (status.Last is not { } last)
        {
            SetState(SymbolRegular.CloudSync24, "尚未同步", "");
            return;
        }
        var time = DateTimeOffset.Parse(last.Time, CultureInfo.InvariantCulture).LocalDateTime.ToString("M 月 d 日 HH:mm");
        switch (last.Result)
        {
            case "done":
                SetState(SymbolRegular.CheckmarkCircle24, "同步完成", $"{time}\n下载 {last.Downloaded} 个词库，上传 {last.Uploaded} 个词库" + (last.Settings > 0 ? $"，更新 {last.Settings} 项设置" : ""));
                break;
            case "interrupted":
                SetState(SymbolRegular.PauseCircle24, "同步已中断", $"{time}\n检测到打字，下次同步会重新合并");
                break;
            default:
                SetState(SymbolRegular.ErrorCircle24, "同步失败", $"{time}\n{last.Message}");
                break;
        }
    }

    private void SetState(SymbolRegular icon, string title, string detail)
    {
        StateIcon.Symbol = icon;
        StateTitle.Text = title;
        StateDetail.Text = detail;
        StateDetail.Visibility = detail == "" ? Visibility.Collapsed : Visibility.Visible;
    }

    private async void OnSync(object sender, RoutedEventArgs e) => await RunAsync(SyncAsync);

    private async Task SyncAsync()
    {
        try
        {
            await Engine.SyncAsync(stage => SetState(StateIcon.Symbol, "正在同步", stage switch
            {
                "download" => "正在下载其他设备的词库",
                "wait" => "等待打字停顿",
                "merge" => "小狼毫正在合并词库",
                "upload" => "正在上传本机词库",
                "settings" => "正在同步万象设置",
                "deploy" => "小狼毫正在重新部署",
                _ => "",
            }));
        }
        finally
        {
            await RefreshAsync(false);
        }
    }

    private async void OnSave(object sender, RoutedEventArgs e) => await RunAsync(async () =>
    {
        var isFirst = !status.Configured;
        SetState(StateIcon.Symbol, "正在测试连接", "");
        try
        {
            await Engine.ConfigureAsync(ServerBox.Text.Trim(), UsernameBox.Text.Trim(), PasswordInput.Password, DirectoryBox.Text.Trim());
            if (isFirst) await Engine.ScheduleAsync(true);
        }
        catch
        {
            ShowState();
            throw;
        }
        await RefreshAsync(true);
        // 账号或服务器可能已经改变。
        if (status.Clipboard) clipboard.Start();
        if (isFirst) await SyncAsync();
        else ShowNotice(InfoBarSeverity.Success, "设置已保存", "");
    });

    private async void OnRename(object sender, RoutedEventArgs e) => await RunAsync(async () =>
    {
        var name = DeviceBox.Text.Trim();
        await Engine.RenameAsync(name == status.Device ? "" : name);
        var latest = await Engine.StatusAsync();
        DeviceBox.Text = latest.DisplayName;
        Show(latest);
        ShowNotice(InfoBarSeverity.Success, "本机名称已保存", "");
    });

    // 读屏软件拨动开关时没有 Click 事件，所以监听状态变化，并忽略由程序自己更新的情况。
    private async void OnSchedule(object sender, RoutedEventArgs e)
    {
        var isOn = ScheduleSwitch.IsChecked == true;
        if (isOn == status.Scheduled) return;
        await RunAsync(async () =>
        {
            try
            {
                await Engine.ScheduleAsync(isOn);
            }
            finally
            {
                await RefreshAsync(false);
            }
        });
    }

    private async void OnSettings(object sender, RoutedEventArgs e)
    {
        var isOn = SettingsSwitch.IsChecked == true;
        if (isOn == status.Settings) return;
        await RunAsync(async () =>
        {
            try
            {
                await Engine.SetSettingsAsync(isOn);
            }
            finally
            {
                await RefreshAsync(false);
            }
        });
    }

    private async void OnClipboard(object sender, RoutedEventArgs e)
    {
        var isOn = ClipboardSwitch.IsChecked == true;
        if (isOn == status.Clipboard) return;
        await RunAsync(async () =>
        {
            try
            {
                // 先停止，再由引擎删除同步状态。
                if (!isOn) clipboard.Stop();
                await Engine.SetClipboardAsync(isOn);
                if (isOn) clipboard.Start();
            }
            finally
            {
                await RefreshAsync(false);
            }
        });
    }

    private void OnAutostart(object sender, RoutedEventArgs e)
    {
        var isOn = AutostartSwitch.IsChecked == true;
        if (isOn == Autostart.IsEnabled) return;
        try
        {
            Autostart.IsEnabled = isOn;
        }
        catch (Exception error)
        {
            ShowNotice(InfoBarSeverity.Error, "无法修改开机自启", error.Message);
        }
        AutostartSwitch.IsChecked = Autostart.IsEnabled;
    }

    private void OnOpenFolder(object sender, RoutedEventArgs e) => Open(status.SyncDir);

    private void OnOpenLog(object sender, RoutedEventArgs e) => Open(status.Log);

    private void OnOpenClipboardLog(object sender, RoutedEventArgs e) => Open(status.ClipboardLog);

    private void Open(string path)
    {
        if (!File.Exists(path) && !Directory.Exists(path))
        {
            ShowNotice(InfoBarSeverity.Informational, "还没有内容", "完成一次同步后才会生成。");
            return;
        }
        try
        {
            Process.Start(new ProcessStartInfo(path) { UseShellExecute = true });
        }
        catch (Exception error)
        {
            ShowNotice(InfoBarSeverity.Error, "无法打开", error.Message);
        }
    }

    /// <summary>执行一项操作，其间禁用按钮，并显示错误。</summary>
    private async Task RunAsync(Func<Task> action)
    {
        if (isBusy) return;
        Notice.IsOpen = false;
        SetBusy(true);
        try
        {
            await action();
        }
        catch (Exception error)
        {
            ShowNotice(InfoBarSeverity.Error, "操作失败", error.Message);
        }
        finally
        {
            SetBusy(false);
        }
    }

    private void SetBusy(bool busy)
    {
        isBusy = busy;
        Ring.Visibility = busy ? Visibility.Visible : Visibility.Collapsed;
        StateIcon.Visibility = busy ? Visibility.Collapsed : Visibility.Visible;
        UpdateButtons();
    }

    private void UpdateButtons()
    {
        var isUsable = !isBusy && status.Problem == "";
        SaveButton.IsEnabled = isUsable;
        SyncButton.IsEnabled = isUsable && status.Configured;
        RenameButton.IsEnabled = isUsable && status.Configured;
        SettingsSwitch.IsEnabled = !isBusy && status.Configured;
        ClipboardSwitch.IsEnabled = !isBusy && status.Configured;
        // 小狼毫不可用时仍允许关闭计划任务。
        ScheduleSwitch.IsEnabled = !isBusy && (status.Configured && status.Problem == "" || status.Scheduled);
    }

    private void ShowNotice(InfoBarSeverity severity, string title, string message)
    {
        Notice.Severity = severity;
        Notice.Title = title;
        Notice.Message = message;
        Notice.IsOpen = true;
    }
}
