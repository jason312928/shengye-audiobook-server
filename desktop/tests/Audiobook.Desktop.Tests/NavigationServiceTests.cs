using Audiobook.Desktop.Navigation;

namespace Audiobook.Desktop.Tests;

public sealed class NavigationServiceTests
{
    [Fact]
    public async Task StoresStableRoutesAndSupportsBackNavigation()
    {
        var navigation = new NavigationService(new RouteFactory());

        var cancellationToken = CancellationToken.None;
        await navigation.NavigateAsync(new Route(RouteKey.Bookshelf), cancellationToken);
        await navigation.NavigateAsync(new Route(RouteKey.Book, "book-42"), cancellationToken);
        await navigation.GoBackAsync(cancellationToken);

        Assert.Equal(new Route(RouteKey.Bookshelf), navigation.CurrentRoute);
        Assert.False(navigation.CanGoBack);
    }

    private sealed class RouteFactory : IRouteViewModelFactory
    {
        public object Create(Route route) => route;
    }
}
