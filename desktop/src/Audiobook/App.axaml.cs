using Avalonia;
using Avalonia.Controls.ApplicationLifetimes;
using Avalonia.Markup.Xaml;
using System.Diagnostics;
using Audiobook.Desktop.ViewModels;
using Audiobook.Desktop.Views;

namespace Audiobook.Desktop;

public sealed partial class App : Avalonia.Application
{
    public static AppServices Services { get; set; } = null!;

    public override void Initialize() => AvaloniaXamlLoader.Load(this);

    public override void OnFrameworkInitializationCompleted()
    {
        MainViewModel? viewModel = null;
        if (ApplicationLifetime is IClassicDesktopStyleApplicationLifetime desktop)
        {
            viewModel = Services.MainViewModel;
            desktop.MainWindow = new MainWindow { DataContext = viewModel };
            desktop.Exit += (_, _) => viewModel.Dispose();
        }
        else if (ApplicationLifetime is ISingleViewApplicationLifetime singleView)
        {
            viewModel = Services.MainViewModel;
            singleView.MainView = new MainView { DataContext = viewModel };
        }

        base.OnFrameworkInitializationCompleted();
        if (viewModel is not null)
        {
            _ = StartAsync(viewModel);
        }
    }

    private static async Task StartAsync(MainViewModel viewModel)
    {
        try
        {
            await Services.StartAsync().ConfigureAwait(true);
            await viewModel.InitializeAsync().ConfigureAwait(true);
        }
        catch (Exception exception)
        {
            Trace.TraceError("应用初始化失败: {0}", exception);
        }
    }
}
