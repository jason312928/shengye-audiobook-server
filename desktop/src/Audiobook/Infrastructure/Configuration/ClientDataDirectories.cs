namespace Audiobook.Infrastructure.Configuration;

public sealed class ClientDataDirectories
{
    public ClientDataDirectories(string? rootOverride = null)
    {
        Root = rootOverride ?? ResolveRoot();
        Logs = Path.Combine(Root, "logs");
        Cache = Path.Combine(Root, "cache");
        DownloadState = Path.Combine(Root, "downloads-state");
        SettingsFile = Path.Combine(Root, "settings.json");

        Directory.CreateDirectory(Root);
        Directory.CreateDirectory(Logs);
        Directory.CreateDirectory(Cache);
        Directory.CreateDirectory(DownloadState);
    }

    public string Root { get; }
    public string Logs { get; }
    public string Cache { get; }
    public string DownloadState { get; }
    public string SettingsFile { get; }

    private static string ResolveRoot()
    {
        if (OperatingSystem.IsMacOS())
        {
            return Path.Combine(
                Environment.GetFolderPath(Environment.SpecialFolder.UserProfile),
                "Library",
                "Application Support",
                "Audiobook");
        }

        if (OperatingSystem.IsLinux())
        {
            var xdg = Environment.GetEnvironmentVariable("XDG_CONFIG_HOME");
            return Path.Combine(
                string.IsNullOrWhiteSpace(xdg)
                    ? Path.Combine(Environment.GetFolderPath(Environment.SpecialFolder.UserProfile), ".config")
                    : xdg,
                "Audiobook");
        }

        return Path.Combine(
            Environment.GetFolderPath(Environment.SpecialFolder.LocalApplicationData),
            "Audiobook");
    }
}
