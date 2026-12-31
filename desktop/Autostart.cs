using System.Reflection;
using Microsoft.Win32;

namespace RimeSync;

/// <summary>登录 Windows 后自动启动，只作用于当前用户。</summary>
public static class Autostart
{
    /// <summary>启动后只显示通知区域图标，不打开窗口。</summary>
    public const string Argument = "--background";

    // cmd/rime-sync 的 uninstall 命令会删除同名的值。
    private const string Name = "RimeSync";
    private const string RunKey = @"Software\Microsoft\Windows\CurrentVersion\Run";
    /// <summary>任务管理器和系统设置中的启动开关。首字节为奇数表示已停用。</summary>
    private const string ApprovedKey = @"Software\Microsoft\Windows\CurrentVersion\Explorer\StartupApproved\Run";

    public static bool IsEnabled
    {
        get
        {
            using var run = Registry.CurrentUser.OpenSubKey(RunKey);
            using var approved = Registry.CurrentUser.OpenSubKey(ApprovedKey);
            var isBlocked = approved?.GetValue(Name) is byte[] { Length: > 0 } state && state[0] % 2 == 1;
            return run?.GetValue(Name) != null && !isBlocked;
        }
        set
        {
            using var run = Registry.CurrentUser.CreateSubKey(RunKey);
            if (!value)
            {
                run.DeleteValue(Name, false);
                return;
            }
            run.SetValue(Name, Command);
            using var approved = Registry.CurrentUser.OpenSubKey(ApprovedKey, true);
            approved?.DeleteValue(Name, false);
        }
    }

    /// <summary>程序文件移动后，重新打开一次即可更新启动路径。</summary>
    public static void RefreshPath()
    {
        using var run = Registry.CurrentUser.OpenSubKey(RunKey, true);
        if (run?.GetValue(Name) is string saved && saved != Command) run.SetValue(Name, Command);
    }

    private static string Command => $"\"{Assembly.GetExecutingAssembly().Location}\" {Argument}";
}
