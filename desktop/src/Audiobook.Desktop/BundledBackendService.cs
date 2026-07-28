using System.Diagnostics;
using Audiobook.Infrastructure.Configuration;

namespace Audiobook.Desktop;

internal sealed class BundledBackendService(ClientDataDirectories directories) : IDisposable
{
    private Process? _process;
    private bool _stopping;

    public void Start()
    {
        var executable = Path.Combine(AppContext.BaseDirectory, "backend", "audiobook-backend.exe");
        if (!File.Exists(executable))
        {
            Trace.TraceInformation("未找到内嵌 Go 后端: {0}", executable);
            return;
        }

        var backendData = Path.Combine(directories.Root, "backend");
        Directory.CreateDirectory(backendData);

        var startInfo = new ProcessStartInfo(executable)
        {
            WorkingDirectory = backendData,
            UseShellExecute = false,
            CreateNoWindow = true,
            RedirectStandardOutput = true,
            RedirectStandardError = true,
        };
        startInfo.Environment["AUDIOBOOK_ENV"] = "desktop";
        startInfo.Environment["AUDIOBOOK_SERVER_HOST"] = "127.0.0.1";
        startInfo.Environment["AUDIOBOOK_SERVER_PORT"] = "8787";
        startInfo.Environment["AUDIOBOOK_SERVER_DATA_DIR"] = backendData;
        startInfo.Environment["AUDIOBOOK_SERVER_MODEL_CACHE"] = Path.Combine(backendData, "models");
        startInfo.Environment["AUDIOBOOK_INFERENCE_MANAGE_LOCALLY"] = "false";

        var process = new Process { StartInfo = startInfo, EnableRaisingEvents = true };
        process.OutputDataReceived += OnOutputReceived;
        process.ErrorDataReceived += OnErrorReceived;
        process.Exited += OnExited;

        try
        {
            if (!process.Start())
            {
                Trace.TraceWarning("内嵌 Go 后端未能启动");
                process.Dispose();
                return;
            }

            _process = process;
            process.BeginOutputReadLine();
            process.BeginErrorReadLine();
            Trace.TraceInformation("已启动内嵌 Go 后端, PID {0}", process.Id);
        }
        catch (Exception exception)
        {
            Trace.TraceError("启动内嵌 Go 后端失败: {0}", exception);
            process.Dispose();
        }
    }

    public async Task StopAsync(CancellationToken cancellationToken = default)
    {
        _stopping = true;
        var process = _process;
        if (process is null || process.HasExited)
        {
            return;
        }

        try
        {
            process.Kill(entireProcessTree: true);
            await process.WaitForExitAsync(cancellationToken).ConfigureAwait(false);
        }
        catch (OperationCanceledException) when (cancellationToken.IsCancellationRequested)
        {
            // Application shutdown has already reached its deadline.
        }
        catch (Exception exception)
        {
            Trace.TraceWarning("停止内嵌 Go 后端时发生错误: {0}", exception);
        }
    }

    public void Dispose()
    {
        var process = _process;
        _process = null;
        if (process is null)
        {
            return;
        }

        process.OutputDataReceived -= OnOutputReceived;
        process.ErrorDataReceived -= OnErrorReceived;
        process.Exited -= OnExited;
        process.Dispose();
    }

    private void OnOutputReceived(object sender, DataReceivedEventArgs args)
    {
        if (!string.IsNullOrWhiteSpace(args.Data))
        {
            Trace.TraceInformation("Go 后端: {0}", args.Data);
        }
    }

    private void OnErrorReceived(object sender, DataReceivedEventArgs args)
    {
        if (!string.IsNullOrWhiteSpace(args.Data))
        {
            Trace.TraceWarning("Go 后端: {0}", args.Data);
        }
    }

    private void OnExited(object? sender, EventArgs args)
    {
        if (sender is Process process && !_stopping)
        {
            Trace.TraceWarning("内嵌 Go 后端已退出, 退出码 {0}", process.ExitCode);
        }
    }
}
