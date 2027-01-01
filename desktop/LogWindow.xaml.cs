using System;
using System.Collections.Generic;
using System.IO;
using System.Linq;
using System.Reflection;
using System.Text;
using System.Threading.Tasks;
using System.Windows;
using System.Windows.Controls;
using Microsoft.Win32;

namespace RimeSync;

/// <summary>最近的同步和剪贴板日志。</summary>
public partial class LogWindow
{
    private List<LogEntry> entries = new();
    private string problem = "";

    public LogWindow()
    {
        InitializeComponent();
        Loaded += async (_, _) => await RefreshAsync();
    }

    private List<LogEntry> Shown
    {
        get
        {
            var source = (SourceBox.SelectedItem as ComboBoxItem)?.Tag as string;
            return entries.Where(entry => (source == null || entry.Source == source) && (ProblemBox.IsChecked != true || entry.Problem)).ToList();
        }
    }

    private async Task RefreshAsync()
    {
        try
        {
            entries = await Engine.LogAsync();
            problem = "";
        }
        catch (Exception error)
        {
            problem = error.Message;
        }
        Show(Shown);
    }

    private void Show(List<LogEntry> shown)
    {
        Entries.ItemsSource = shown;
        EmptyText.Text = problem != "" ? problem : shown.Count == 0 ? "没有日志" : "";
        ExportButton.IsEnabled = shown.Count > 0;
        ClearButton.IsEnabled = entries.Count > 0;
    }

    // 载入界面文件时就会触发一次，这时其他控件还没有创建。
    private void OnFilter(object sender, RoutedEventArgs e)
    {
        if (IsInitialized) Show(Shown);
    }

    private async void OnRefresh(object sender, RoutedEventArgs e) => await RefreshAsync();

    private async void OnClear(object sender, RoutedEventArgs e)
    {
        var answer = System.Windows.MessageBox.Show(this, "清空全部日志？", "日志", System.Windows.MessageBoxButton.OKCancel, MessageBoxImage.Question);
        if (answer != System.Windows.MessageBoxResult.OK) return;
        try
        {
            await Engine.ClearLogAsync();
        }
        catch (Exception error)
        {
            System.Windows.MessageBox.Show(this, error.Message, "无法清空", System.Windows.MessageBoxButton.OK, MessageBoxImage.Error);
        }
        await RefreshAsync();
    }

    /// <summary>导出当前筛选出的内容，顺序与界面相同。</summary>
    private void OnExport(object sender, RoutedEventArgs e)
    {
        var dialog = new SaveFileDialog { FileName = "rime-sync-log.txt", Filter = "文本文件|*.txt" };
        if (dialog.ShowDialog(this) != true) return;
        var header = $"RimeSync {Assembly.GetExecutingAssembly().GetName().Version.ToString(3)}，{Environment.OSVersion}";
        var lines = Shown.Select(entry => $"{entry.Detail}{(entry.Problem ? "  异常" : "")}  {entry.Text}");
        try
        {
            File.WriteAllLines(dialog.FileName, new[] { header }.Concat(lines), new UTF8Encoding(true));
        }
        catch (Exception error)
        {
            System.Windows.MessageBox.Show(this, error.Message, "无法导出", System.Windows.MessageBoxButton.OK, MessageBoxImage.Error);
        }
    }
}
