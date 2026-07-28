using System.Diagnostics;
using Audiobook.Infrastructure.Configuration;
using Microsoft.Extensions.Hosting;
using Microsoft.Extensions.Logging;

namespace Audiobook.Desktop.Services;

internal sealed class BundledBackendService(
    ClientDataDirectories directories,
    ILogger<BundledBackendService> logger) : IHostedService, IDisposable
{
    private Process? _process;
    private bool _stopping;

    public Task StartAsync(CancellationToken cancellationToken)
    {
        var executable = Path.Combine(AppContext.BaseDirectory, "backend", "audiobook-backend.exe");
        if (!File.Exists(executable))
        {
            logger.LogWarning("未找到内嵌 Go 后端：{BackendExecutable}", executable);
            return Task.CompletedTask;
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
                logger.LogWarning("内嵌 Go 后端未能启动");
                process.Dispose();
                return Task.CompletedTask;
            }

            _process = process;
            process.BeginOutputReadLine();
            process.BeginErrorReadLine();
            logger.LogInformation("已启动内嵌 Go 后端，PID {ProcessId}", process.Id);
        }
        catch (Exception exception)
        {
            logger.LogError(exception, "启动内嵌 Go 后端失败");
            process.Dispose();
        }

        return Task.CompletedTask;
    }

    public async Task StopAsync(CancellationToken cancellationToken)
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
            // Host shutdown has already reached its deadline.
        }
        catch (Exception exception)
        {
            logger.LogWarning(exception, "停止内嵌 Go 后端时发生错误");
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
            logger.LogInformation("Go 后端：{BackendMessage}", args.Data);
        }
    }

    private void OnErrorReceived(object sender, DataReceivedEventArgs args)
    {
        if (!string.IsNullOrWhiteSpace(args.Data))
        {
            logger.LogWarning("Go 后端：{BackendMessage}", args.Data);
        }
    }

    private void OnExited(object? sender, EventArgs args)
    {
        if (sender is Process process && !_stopping)
        {
            logger.LogWarning("内嵌 Go 后端已退出，退出码 {ExitCode}", process.ExitCode);
        }
    }
}
