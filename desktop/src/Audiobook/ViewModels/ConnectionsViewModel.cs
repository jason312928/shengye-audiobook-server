using System.Collections.ObjectModel;
using Audiobook.Application.Abstractions;
using Audiobook.Application.Localization;
using Audiobook.Application.Models;
using CommunityToolkit.Mvvm.ComponentModel;
using CommunityToolkit.Mvvm.Input;

namespace Audiobook.Desktop.ViewModels;

public sealed partial class ConnectionsViewModel : ViewModelBase
{
    private readonly IServerProfileService _profiles;
    private readonly ICredentialStore _credentials;
    private readonly IActiveServerContext _activeServer;
    private readonly IBackendConnectionService _connection;
    private readonly IUiDispatcher _dispatcher;

    public ConnectionsViewModel(
        IServerProfileService profiles,
        ICredentialStore credentials,
        IActiveServerContext activeServer,
        IBackendConnectionService connection,
        IUiDispatcher dispatcher)
    {
        _profiles = profiles;
        _credentials = credentials;
        _activeServer = activeServer;
        _connection = connection;
        _dispatcher = dispatcher;
        _connection.Changed += OnConnectionChanged;
    }

    public ObservableCollection<ServerProfile> Profiles { get; } = [];
    public ObservableCollection<HealthComponentRow> HealthComponents { get; } = [];

    [ObservableProperty]
    [NotifyCanExecuteChangedFor(nameof(SaveCommand))]
    private ServerProfile? _selectedProfile;

    [ObservableProperty]
    [NotifyCanExecuteChangedFor(nameof(SaveCommand))]
    private string _name = string.Empty;

    [ObservableProperty]
    [NotifyCanExecuteChangedFor(nameof(SaveCommand))]
    private string _baseAddress = string.Empty;

    [ObservableProperty]
    private string _token = string.Empty;

    [ObservableProperty]
    private bool _allowInvalidCertificate;

    [ObservableProperty]
    private string? _statusMessage;

    [ObservableProperty]
    private string _connectionStatus = UiText.StatusUnknown;

    protected override async Task LoadAsync(CancellationToken cancellationToken)
    {
        IsLoading = true;
        ErrorMessage = null;
        try
        {
            var items = await _profiles.GetProfilesAsync(cancellationToken).ConfigureAwait(false);
            _dispatcher.Post(() =>
            {
                Profiles.Clear();
                foreach (var item in items)
                {
                    Profiles.Add(item);
                }

                SelectedProfile = _activeServer.Current is { } current
                    ? Profiles.FirstOrDefault(item => item.Id == current.Id)
                    : Profiles.FirstOrDefault();
                ApplySelectedProfile();
                ApplyConnection(_connection.Current);
            });
        }
        catch (Exception exception)
        {
            _dispatcher.Post(() => ErrorMessage = exception.Message);
        }
        finally
        {
            _dispatcher.Post(() => IsLoading = false);
        }
    }

    protected override Task RefreshAsync(CancellationToken cancellationToken) => LoadAsync(cancellationToken);

    partial void OnSelectedProfileChanged(ServerProfile? value) => ApplySelectedProfile();

    [RelayCommand]
    private void NewProfile()
    {
        SelectedProfile = null;
        Name = string.Empty;
        BaseAddress = "https://";
        Token = string.Empty;
        AllowInvalidCertificate = false;
        StatusMessage = null;
        ErrorMessage = null;
    }

    [RelayCommand(CanExecute = nameof(CanSave))]
    private async Task SaveAsync(CancellationToken cancellationToken)
    {
        ErrorMessage = null;
        StatusMessage = null;
        if (!Uri.TryCreate(BaseAddress.Trim(), UriKind.Absolute, out var uri))
        {
            ErrorMessage = UiText.ServerAddressInvalid;
            return;
        }

        var profile = new ServerProfile(
            SelectedProfile?.Id ?? Guid.NewGuid(),
            Name.Trim(),
            EnsureTrailingSlash(uri),
            SelectedProfile?.CredentialId ?? $"audiobook-{Guid.NewGuid():N}",
            AllowInvalidCertificate);
        var validation = ServerProfileValidator.Validate(profile, IsDevelopmentBuild);
        if (validation.Count > 0)
        {
            ErrorMessage = string.Join(Environment.NewLine, validation);
            return;
        }

        try
        {
            await _profiles.SaveAsync(profile, cancellationToken).ConfigureAwait(false);
            if (!string.IsNullOrWhiteSpace(Token))
            {
                await _credentials.SetTokenAsync(profile.CredentialId, Token, cancellationToken).ConfigureAwait(false);
            }

            await _activeServer.SelectAsync(profile.Id, cancellationToken).ConfigureAwait(false);
            await _connection.ReconnectAsync(cancellationToken).ConfigureAwait(false);
            _dispatcher.Post(() =>
            {
                var old = Profiles.FirstOrDefault(item => item.Id == profile.Id);
                if (old is not null)
                {
                    Profiles.Remove(old);
                }

                Profiles.Add(profile);
                SelectedProfile = profile;
                Token = string.Empty;
                StatusMessage = UiText.ProfileSaved;
                ApplyConnection(_connection.Current);
            });
        }
        catch (Exception exception)
        {
            _dispatcher.Post(() => ErrorMessage = exception.Message);
        }
    }

    [RelayCommand]
    private async Task TestConnectionAsync(CancellationToken cancellationToken)
    {
        ErrorMessage = null;
        StatusMessage = UiText.TestingConnection;
        try
        {
            await _connection.ReconnectAsync(cancellationToken).ConfigureAwait(false);
            _dispatcher.Post(() =>
            {
                ApplyConnection(_connection.Current);
                StatusMessage = _connection.Current.Status is
                    Audiobook.Application.Models.ConnectionStatus.Online or
                    Audiobook.Application.Models.ConnectionStatus.Degraded
                    ? UiText.ConnectionTestCompleted
                    : null;
            });
        }
        catch (Exception exception)
        {
            _dispatcher.Post(() => ErrorMessage = exception.Message);
        }
    }

    public override void Dispose()
    {
        _connection.Changed -= OnConnectionChanged;
        base.Dispose();
    }

    private bool CanSave() =>
        !string.IsNullOrWhiteSpace(Name) &&
        !string.IsNullOrWhiteSpace(BaseAddress);

    private void ApplySelectedProfile()
    {
        if (SelectedProfile is null)
        {
            return;
        }

        Name = SelectedProfile.Name;
        BaseAddress = SelectedProfile.BaseUri.ToString();
        Token = string.Empty;
        AllowInvalidCertificate = SelectedProfile.AllowInvalidCertificate;
    }

    private void ApplyConnection(ConnectionSnapshot snapshot)
    {
        ConnectionStatus = snapshot.Status switch
        {
            Application.Models.ConnectionStatus.Connecting => UiText.StatusConnecting,
            Application.Models.ConnectionStatus.Online => UiText.StatusOnline,
            Application.Models.ConnectionStatus.Degraded => UiText.StatusDegraded,
            Application.Models.ConnectionStatus.Unauthorized => UiText.StatusUnauthorized,
            Application.Models.ConnectionStatus.Offline => UiText.StatusOffline,
            _ => UiText.StatusUnknown,
        };
        ErrorMessage = snapshot.Message;
        HealthComponents.Clear();
        if (snapshot.Health is null)
        {
            return;
        }

        foreach (var pair in snapshot.Health.Components.OrderBy(item => item.Key))
        {
            HealthComponents.Add(new HealthComponentRow(pair.Key, pair.Value.Status, pair.Value.Detail));
        }
    }

    private void OnConnectionChanged(object? sender, ConnectionSnapshot snapshot) =>
        _dispatcher.Post(() => ApplyConnection(snapshot));

    private static Uri EnsureTrailingSlash(Uri uri) =>
        uri.AbsolutePath.EndsWith("/", StringComparison.Ordinal)
            ? uri
            : new UriBuilder(uri) { Path = uri.AbsolutePath + "/" }.Uri;

#if DEBUG
    private const bool IsDevelopmentBuild = true;
#else
    private const bool IsDevelopmentBuild = false;
#endif
}

public sealed record HealthComponentRow(string Name, string Status, string Detail);
