using Audiobook.Application.Models;
using Audiobook.Infrastructure.Configuration;

namespace Audiobook.Infrastructure.Tests;

public sealed class ServerProfileServiceTests : IDisposable
{
    private readonly string _root = Path.Combine(Path.GetTempPath(), $"audiobook-tests-{Guid.NewGuid():N}");

    [Fact]
    public async Task CreatesLocalDefaultWithoutCredentialValue()
    {
        var directories = new ClientDataDirectories(_root);
        var service = new ServerProfileService(directories);

        var cancellationToken = CancellationToken.None;
        var profiles = await service.GetProfilesAsync(cancellationToken);
        var json = await File.ReadAllTextAsync(directories.SettingsFile, cancellationToken);

        var profile = Assert.Single(profiles);
        Assert.True(profile.BaseUri.IsLoopback);
        Assert.Contains("credentialId", json, StringComparison.OrdinalIgnoreCase);
        Assert.DoesNotContain("token", json, StringComparison.OrdinalIgnoreCase);
    }

    [Fact]
    public async Task SavesAndSelectsProfileAtomically()
    {
        var directories = new ClientDataDirectories(_root);
        var service = new ServerProfileService(directories);
        var profile = new ServerProfile(
            Guid.NewGuid(),
            "GPU Server",
            new Uri("https://gpu.example.test/"),
            "credential-reference");

        var cancellationToken = CancellationToken.None;
        await service.SaveAsync(profile, cancellationToken);
        await service.SetCurrentAsync(profile.Id, cancellationToken);

        Assert.Equal(profile.Id, service.CurrentProfileId);
        Assert.Contains(profile, await service.GetProfilesAsync(cancellationToken));
        Assert.False(File.Exists(directories.SettingsFile + ".tmp"));
    }

    public void Dispose()
    {
        if (Directory.Exists(_root))
        {
            Directory.Delete(_root, true);
        }
    }
}
