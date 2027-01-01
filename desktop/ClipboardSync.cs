using System;
using System.Diagnostics;
using System.Runtime.InteropServices;
using System.Threading.Tasks;
using System.Windows;
using System.Windows.Interop;

namespace RimeSync;

/// <summary>监听本机剪贴板，交给同步引擎上传，并写入其他设备的新内容。只能在界面线程使用。</summary>
public sealed class ClipboardSync : IDisposable
{
    private const int ClipboardUpdate = 0x031D;
    private const int MaxLength = 256 << 10;
    private static readonly IntPtr MessageOnly = new(-3);

    private HwndSource? window;
    private Process? process;
    /// <summary>每次启动或停止时递增，用来丢弃旧进程的输出。</summary>
    private int generation;
    /// <summary>由本程序写入时的剪贴板序号，不再当成用户复制的内容。</summary>
    private uint ownSequence;
    private Task sending = Task.CompletedTask;

    public bool IsRunning => window != null;

    /// <summary>无法同步的原因，正常时为空。</summary>
    public string Problem { get; private set; } = "";

    public event Action? Changed;

    public void Start()
    {
        Stop();
        window = new HwndSource(new HwndSourceParameters("RimeSyncClipboard") { ParentWindow = MessageOnly, WindowStyle = 0 });
        window.AddHook(OnMessage);
        AddClipboardFormatListener(window.Handle);
        _ = RunAsync(generation);
    }

    public void Stop()
    {
        generation++;
        if (window != null)
        {
            RemoveClipboardFormatListener(window.Handle);
            window.Dispose();
            window = null;
        }
        StopProcess();
        SetProblem("");
    }

    public void Dispose() => Stop();

    private async Task RunAsync(int current)
    {
        while (current == generation)
        {
            try
            {
                using var engine = Engine.StartClipboard();
                process = engine;
                sending = Task.CompletedTask;
                await SendAsync(engine, true);
                while (await engine.StandardOutput.ReadLineAsync() is { } line)
                {
                    if (current != generation) return;
                    var message = Engine.Parse(line);
                    if (message.TryGetValue("text", out var text)) await WriteAsync((string)text, current);
                    else if (message.TryGetValue("problem", out var problem)) SetProblem((string)problem);
                    else if (message.TryGetValue("error", out var error)) SetProblem((string)error);
                }
                if (current == generation && Problem == "") SetProblem("同步程序意外退出");
            }
            catch (Exception error)
            {
                if (current == generation) SetProblem(error.Message);
            }
            if (current != generation) return;
            process = null;
            await Task.Delay(TimeSpan.FromSeconds(30));
        }
    }

    /// <summary>关闭标准输入后引擎会自行退出。本程序异常结束时也是如此。</summary>
    private void StopProcess()
    {
        var engine = process;
        process = null;
        try
        {
            engine?.StandardInput.Close();
        }
        catch (Exception)
        {
            // 进程已经退出。
        }
    }

    private void SetProblem(string problem)
    {
        if (Problem == problem) return;
        Problem = problem;
        Changed?.Invoke();
    }

    private IntPtr OnMessage(IntPtr handle, int message, IntPtr wParam, IntPtr lParam, ref bool handled)
    {
        if (message == ClipboardUpdate && process is { } engine && GetClipboardSequenceNumber() != ownSequence) _ = SendAsync(engine, false);
        return IntPtr.Zero;
    }

    private async Task SendAsync(Process engine, bool initial)
    {
        var text = await ReadAsync() ?? "";
        if (text == "" && !initial || engine != process) return;
        // 逐条写入，连续复制时不会交错。
        var previous = sending;
        sending = WriteLineAsync();
        await sending;

        async Task WriteLineAsync()
        {
            await previous;
            try
            {
                await Engine.WriteLineAsync(engine, new { text, initial });
            }
            catch (Exception)
            {
                // 进程已经退出，由 RunAsync 重新启动。
            }
        }
    }

    /// <summary>读取可以同步的文字。其他程序可能正占用剪贴板，需要重试。</summary>
    private static async Task<string?> ReadAsync()
    {
        for (var attempt = 0; attempt < 10; attempt++)
        {
            try
            {
                if (!Clipboard.ContainsText() || IsConfidential()) return null;
                var text = Clipboard.GetText();
                return text.Length > MaxLength ? null : text;
            }
            catch (ExternalException)
            {
                await Task.Delay(50);
            }
        }
        return null;
    }

    private async Task WriteAsync(string text, int current)
    {
        for (var attempt = 0; attempt < 10 && current == generation; attempt++)
        {
            try
            {
                Clipboard.SetDataObject(text.Replace("\n", "\r\n"), true);
                ownSequence = GetClipboardSequenceNumber();
                return;
            }
            catch (ExternalException)
            {
                await Task.Delay(50);
            }
        }
    }

    /// <summary>密码管理器用这些格式要求剪贴板工具不记录内容。</summary>
    private static bool IsConfidential()
    {
        if (Clipboard.ContainsData("ExcludeClipboardContentFromMonitorProcessing")) return true;
        foreach (var format in new[] { "CanIncludeInClipboardHistory", "CanUploadToCloudClipboard" })
        {
            // 内容是一个 DWORD，为 0 时表示不允许。
            if (Clipboard.GetData(format) is System.IO.MemoryStream { Length: >= 4 } value && value.ReadByte() == 0) return true;
        }
        return false;
    }

    [DllImport("user32.dll")]
    private static extern bool AddClipboardFormatListener(IntPtr window);

    [DllImport("user32.dll")]
    private static extern bool RemoveClipboardFormatListener(IntPtr window);

    [DllImport("user32.dll")]
    private static extern uint GetClipboardSequenceNumber();
}
