using Avalonia;
using Avalonia.Browser;
using Audiobook.Desktop;

namespace Audiobook.Browser;

internal static partial class Program
{
    private static AppServices? _services;

    private static async Task Main(string[] args)
    {
        var pageUri = args.Length > 0 && Uri.TryCreate(args[0], UriKind.Absolute, out var parsed)
            ? parsed
            : throw new InvalidOperationException("The browser host URL was not supplied by the Avalonia template bootstrapper.");
        var origin = new Uri(pageUri.GetLeftPart(UriPartial.Authority), UriKind.Absolute);

        _services = BrowserBootstrapper.Build(origin);
        await _services.StartAsync();
        App.Services = _services;
        await BuildAvaloniaApp().StartBrowserAppAsync("out");
    }

    public static AppBuilder BuildAvaloniaApp() =>
        AppBuilder.Configure<App>()
            .WithInterFont();
}
