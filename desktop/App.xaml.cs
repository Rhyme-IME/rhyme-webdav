using System;
using System.Linq;
using System.Runtime.InteropServices;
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
    private MainWindow? window;
    private Tray? tray;

    protected override void OnStartup(StartupEventArgs e)
    {
        base.OnStartup(e);
        var isBackground = e.Args.Contains(Autostart.Argument);
        // 只保留一个进程。再次双击时唤起已打开的窗口。
        activation = new EventWaitHandle(false, EventResetMode.AutoReset, InstanceName + "-show");
        instance = new Mutex(true, InstanceName, out var isFirst);
        if (!isFirst)
        {
            if (!isBackground)
            {
                // 系统只允许前台进程激活窗口，需要把这项权限交给已运行的进程。
                AllowSetForegroundWindow(AnyProcess);
                activation.Set();
            }
            Shutdown();
            return;
        }
        ApplyTheme();
        try
        {
            Engine.Install();
            Autostart.RefreshPath();
        }
        catch (Exception error)
        {
            MessageBox.Show("无法完成启动准备：" + error.Message, "Rime 词库同步", MessageBoxButton.OK, MessageBoxImage.Error);
            Shutdown(1);
            return;
        }
        window = new MainWindow();
        tray = new Tray(Reveal, Quit);
        if (!isBackground) Reveal();
        SystemEvents.UserPreferenceChanged += OnPreferenceChanged;
        ThreadPool.RegisterWaitForSingleObject(activation, (_, _) => Dispatcher.BeginInvoke(new Action(Reveal)), null, Timeout.Infinite, false);
    }

    private void Reveal()
    {
        window!.Reveal();
        // 窗口首次显示后才能应用背景材质。
        ApplyTheme();
    }

    private void Quit()
    {
        window!.IsExiting = true;
        Shutdown();
    }

    protected override void OnSessionEnding(SessionEndingCancelEventArgs e)
    {
        base.OnSessionEnding(e);
        if (window != null) window.IsExiting = true;
    }

    protected override void OnExit(ExitEventArgs e)
    {
        // 静态事件不取消订阅会阻止对象释放。
        SystemEvents.UserPreferenceChanged -= OnPreferenceChanged;
        tray?.Dispose();
        base.OnExit(e);
    }

    private const int AnyProcess = -1;

    [DllImport("user32.dll")]
    private static extern bool AllowSetForegroundWindow(int process);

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
