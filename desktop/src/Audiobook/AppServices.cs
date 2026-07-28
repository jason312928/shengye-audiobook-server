using System.Net.Security;
using Audiobook.Application.Abstractions;
using Audiobook.Desktop.Navigation;
using Audiobook.Desktop.Services;
using Audiobook.Desktop.ViewModels;
using Audiobook.Infrastructure.Api;
using Audiobook.Infrastructure.Authentication;
using Audiobook.Infrastructure.Configuration;
using Audiobook.Infrastructure.Services;

namespace Audiobook.Desktop;

public sealed class AppServices : IAsyncDisposable
{
    private readonly HttpClient _httpClient;

    private AppServices(
        IServerProfileService profiles,
        ICredentialStore credentials,
        ClientDataDirectories? directories)
    {
        DataDirectories = directories;
        var activeServer = new ActiveServerContext(profiles);
        _httpClient = CreateHttpClient(activeServer, credentials);
        var api = new AudiobookApiClient(_httpClient, activeServer);
        var connection = new BackendConnectionService(api, activeServer);
        var dispatcher = new AvaloniaUiDispatcher();
        var files = new FileDialogService();

        RouteViewModelFactory? factory = null;
        var navigation = new NavigationService(new DeferredRouteFactory(route => factory!.Create(route)));
        factory = new RouteViewModelFactory(
            navigation,
            api,
            profiles,
            credentials,
            activeServer,
            connection,
            dispatcher,
            files);

        Connection = connection;
        MainViewModel = new MainViewModel(navigation, connection, activeServer, dispatcher);
    }

    public ClientDataDirectories? DataDirectories { get; }
    public MainViewModel MainViewModel { get; }
    public BackendConnectionService Connection { get; }

    public static AppServices CreateDesktop(ClientDataDirectories directories) =>
        new(new ServerProfileService(directories), new PlatformCredentialStore(), directories);

    public static AppServices CreateBrowser(
        IServerProfileService profiles,
        ICredentialStore credentials) =>
        new(profiles, credentials, null);

    public Task StartAsync(CancellationToken cancellationToken = default) =>
        Connection.StartAsync(cancellationToken);

    public async ValueTask DisposeAsync()
    {
        MainViewModel.Dispose();
        await Connection.DisposeAsync().ConfigureAwait(false);
        _httpClient.Dispose();
    }

    private static HttpClient CreateHttpClient(
        IActiveServerContext activeServer,
        ICredentialStore credentials)
    {
        var primary = new HttpClientHandler();
        if (!OperatingSystem.IsBrowser())
        {
            primary.ServerCertificateCustomValidationCallback = (request, _, _, errors) =>
                errors == SslPolicyErrors.None ||
                (DevelopmentCertificateMode.Enabled &&
                 request.Options.TryGetValue(ApiRequestOptions.AllowInvalidCertificate, out var allowed) &&
                 allowed);
        }
        var logging = new StructuredLoggingHandler { InnerHandler = primary };
        var requestId = new RequestIdHandler { InnerHandler = logging };
        var bearer = new BearerTokenHandler(activeServer, credentials) { InnerHandler = requestId };
        var identity = new ClientIdentityHandler { InnerHandler = bearer };
        var profile = new ServerProfileHandler(activeServer) { InnerHandler = identity };
        return new HttpClient(profile) { Timeout = Timeout.InfiniteTimeSpan };
    }
}

internal sealed class DeferredRouteFactory(Func<Route, object> create) : IRouteViewModelFactory
{
    public object Create(Route route) => create(route);
}

internal sealed class RouteViewModelFactory(
    INavigationService navigation,
    IAudiobookApiClient api,
    IServerProfileService profiles,
    ICredentialStore credentials,
    IActiveServerContext activeServer,
    IBackendConnectionService connection,
    IUiDispatcher dispatcher,
    IFileDialogService files)
{
    public object Create(Route route)
    {
        object viewModel = route.Key switch
        {
            RouteKey.Bookshelf => new BookshelfViewModel(api, navigation, dispatcher, files),
            RouteKey.Book => new BookEditorViewModel(api, navigation, dispatcher),
            RouteKey.CreateJob => new CreateJobViewModel(api, navigation, dispatcher),
            RouteKey.Tasks => new TaskListViewModel(api, navigation, dispatcher),
            RouteKey.Job => new JobDetailViewModel(api, navigation, dispatcher, files),
            RouteKey.SegmentReview => new SegmentReviewViewModel(api, navigation, dispatcher, files),
            RouteKey.Voices => new VoicesViewModel(api, navigation, dispatcher, files),
            RouteKey.Models => new ModelsViewModel(api, navigation, dispatcher),
            RouteKey.Settings => new SettingsViewModel(api, navigation, dispatcher),
            RouteKey.Connections => new ConnectionsViewModel(
                profiles,
                credentials,
                activeServer,
                connection,
                dispatcher),
            _ => throw new ArgumentOutOfRangeException(nameof(route)),
        };
        if (viewModel is IRouteAware aware)
        {
            aware.SetRoute(route);
        }

        return viewModel;
    }
}
