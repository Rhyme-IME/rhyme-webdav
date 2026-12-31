using System;
using System.Threading;
using System.Windows;
using Wpf.Ui.Appearance;

namespace RimeSync;

public partial class App : Application
{
    private const string InstanceName = @"Local\rime-sync-window";
    private Mutex? instance;
    private EventWaitHandle? activation;

    protected override void OnStartup(StartupEventArgs e)
    {
        base.OnStartup(e);
        // 只保留一个窗口。再次双击时唤起已打开的窗口。
        activation = new EventWaitHandle(false, EventResetMode.AutoReset, InstanceName + "-show");
        instance = new Mutex(true, InstanceName, out var isFirst);
        if (!isFirst)
        {
            activation.Set();
            Shutdown();
            return;
        }
        ApplicationThemeManager.ApplySystemTheme();
        try
        {
            Engine.Install();
        }
        catch (Exception error)
        {
            MessageBox.Show("无法写入同步程序：" + error.Message, "Rime 词库同步", MessageBoxButton.OK, MessageBoxImage.Error);
            Shutdown(1);
            return;
        }
        var window = new MainWindow();
        MainWindow = window;
        window.Show();
        ThreadPool.RegisterWaitForSingleObject(activation, (_, _) => Dispatcher.BeginInvoke(new Action(window.Reveal)), null, Timeout.Infinite, false);
    }
}
