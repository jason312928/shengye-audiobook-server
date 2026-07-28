using System.Text.Json.Serialization;
using Audiobook.Application.Abstractions;
using Audiobook.Application.Localization;
using Audiobook.Application.Models;

namespace Audiobook.Infrastructure.Configuration;

public sealed class ServerProfileService(ClientDataDirectories directories) : IServerProfileService
{
    private readonly SemaphoreSlim _gate = new(1, 1);
    private ClientSettings? _settings;

    public Guid? CurrentProfileId => _settings?.CurrentServerId;

    public async Task<IReadOnlyList<ServerProfile>> GetProfilesAsync(
        CancellationToken cancellationToken = default)
    {
        var settings = await LoadAsync(cancellationToken).ConfigureAwait(false);
        return settings.ServerProfiles.ToArray();
    }

    public async Task SaveAsync(ServerProfile profile, CancellationToken cancellationToken = default)
    {
        var errors = ServerProfileValidator.Validate(profile, DevelopmentCertificateMode.Enabled);
        if (errors.Count > 0)
        {
            throw new ArgumentException(string.Join(Environment.NewLine, errors), nameof(profile));
        }

        await _gate.WaitAsync(cancellationToken).ConfigureAwait(false);
        try
        {
            var settings = await LoadCoreAsync(cancellationToken).ConfigureAwait(false);
            var index = settings.ServerProfiles.FindIndex(item => item.Id == profile.Id);
            if (index >= 0)
            {
                settings.ServerProfiles[index] = profile;
            }
            else
            {
                settings.ServerProfiles.Add(profile);
            }

            settings.CurrentServerId ??= profile.Id;
            await PersistCoreAsync(settings, cancellationToken).ConfigureAwait(false);
        }
        finally
        {
            _gate.Release();
        }
    }

    public async Task DeleteAsync(Guid profileId, CancellationToken cancellationToken = default)
    {
        await _gate.WaitAsync(cancellationToken).ConfigureAwait(false);
        try
        {
            var settings = await LoadCoreAsync(cancellationToken).ConfigureAwait(false);
            settings.ServerProfiles.RemoveAll(item => item.Id == profileId);
            if (settings.CurrentServerId == profileId)
            {
                settings.CurrentServerId = settings.ServerProfiles.FirstOrDefault()?.Id;
            }

            await PersistCoreAsync(settings, cancellationToken).ConfigureAwait(false);
        }
        finally
        {
            _gate.Release();
        }
    }

    public async Task SetCurrentAsync(Guid profileId, CancellationToken cancellationToken = default)
    {
        await _gate.WaitAsync(cancellationToken).ConfigureAwait(false);
        try
        {
            var settings = await LoadCoreAsync(cancellationToken).ConfigureAwait(false);
            if (settings.ServerProfiles.All(item => item.Id != profileId))
            {
                throw new KeyNotFoundException(UiText.ProfileNotFound);
            }

            settings.CurrentServerId = profileId;
            await PersistCoreAsync(settings, cancellationToken).ConfigureAwait(false);
        }
        finally
        {
            _gate.Release();
        }
    }

    private async Task<ClientSettings> LoadAsync(CancellationToken cancellationToken)
    {
        await _gate.WaitAsync(cancellationToken).ConfigureAwait(false);
        try
        {
            return await LoadCoreAsync(cancellationToken).ConfigureAwait(false);
        }
        finally
        {
            _gate.Release();
        }
    }

    private async Task<ClientSettings> LoadCoreAsync(CancellationToken cancellationToken)
    {
        if (_settings is not null)
        {
            return _settings;
        }

        if (!File.Exists(directories.SettingsFile))
        {
            _settings = ClientSettings.CreateDefault();
            await PersistCoreAsync(_settings, cancellationToken).ConfigureAwait(false);
            return _settings;
        }

        await using var stream = File.OpenRead(directories.SettingsFile);
        _settings = await System.Text.Json.JsonSerializer.DeserializeAsync(
                stream,
                SettingsJsonContext.Default.ClientSettings,
                cancellationToken)
            .ConfigureAwait(false) ?? ClientSettings.CreateDefault();
        return _settings;
    }

    private async Task PersistCoreAsync(ClientSettings settings, CancellationToken cancellationToken)
    {
        var temporaryPath = directories.SettingsFile + ".tmp";
        await using (var stream = new FileStream(
            temporaryPath,
            FileMode.Create,
            FileAccess.Write,
            FileShare.None,
            16 * 1024,
            FileOptions.Asynchronous | FileOptions.WriteThrough))
        {
            await System.Text.Json.JsonSerializer.SerializeAsync(
                    stream,
                    settings,
                    SettingsJsonContext.Default.ClientSettings,
                    cancellationToken)
                .ConfigureAwait(false);
        }

        File.Move(temporaryPath, directories.SettingsFile, true);
        _settings = settings;
    }

}

internal sealed class ClientSettings
{
    [JsonPropertyName("current_server_id")]
    public Guid? CurrentServerId { get; set; }

    [JsonPropertyName("server_profiles")]
    public List<ServerProfile> ServerProfiles { get; init; } = [];

    public static ClientSettings CreateDefault()
    {
        var profile = new ServerProfile(
            Guid.NewGuid(),
            UiText.LocalServer,
            new Uri("http://127.0.0.1:8787/"),
            $"audiobook-{Guid.NewGuid():N}");
        return new ClientSettings
        {
            CurrentServerId = profile.Id,
            ServerProfiles = [profile],
        };
    }
}

[JsonSourceGenerationOptions(PropertyNamingPolicy = JsonKnownNamingPolicy.CamelCase, WriteIndented = true)]
[JsonSerializable(typeof(ClientSettings))]
internal sealed partial class SettingsJsonContext : JsonSerializerContext;

internal static class DevelopmentCertificateMode
{
#if DEBUG
    public const bool Enabled = true;
#else
    public const bool Enabled = false;
#endif
}
