using Avalonia;
using Audiobook.Infrastructure.Configuration;

namespace Audiobook.Desktop;

internal static class Program
{
    [STAThread]
    public static void Main(string[] args)
    {
        var directories = new ClientDataDirectories();
        var services = AppServices.CreateDesktop(directories);
        using var backend = new BundledBackendService(directories);
        backend.Start();
        services.StartAsync().GetAwaiter().GetResult();
        App.Services = services;

        try
        {
            BuildAvaloniaApp().StartWithClassicDesktopLifetime(args);
        }
        finally
        {
            backend.StopAsync().GetAwaiter().GetResult();
            services.DisposeAsync().AsTask().GetAwaiter().GetResult();
        }
    }

    public static AppBuilder BuildAvaloniaApp() =>
        AppBuilder.Configure<App>()
            .UsePlatformDetect()
            .WithInterFont()
            .LogToTrace();
}
