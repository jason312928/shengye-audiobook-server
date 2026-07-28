using Audiobook.Application.Abstractions;
using Audiobook.Desktop.Navigation;
using Audiobook.Desktop.Services;
using Audiobook.Desktop.ViewModels;
using Audiobook.Infrastructure;
using Audiobook.Infrastructure.Configuration;
using Microsoft.Extensions.DependencyInjection;
using Microsoft.Extensions.Hosting;
using Serilog;

namespace Audiobook.Desktop;

public static class Bootstrapper
{
    public static IHost BuildHost(string[] args)
    {
        var builder = Host.CreateApplicationBuilder(args);
        var directories = new ClientDataDirectories();
        Log.Logger = new LoggerConfiguration()
            .MinimumLevel.Information()
            .WriteTo.File(
                Path.Combine(directories.Logs, "desktop-.log"),
                rollingInterval: RollingInterval.Day,
                retainedFileCountLimit: 7,
                fileSizeLimitBytes: 15 * 1024 * 1024,
                rollOnFileSizeLimit: true)
            .CreateLogger();

        builder.Services.AddSerilog(dispose: true);
        builder.Services.AddSingleton(directories);
        builder.Services.AddSingleton<BundledBackendService>();
        builder.Services.AddHostedService(provider => provider.GetRequiredService<BundledBackendService>());
        builder.Services.AddAudiobookInfrastructure(directories.Root);
        builder.Services.AddSingleton<INavigationService, NavigationService>();
        builder.Services.AddSingleton<IFileDialogService, FileDialogService>();
        builder.Services.AddSingleton<MainViewModel>();
        builder.Services.AddTransient<BookshelfViewModel>();
        builder.Services.AddTransient<BookEditorViewModel>();
        builder.Services.AddTransient<CreateJobViewModel>();
        builder.Services.AddTransient<TaskListViewModel>();
        builder.Services.AddTransient<JobDetailViewModel>();
        builder.Services.AddTransient<SegmentReviewViewModel>();
        builder.Services.AddTransient<VoicesViewModel>();
        builder.Services.AddTransient<ModelsViewModel>();
        builder.Services.AddTransient<SettingsViewModel>();
        builder.Services.AddTransient<ConnectionsViewModel>();
        builder.Services.AddSingleton<IUiDispatcher, AvaloniaUiDispatcher>();
        builder.Services.AddSingleton<IRouteViewModelFactory, RouteViewModelFactory>();
        return builder.Build();
    }
}

public sealed class RouteViewModelFactory(IServiceProvider services) : IRouteViewModelFactory
{
    public object Create(Route route)
    {
        object viewModel = route.Key switch
        {
        RouteKey.Bookshelf => services.GetRequiredService<BookshelfViewModel>(),
        RouteKey.Book => services.GetRequiredService<BookEditorViewModel>(),
        RouteKey.CreateJob => services.GetRequiredService<CreateJobViewModel>(),
        RouteKey.Tasks => services.GetRequiredService<TaskListViewModel>(),
        RouteKey.Job => services.GetRequiredService<JobDetailViewModel>(),
        RouteKey.SegmentReview => services.GetRequiredService<SegmentReviewViewModel>(),
        RouteKey.Voices => services.GetRequiredService<VoicesViewModel>(),
        RouteKey.Models => services.GetRequiredService<ModelsViewModel>(),
        RouteKey.Settings => services.GetRequiredService<SettingsViewModel>(),
        RouteKey.Connections => services.GetRequiredService<ConnectionsViewModel>(),
        _ => throw new ArgumentOutOfRangeException(nameof(route)),
        };
        if (viewModel is IRouteAware aware)
        {
            aware.SetRoute(route);
        }
        return viewModel;
    }
}
