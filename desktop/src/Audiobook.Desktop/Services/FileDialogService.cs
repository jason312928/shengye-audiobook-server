using Avalonia;
using Avalonia.Controls;
using Avalonia.Controls.ApplicationLifetimes;
using Avalonia.Platform.Storage;

namespace Audiobook.Desktop.Services;

public interface IFileDialogService
{
    Task<IStorageFile?> PickAsync(string title, IReadOnlyList<string> patterns);
    Task SaveAsync(string suggestedName, Func<Stream, CancellationToken, Task> write, CancellationToken cancellationToken);
    Task OpenUriAsync(Uri uri);
}

public sealed class FileDialogService : IFileDialogService
{
    public async Task<IStorageFile?> PickAsync(string title, IReadOnlyList<string> patterns)
    {
        var provider = GetTopLevel().StorageProvider;
        var files = await provider.OpenFilePickerAsync(new FilePickerOpenOptions
        {
            Title = title,
            AllowMultiple = false,
            FileTypeFilter =
            [
                new FilePickerFileType(title) { Patterns = patterns },
            ],
        });
        return files.FirstOrDefault();
    }

    public async Task SaveAsync(
        string suggestedName,
        Func<Stream, CancellationToken, Task> write,
        CancellationToken cancellationToken)
    {
        var file = await GetTopLevel().StorageProvider.SaveFilePickerAsync(new FilePickerSaveOptions
        {
            Title = "保存文件",
            SuggestedFileName = suggestedName,
        });
        if (file is null)
        {
            return;
        }

        await using var stream = await file.OpenWriteAsync();
        await write(stream, cancellationToken);
    }

    public Task OpenUriAsync(Uri uri) => GetTopLevel().Launcher.LaunchUriAsync(uri);

    private static TopLevel GetTopLevel()
    {
        var lifetime = Avalonia.Application.Current?.ApplicationLifetime;
        Control? root = lifetime switch
        {
            IClassicDesktopStyleApplicationLifetime desktop => desktop.MainWindow,
            ISingleViewApplicationLifetime single => single.MainView,
            _ => null,
        };
        return root is null
            ? throw new InvalidOperationException("应用界面尚未初始化。")
            : TopLevel.GetTopLevel(root) ?? throw new InvalidOperationException("无法访问当前窗口。\n");
    }
}
