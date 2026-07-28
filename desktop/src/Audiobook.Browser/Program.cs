using Avalonia;
using Avalonia.Browser;
using Audiobook.Desktop;
using Microsoft.Extensions.Hosting;

namespace Audiobook.Browser;

internal static partial class Program
{
    private static IHost? _host;

    private static async Task Main(string[] args)
    {
        var pageUri = args.Length > 0 && Uri.TryCreate(args[0], UriKind.Absolute, out var parsed)
            ? parsed
            : throw new InvalidOperationException("The browser host URL was not supplied by the Avalonia template bootstrapper.");
        var origin = new Uri(pageUri.GetLeftPart(UriPartial.Authority), UriKind.Absolute);

        _host = BrowserBootstrapper.BuildHost(origin);
        await _host.StartAsync();
        App.Services = _host.Services;
        await BuildAvaloniaApp().StartBrowserAppAsync("out");
    }

    public static AppBuilder BuildAvaloniaApp() =>
        AppBuilder.Configure<App>()
            .WithInterFont();
}
