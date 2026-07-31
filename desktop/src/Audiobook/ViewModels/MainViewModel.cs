using Audiobook.Application.Abstractions;
using Audiobook.Application.Localization;
using Audiobook.Application.Models;
using Audiobook.Desktop.Navigation;
using CommunityToolkit.Mvvm.ComponentModel;
using CommunityToolkit.Mvvm.Input;

namespace Audiobook.Desktop.ViewModels;

public sealed partial class MainViewModel : ObservableObject, IDisposable
{
    private readonly INavigationService _navigation;
    private readonly IBackendConnectionService _connection;
    private readonly IActiveServerContext _activeServer;
    private readonly IUiDispatcher _dispatcher;

    [ObservableProperty]
    private object? _currentPage;

    [ObservableProperty]
    private string _serverName = UiText.ServerNotSelected;

    [ObservableProperty]
    private string _connectionStatus = UiText.StatusUnknown;

    [ObservableProperty]
    private string _pageTitle = UiText.Bookshelf;

    [ObservableProperty]
    private string? _statusMessage;

    public MainViewModel(
        INavigationService navigation,
        IBackendConnectionService connection,
        IActiveServerContext activeServer,
        IUiDispatcher dispatcher)
    {
        _navigation = navigation;
        _connection = connection;
        _activeServer = activeServer;
        _dispatcher = dispatcher;
        _navigation.CurrentChanged += OnNavigationChanged;
        _connection.Changed += OnConnectionChanged;
        _activeServer.CurrentChanged += OnActiveServerChanged;
    }

    public bool CanGoBack => _navigation.CanGoBack;
    public bool IsBookshelfActive => IsActive(RouteKey.Bookshelf);
    public bool IsCreateJobActive => IsActive(RouteKey.CreateJob);
    public bool IsTasksActive => IsActive(RouteKey.Tasks);
    public bool IsVoicesActive => IsActive(RouteKey.Voices);
    public bool IsModelsActive => IsActive(RouteKey.Models);
    public bool IsSettingsActive => IsActive(RouteKey.Settings);
    public bool IsConnectionsActive => IsActive(RouteKey.Connections);

    public async Task InitializeAsync(CancellationToken cancellationToken = default)
    {
        await _activeServer.ReloadAsync(cancellationToken).ConfigureAwait(false);
        await _navigation.NavigateAsync(new Route(RouteKey.Bookshelf), cancellationToken).ConfigureAwait(false);
        _dispatcher.Post(() => ApplyConnection(_connection.Current));
    }

    [RelayCommand]
    private Task ShowBookshelfAsync() => NavigateAsync(RouteKey.Bookshelf);

    [RelayCommand]
    private Task ShowCreateJobAsync() => NavigateAsync(RouteKey.CreateJob);

    [RelayCommand]
    private Task ShowTasksAsync() => NavigateAsync(RouteKey.Tasks);

    [RelayCommand]
    private Task ShowVoicesAsync() => NavigateAsync(RouteKey.Voices);

    [RelayCommand]
    private Task ShowModelsAsync() => NavigateAsync(RouteKey.Models);

    [RelayCommand]
    private Task ShowSettingsAsync() => NavigateAsync(RouteKey.Settings);

    [RelayCommand]
    private Task ShowConnectionsAsync() => NavigateAsync(RouteKey.Connections);

    [RelayCommand]
    private Task GoBackAsync() => _navigation.GoBackAsync();

    [RelayCommand]
    private Task ReconnectAsync() => _connection.ReconnectAsync();

    [RelayCommand]
    private void RefreshCurrentPage()
    {
        if (CurrentPage is ViewModelBase viewModel && viewModel.RefreshCommand.CanExecute(null))
        {
            viewModel.RefreshCommand.Execute(null);
        }
    }

    public void Dispose()
    {
        _navigation.CurrentChanged -= OnNavigationChanged;
        _connection.Changed -= OnConnectionChanged;
        _activeServer.CurrentChanged -= OnActiveServerChanged;
        if (CurrentPage is IDisposable disposable)
        {
            disposable.Dispose();
        }

        GC.SuppressFinalize(this);
    }

    private Task NavigateAsync(RouteKey key) => _navigation.NavigateAsync(new Route(key));

    private void OnNavigationChanged(object? sender, EventArgs eventArgs) =>
        _dispatcher.Post(() =>
        {
            if (CurrentPage is IDisposable disposable)
            {
                disposable.Dispose();
            }

            CurrentPage = _navigation.Current;
            PageTitle = _navigation.CurrentRoute?.Key switch
            {
                RouteKey.Bookshelf => UiText.Bookshelf,
                RouteKey.Book => UiText.EditBook,
                RouteKey.CreateJob => UiText.CreateJob,
                RouteKey.Tasks => UiText.Tasks,
                RouteKey.Job => UiText.JobDetail,
                RouteKey.SegmentReview => UiText.SegmentReview,
                RouteKey.Voices => UiText.Voices,
                RouteKey.Models => UiText.Models,
                RouteKey.Settings => UiText.Settings,
                RouteKey.Connections => UiText.ServerConnections,
                _ => UiText.AppName,
            };
            OnPropertyChanged(nameof(CanGoBack));
            OnPropertyChanged(nameof(IsBookshelfActive));
            OnPropertyChanged(nameof(IsCreateJobActive));
            OnPropertyChanged(nameof(IsTasksActive));
            OnPropertyChanged(nameof(IsVoicesActive));
            OnPropertyChanged(nameof(IsModelsActive));
            OnPropertyChanged(nameof(IsSettingsActive));
            OnPropertyChanged(nameof(IsConnectionsActive));
            if (CurrentPage is ViewModelBase viewModel)
            {
                viewModel.LoadCommand.Execute(null);
            }
        });

    private void OnConnectionChanged(object? sender, ConnectionSnapshot snapshot) =>
        _dispatcher.Post(() => ApplyConnection(snapshot));

    private void OnActiveServerChanged(object? sender, ServerProfile? profile) =>
        _dispatcher.Post(() => ServerName = profile?.Name ?? UiText.ServerNotSelected);

    private void ApplyConnection(ConnectionSnapshot snapshot)
    {
        ServerName = snapshot.Profile?.Name ?? _activeServer.Current?.Name ?? UiText.ServerNotSelected;
        ConnectionStatus = snapshot.Status switch
        {
            Application.Models.ConnectionStatus.Connecting => UiText.StatusConnecting,
            Application.Models.ConnectionStatus.Online => UiText.StatusOnline,
            Application.Models.ConnectionStatus.Degraded => UiText.StatusDegraded,
            Application.Models.ConnectionStatus.Unauthorized => UiText.StatusUnauthorized,
            Application.Models.ConnectionStatus.Offline => UiText.StatusOffline,
            _ => UiText.StatusUnknown,
        };
        StatusMessage = snapshot.Message;
    }

    private bool IsActive(RouteKey key) => _navigation.CurrentRoute?.Key == key;
}
