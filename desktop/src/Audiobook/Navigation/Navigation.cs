namespace Audiobook.Desktop.Navigation;

public enum RouteKey
{
    Bookshelf,
    Book,
    CreateJob,
    Tasks,
    Job,
    SegmentReview,
    Voices,
    Models,
    Settings,
    Connections,
}

public sealed record Route(RouteKey Key, string? Id = null);

public interface IRouteViewModelFactory
{
    object Create(Route route);
}

public interface INavigationService
{
    object? Current { get; }
    Route? CurrentRoute { get; }
    bool CanGoBack { get; }
    event EventHandler? CurrentChanged;
    Task NavigateAsync(Route route, CancellationToken cancellationToken = default);
    Task GoBackAsync(CancellationToken cancellationToken = default);
    void Reset();
}

public sealed class NavigationService(IRouteViewModelFactory factory) : INavigationService
{
    private const int MaximumHistory = 20;
    private readonly Stack<Route> _history = new();

    public object? Current { get; private set; }
    public Route? CurrentRoute { get; private set; }
    public bool CanGoBack => _history.Count > 0;

    public event EventHandler? CurrentChanged;

    public Task NavigateAsync(Route route, CancellationToken cancellationToken = default)
    {
        cancellationToken.ThrowIfCancellationRequested();
        if (CurrentRoute is not null && CurrentRoute != route)
        {
            _history.Push(CurrentRoute);
            TrimHistory();
        }

        SetCurrent(route);
        return Task.CompletedTask;
    }

    public Task GoBackAsync(CancellationToken cancellationToken = default)
    {
        cancellationToken.ThrowIfCancellationRequested();
        if (_history.TryPop(out var route))
        {
            SetCurrent(route);
        }

        return Task.CompletedTask;
    }

    public void Reset()
    {
        _history.Clear();
        Current = null;
        CurrentRoute = null;
        CurrentChanged?.Invoke(this, EventArgs.Empty);
    }

    private void SetCurrent(Route route)
    {
        CurrentRoute = route;
        Current = factory.Create(route);
        CurrentChanged?.Invoke(this, EventArgs.Empty);
    }

    private void TrimHistory()
    {
        if (_history.Count <= MaximumHistory)
        {
            return;
        }

        var retained = _history.Take(MaximumHistory).Reverse().ToArray();
        _history.Clear();
        foreach (var item in retained)
        {
            _history.Push(item);
        }
    }
}
