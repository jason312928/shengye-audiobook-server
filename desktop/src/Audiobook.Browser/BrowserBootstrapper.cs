using Audiobook.Application.Abstractions;
using Audiobook.Application.Models;
using Audiobook.Desktop;

namespace Audiobook.Browser;

internal static class BrowserBootstrapper
{
    public static AppServices Build(Uri origin) => AppServices.CreateBrowser(
        new BrowserServerProfileService(origin),
        new BrowserCredentialStore());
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
