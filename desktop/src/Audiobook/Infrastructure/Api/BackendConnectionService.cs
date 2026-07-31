using Audiobook.Application.Abstractions;
using Audiobook.Application.Localization;
using Audiobook.Application.Models;

namespace Audiobook.Infrastructure.Api;

public sealed class BackendConnectionService : IBackendConnectionService, IAsyncDisposable
{
    private static readonly TimeSpan[] OfflineBackoff =
    [
        TimeSpan.FromSeconds(2),
        TimeSpan.FromSeconds(5),
        TimeSpan.FromSeconds(10),
        TimeSpan.FromSeconds(20),
        TimeSpan.FromSeconds(30),
    ];

    private readonly IAudiobookApiClient _apiClient;
    private readonly IActiveServerContext _activeServer;
    private readonly SemaphoreSlim _reconnectGate = new(1, 1);
    private readonly SemaphoreSlim _wakeSignal = new(0, 1);
    private CancellationTokenSource? _monitorCancellation;
    private Task? _monitorTask;
    private int _offlineAttempt;

    public BackendConnectionService(
        IAudiobookApiClient apiClient,
        IActiveServerContext activeServer)
    {
        _apiClient = apiClient;
        _activeServer = activeServer;
        Current = new ConnectionSnapshot(
            ConnectionStatus.Unknown,
            null,
            null,
            null,
            DateTimeOffset.UtcNow);
        _activeServer.CurrentChanged += OnCurrentServerChanged;
    }

    public ConnectionSnapshot Current { get; private set; }

    public event EventHandler<ConnectionSnapshot>? Changed;

    public Task StartAsync(CancellationToken cancellationToken = default)
    {
        if (_monitorTask is not null)
        {
            return Task.CompletedTask;
        }

        _monitorCancellation = CancellationTokenSource.CreateLinkedTokenSource(cancellationToken);
        _monitorTask = MonitorAsync(_monitorCancellation.Token);
        return Task.CompletedTask;
    }

    public async Task ReconnectAsync(CancellationToken cancellationToken = default)
    {
        await _reconnectGate.WaitAsync(cancellationToken).ConfigureAwait(false);
        try
        {
            var profile = _activeServer.Current;
            if (profile is null)
            {
                Publish(ConnectionStatus.Offline, null, null, UiText.NoServerSelected);
                return;
            }

            Publish(ConnectionStatus.Connecting, profile, Current.Health, null);
            var result = await _apiClient.GetHealthAsync(cancellationToken).ConfigureAwait(false);
            if (result.IsSuccess && result.Value is { } health)
            {
                _offlineAttempt = 0;
                var status = IsHealthy(health) ? ConnectionStatus.Online : ConnectionStatus.Degraded;
                Publish(status, profile, health, status == ConnectionStatus.Degraded ? UiText.PartialServicesUnavailable : null);
                return;
            }

            switch (result.Error)
            {
                case ApiError.Unauthorized:
                    _offlineAttempt = 0;
                    Publish(ConnectionStatus.Unauthorized, profile, null, UiText.TokenInvalid);
                    break;
                case ApiError.Forbidden:
                    _offlineAttempt = 0;
                    Publish(ConnectionStatus.Unauthorized, profile, null, UiText.TokenForbidden);
                    break;
                default:
                    _offlineAttempt++;
                    Publish(ConnectionStatus.Offline, profile, null, ErrorMessage(result.Error));
                    break;
            }
        }
        finally
        {
            _reconnectGate.Release();
        }
    }

    private async Task MonitorAsync(CancellationToken stoppingToken)
    {
        await _activeServer.ReloadAsync(stoppingToken).ConfigureAwait(false);
        while (!stoppingToken.IsCancellationRequested)
        {
            try
            {
                await ReconnectAsync(stoppingToken).ConfigureAwait(false);
                var delay = NextDelay();
                var delayTask = Task.Delay(delay, stoppingToken);
                var wakeTask = _wakeSignal.WaitAsync(stoppingToken);
                await Task.WhenAny(delayTask, wakeTask).ConfigureAwait(false);
            }
            catch (OperationCanceledException) when (stoppingToken.IsCancellationRequested)
            {
                break;
            }
            catch (Exception exception)
            {
                System.Diagnostics.Trace.TraceError("连接监控失败: {0}", exception);
                await Task.Delay(TimeSpan.FromSeconds(5), stoppingToken).ConfigureAwait(false);
            }
        }
    }

    public async ValueTask DisposeAsync()
    {
        if (_monitorCancellation is not null)
        {
            await _monitorCancellation.CancelAsync().ConfigureAwait(false);
        }

        if (_monitorTask is not null)
        {
            try
            {
                await _monitorTask.ConfigureAwait(false);
            }
            catch (OperationCanceledException)
            {
            }
        }

        _activeServer.CurrentChanged -= OnCurrentServerChanged;
        _monitorCancellation?.Dispose();
        _reconnectGate.Dispose();
        _wakeSignal.Dispose();
        GC.SuppressFinalize(this);
    }

    private void OnCurrentServerChanged(object? sender, ServerProfile? profile)
    {
        _offlineAttempt = 0;
        Publish(ConnectionStatus.Unknown, profile, null, null);
        if (_wakeSignal.CurrentCount == 0)
        {
            _wakeSignal.Release();
        }
    }

    private TimeSpan NextDelay()
    {
        if (Current.Status == ConnectionStatus.Offline)
        {
            var index = Math.Clamp(_offlineAttempt - 1, 0, OfflineBackoff.Length - 1);
            return OfflineBackoff[index];
        }

        return TimeSpan.FromSeconds(30);
    }

    private void Publish(
        ConnectionStatus status,
        ServerProfile? profile,
        HealthSnapshot? health,
        string? message)
    {
        Current = new ConnectionSnapshot(status, profile, health, message, DateTimeOffset.UtcNow);
        Changed?.Invoke(this, Current);
    }

    private static bool IsHealthy(HealthSnapshot health)
    {
        if (string.Equals(health.Status, "ok", StringComparison.OrdinalIgnoreCase))
        {
            return true;
        }

        return string.Equals(health.Status, "degraded", StringComparison.OrdinalIgnoreCase) &&
               health.Components
                   .Where(component => !string.Equals(component.Key, "inference", StringComparison.OrdinalIgnoreCase))
                   .All(component => string.Equals(component.Value.Status, "ok", StringComparison.OrdinalIgnoreCase));
    }

    private static string ErrorMessage(ApiError? error) => error switch
    {
        ApiError.Offline offline => offline.Message,
        ApiError.Server server => server.Message,
        ApiError.NotFound notFound => notFound.Message,
        ApiError.Conflict conflict => conflict.Message,
        ApiError.Validation validation => validation.Message,
        _ => UiText.CannotConnect,
    };
}
