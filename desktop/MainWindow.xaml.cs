using System;
using System.Diagnostics;
using System.Globalization;
using System.IO;
using System.Threading.Tasks;
using System.Windows;
using System.Windows.Threading;
using Wpf.Ui.Appearance;
using Wpf.Ui.Controls;

namespace RimeSync;

public partial class MainWindow
{
    private readonly DispatcherTimer timer = new() { Interval = TimeSpan.FromSeconds(30) };
    private Status status = new();
    private bool isBusy;

    public MainWindow()
    {
        InitializeComponent();
        SystemThemeWatcher.Watch(this);
        Loaded += async (_, _) =>
        {
            await RunAsync(() => RefreshAsync(true));
            timer.Start();
        };
        // 计划任务可能在窗口打开期间完成，需要定时更新结果。
        timer.Tick += async (_, _) =>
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
        };
        Closed += (_, _) => timer.Stop();
    }

    public void Reveal()
    {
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
        status = latest;
        PasswordInput.PlaceholderText = status.Configured ? "已保存，留空不修改" : "";
        DeviceBox.Text = status.Device;
        FolderBox.Text = status.SyncDir;
        ScheduleSwitch.IsChecked = status.Scheduled;
        ShowState();
        UpdateButtons();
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
                SetState(SymbolRegular.CheckmarkCircle24, "同步完成", $"{time}，下载 {last.Downloaded} 个词库，上传 {last.Uploaded} 个词库");
                break;
            case "interrupted":
                SetState(SymbolRegular.PauseCircle24, "同步已中断", $"{time}，检测到打字，下次同步会重新合并");
                break;
            default:
                SetState(SymbolRegular.ErrorCircle24, "同步失败", $"{time}，{last.Message}");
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
        if (isFirst) await SyncAsync();
        else ShowNotice(InfoBarSeverity.Success, "设置已保存", "");
    });

    private async void OnSchedule(object sender, RoutedEventArgs e) => await RunAsync(async () =>
    {
        try
        {
            await Engine.ScheduleAsync(ScheduleSwitch.IsChecked == true);
        }
        finally
        {
            await RefreshAsync(false);
        }
    });

    private void OnOpenFolder(object sender, RoutedEventArgs e) => Open(status.SyncDir);

    private void OnOpenLog(object sender, RoutedEventArgs e) => Open(status.Log);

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
