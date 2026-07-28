using Audiobook.Application.Abstractions;
using Audiobook.Application.Models;
using Audiobook.Desktop;
using Audiobook.Desktop.Navigation;
using Audiobook.Desktop.Services;
using Audiobook.Desktop.ViewModels;
using Audiobook.Infrastructure.Api;
using Audiobook.Infrastructure.Configuration;
using Audiobook.Infrastructure.Services;
using Microsoft.Extensions.DependencyInjection;
using Microsoft.Extensions.Hosting;

namespace Audiobook.Browser;

internal static class BrowserBootstrapper
{
    public static IHost BuildHost(Uri origin)
    {
        var builder = Host.CreateApplicationBuilder();
        builder.Services.AddSingleton<IServerProfileService>(new BrowserServerProfileService(origin));
        builder.Services.AddSingleton<ICredentialStore, BrowserCredentialStore>();
        builder.Services.AddSingleton<IActiveServerContext, ActiveServerContext>();
        builder.Services.AddSingleton(new HttpClient());
        builder.Services.AddSingleton<IAudiobookApiClient, AudiobookApiClient>();
        builder.Services.AddSingleton<ITaskMonitorService, TaskMonitorService>();
        builder.Services.AddSingleton<IAudioPlaybackService, AudioPlaybackService>();
        builder.Services.AddSingleton<BackendConnectionService>();
        builder.Services.AddSingleton<IBackendConnectionService>(provider => provider.GetRequiredService<BackendConnectionService>());
        builder.Services.AddHostedService(provider => provider.GetRequiredService<BackendConnectionService>());
        builder.Services.AddSingleton<INavigationService, NavigationService>();
        builder.Services.AddSingleton<IFileDialogService, FileDialogService>();
        builder.Services.AddSingleton<IUiDispatcher, AvaloniaUiDispatcher>();
        builder.Services.AddSingleton<IRouteViewModelFactory, RouteViewModelFactory>();
        builder.Services.AddSingleton<MainViewModel>();
        builder.Services.AddTransient<BookshelfViewModel>();
        builder.Services.AddTransient<BookEditorViewModel>();
        builder.Services.AddTransient<CreateJobViewModel>();
        builder.Services.AddTransient<TaskListViewModel>();
        builder.Services.AddTransient<JobDetailViewModel>();
        builder.Services.AddTransient<SegmentReviewViewModel>();
        builder.Services.AddTransient<VoicesViewModel>();
        builder.Services.AddTransient<ModelsViewModel>();
        builder.Services.AddTransient<SettingsViewModel>();
        builder.Services.AddTransient<ConnectionsViewModel>();
        return builder.Build();
    }
}

internal sealed class BrowserServerProfileService : IServerProfileService
{
    private readonly List<ServerProfile> _profiles;

    public BrowserServerProfileService(Uri origin)
    {
        var profile = new ServerProfile(Guid.NewGuid(), "当前站点", origin, "browser-session");
        _profiles = [profile];
        CurrentProfileId = profile.Id;
    }

    public Guid? CurrentProfileId { get; private set; }
    public Task<IReadOnlyList<ServerProfile>> GetProfilesAsync(CancellationToken cancellationToken = default) => Task.FromResult<IReadOnlyList<ServerProfile>>(_profiles);
    public Task SaveAsync(ServerProfile profile, CancellationToken cancellationToken = default) { _profiles.Clear(); _profiles.Add(profile); CurrentProfileId = profile.Id; return Task.CompletedTask; }
    public Task DeleteAsync(Guid profileId, CancellationToken cancellationToken = default) => Task.CompletedTask;
    public Task SetCurrentAsync(Guid profileId, CancellationToken cancellationToken = default) { CurrentProfileId = profileId; return Task.CompletedTask; }
}

internal sealed class BrowserCredentialStore : ICredentialStore
{
    private string? _token;
    public Task<string?> GetTokenAsync(string credentialId, CancellationToken cancellationToken) => Task.FromResult(_token);
    public Task SetTokenAsync(string credentialId, string token, CancellationToken cancellationToken) { _token = token; return Task.CompletedTask; }
    public Task DeleteTokenAsync(string credentialId, CancellationToken cancellationToken) { _token = null; return Task.CompletedTask; }
}
