using System;
using System.Drawing;
using System.Runtime.InteropServices;
using System.Windows;
using System.Windows.Controls;
using System.Windows.Interop;
using Forms = System.Windows.Forms;

namespace RimeSync;

/// <summary>通知区域图标。左键打开窗口，右键显示菜单。</summary>
public sealed class Tray : IDisposable
{
    private readonly Forms.NotifyIcon icon;
    private readonly Action open;
    private readonly Action exit;

    public Tray(Action open, Action exit)
    {
        this.open = open;
        this.exit = exit;
        using var stream = Application.GetResourceStream(new Uri("Assets/icon.ico", UriKind.Relative)).Stream;
        icon = new Forms.NotifyIcon
        {
            Icon = new Icon(stream, Forms.SystemInformation.SmallIconSize), Text = "Rime 词库同步", Visible = true,
        };
        icon.MouseClick += (_, e) =>
        {
            if (e.Button == Forms.MouseButtons.Left) open();
            else if (e.Button == Forms.MouseButtons.Right) ShowMenu();
        };
    }

    /// <summary>不移除图标就退出时，图标会残留到鼠标经过为止。</summary>
    public void Dispose()
    {
        icon.Visible = false;
        icon.Dispose();
    }

    private void ShowMenu()
    {
        // 菜单不属于任何窗口，收不到主题变化，所以每次重新创建。
        var menu = new ContextMenu { Style = (Style)Application.Current.FindResource("TrayMenu") };
        menu.Items.Add(Item("打开", open));
        menu.Items.Add(Item("退出", exit));
        menu.IsOpen = true;
        // 菜单不在前台时，点击其他位置不会关闭它。
        if (PresentationSource.FromVisual(menu) is HwndSource source) SetForegroundWindow(source.Handle);
    }

    private static MenuItem Item(string title, Action action)
    {
        var item = new MenuItem { Header = title };
        item.Click += (_, _) => action();
        return item;
    }

    [DllImport("user32.dll")]
    private static extern bool SetForegroundWindow(IntPtr window);
}
