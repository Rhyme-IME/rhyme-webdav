using System;
using System.Collections.Generic;
using System.Diagnostics;
using System.Globalization;
using System.IO;
using System.Linq;
using System.Reflection;
using System.Text;
using System.Threading.Tasks;
using System.Web.Script.Serialization;

namespace RimeSync;

/// <summary>同步引擎返回的错误，内容可以直接显示。</summary>
public sealed class EngineException(string message) : Exception(message);

public sealed class Outcome
{
    public string Time { get; set; } = "";
    public string Result { get; set; } = "";
    public string Message { get; set; } = "";
    public int Downloaded { get; set; }
    public int Uploaded { get; set; }
    /// <summary>从其他设备更新的设置项数。</summary>
    public int Settings { get; set; }
}

public sealed class Status
{
    public string Device { get; set; } = "";
    public string Name { get; set; } = "";
    /// <summary>没有设置名称时显示设备 ID。</summary>
    public string DisplayName => Name == "" ? Device : Name;
    public string UserDir { get; set; } = "";
    public string SyncDir { get; set; } = "";
    public string Problem { get; set; } = "";
    public string Server { get; set; } = "";
    public string Username { get; set; } = "";
    public string Directory { get; set; } = "";
    public bool Configured { get; set; }
    public bool Scheduled { get; set; }
    public bool Clipboard { get; set; }
    /// <summary>是否同步万象设置。</summary>
    public bool Settings { get; set; }
    public Outcome? Last { get; set; }
}

/// <summary>一条日志，由引擎从文件中读出。</summary>
public sealed class LogEntry
{
    public string Time { get; set; } = "";
    public string Source { get; set; } = "";
    public bool Problem { get; set; }
    public string Text { get; set; } = "";
    public string Detail =>
        (DateTimeOffset.TryParse(Time, CultureInfo.InvariantCulture, DateTimeStyles.None, out var time) ? time.LocalDateTime.ToString("MM-dd HH:mm:ss") : Time)
        + "  " + (Source == "clipboard" ? "剪贴板" : "同步");
}

public sealed class LogPage
{
    public List<LogEntry> Entries { get; set; } = new();
}

/// <summary>调用同步引擎。引擎是独立的命令行程序，窗口关闭后计划任务仍能运行它。</summary>
public static class Engine
{
    private static readonly string Home = Path.Combine(
        Environment.GetFolderPath(Environment.SpecialFolder.LocalApplicationData), "rime-sync");

    private static readonly string Program = Path.Combine(Home, "rime-sync.exe");

    /// <summary>把内嵌的引擎写到固定位置。下载的文件移动或删除后，计划任务不受影响。</summary>
    public static void Install()
    {
        using var resource = Assembly.GetExecutingAssembly().GetManifestResourceStream("engine.exe")!;
        using var buffer = new MemoryStream();
        resource.CopyTo(buffer);
        var data = buffer.ToArray();
        System.IO.Directory.CreateDirectory(Home);
        if (File.Exists(Program) && File.ReadAllBytes(Program).SequenceEqual(data)) return;
        var temporary = Program + ".new";
        File.WriteAllBytes(temporary, data);
        // 运行中的程序不能覆盖，但可以改名。计划任务可能正在使用旧版本。
        var old = Program + ".old";
        if (File.Exists(Program))
        {
            File.Delete(old);
            File.Move(Program, old);
        }
        File.Move(temporary, Program);
    }

    public static async Task<Status> StatusAsync() =>
        new JavaScriptSerializer().Deserialize<Status>(await RunAsync("status"));

    public static Task ConfigureAsync(string server, string username, string password, string directory) =>
        RunAsync("configure", new JavaScriptSerializer().Serialize(new { server, username, password, directory }));

    public static Task RenameAsync(string name) => RunAsync("rename", new JavaScriptSerializer().Serialize(new { name }));

    public static Task ScheduleAsync(bool enabled) => RunAsync(enabled ? "schedule on" : "schedule off");

    public static async Task<Outcome> SyncAsync(Action<string> onStage) =>
        new JavaScriptSerializer().Deserialize<Outcome>(await RunAsync("sync", onStage: onStage));

    public static Task SetClipboardAsync(bool enabled) => RunAsync(enabled ? "clipboard on" : "clipboard off");

    public static Task SetSettingsAsync(bool enabled) => RunAsync(enabled ? "settings on" : "settings off");

    public static async Task<List<LogEntry>> LogAsync() =>
        new JavaScriptSerializer { MaxJsonLength = int.MaxValue }.Deserialize<LogPage>(await RunAsync("log")).Entries;

    public static Task ClearLogAsync() => RunAsync("log clear");

    /// <summary>启动剪贴板同步。剪贴板内容只经过标准输入输出，关闭标准输入后进程退出。</summary>
    public static Process StartClipboard() => Start("clipboard run");

    public static async Task WriteLineAsync(Process process, object value)
    {
        var bytes = Encoding.UTF8.GetBytes(new JavaScriptSerializer().Serialize(value) + "\n");
        await process.StandardInput.BaseStream.WriteAsync(bytes, 0, bytes.Length);
        await process.StandardInput.BaseStream.FlushAsync();
    }

    private static Process Start(string arguments)
    {
        var process = new Process
        {
            StartInfo = new ProcessStartInfo(Program, arguments)
            {
                UseShellExecute = false, CreateNoWindow = true,
                RedirectStandardInput = true, RedirectStandardOutput = true,
                StandardOutputEncoding = Encoding.UTF8,
            },
        };
        process.Start();
        return process;
    }

    /// <summary>运行一个命令，返回最后一行输出。密码只经过标准输入，不出现在命令行中。</summary>
    private static async Task<string> RunAsync(string arguments, string? input = null, Action<string>? onStage = null)
    {
        using var process = Start(arguments);
        if (input != null)
        {
            var bytes = Encoding.UTF8.GetBytes(input);
            await process.StandardInput.BaseStream.WriteAsync(bytes, 0, bytes.Length);
        }
        process.StandardInput.Close();
        var last = "";
        while (await process.StandardOutput.ReadLineAsync() is { } line)
        {
            last = line;
            if (Parse(line).TryGetValue("stage", out var stage)) onStage?.Invoke((string)stage);
        }
        await Task.Run(process.WaitForExit);
        if (process.ExitCode == 0) return last;
        throw new EngineException(Parse(last).TryGetValue("error", out var error) ? (string)error : "同步程序意外退出");
    }

    public static Dictionary<string, object> Parse(string line)
    {
        try
        {
            return new JavaScriptSerializer { MaxJsonLength = int.MaxValue }.Deserialize<Dictionary<string, object>>(line) ?? new();
        }
        catch (ArgumentException)
        {
            return new();
        }
    }
}
