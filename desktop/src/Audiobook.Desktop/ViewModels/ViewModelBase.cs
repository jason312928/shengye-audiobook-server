using CommunityToolkit.Mvvm.ComponentModel;
using CommunityToolkit.Mvvm.Input;

namespace Audiobook.Desktop.ViewModels;

public abstract partial class ViewModelBase : ObservableObject, IDisposable
{
    private CancellationTokenSource _lifetime = new();

    [ObservableProperty]
    private bool _isLoading;

    [ObservableProperty]
    private bool _isRefreshing;

    [ObservableProperty]
    private string? _errorMessage;

    protected CancellationToken LifetimeToken => _lifetime.Token;

    [RelayCommand]
    protected virtual Task LoadAsync(CancellationToken cancellationToken) => Task.CompletedTask;

    [RelayCommand]
    protected virtual Task RefreshAsync(CancellationToken cancellationToken) => Task.CompletedTask;

    public virtual void Dispose()
    {
        _lifetime.Cancel();
        _lifetime.Dispose();
        _lifetime = new CancellationTokenSource();
        GC.SuppressFinalize(this);
    }
}
