using System;
using System.Threading;
using System.Windows;
using Microsoft.Win32;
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
        ApplyTheme();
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
        ApplyTheme();
        SystemEvents.UserPreferenceChanged += OnPreferenceChanged;
        ThreadPool.RegisterWaitForSingleObject(activation, (_, _) => Dispatcher.BeginInvoke(new Action(window.Reveal)), null, Timeout.Infinite, false);
    }

    protected override void OnExit(ExitEventArgs e)
    {
        // 静态事件不取消订阅会阻止对象释放。
        SystemEvents.UserPreferenceChanged -= OnPreferenceChanged;
        base.OnExit(e);
    }

    private void OnPreferenceChanged(object sender, UserPreferenceChangedEventArgs e)
    {
        if (e.Category is UserPreferenceCategory.General or UserPreferenceCategory.Color or UserPreferenceCategory.Accessibility)
            Dispatcher.BeginInvoke(new Action(ApplyTheme));
    }

    /// <summary>跟随系统的应用颜色。组件库优先按主题文件名判断，与“设置”中的深浅色可能不一致，所以直接读取设置。</summary>
    private static void ApplyTheme()
    {
        if (SystemParameters.HighContrast)
        {
            ApplicationThemeManager.Apply(ApplicationTheme.HighContrast);
            return;
        }
        var value = Registry.GetValue(@"HKEY_CURRENT_USER\Software\Microsoft\Windows\CurrentVersion\Themes\Personalize", "AppsUseLightTheme", 1);
        ApplicationThemeManager.Apply(value is 0 ? ApplicationTheme.Dark : ApplicationTheme.Light);
    }
}
