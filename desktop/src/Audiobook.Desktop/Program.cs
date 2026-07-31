using Avalonia;
using Audiobook.Infrastructure.Configuration;
using LiquidGlassAvaloniaUI;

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
            .UseLiquidGlassPerformanceDefaults()
            .WithInterFont()
            .LogToTrace();
}
