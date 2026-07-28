using Avalonia.Controls;
using Avalonia.Controls.Templates;
using Audiobook.Desktop.ViewModels;
using Audiobook.Desktop.Views;
using Audiobook.Application.Localization;

namespace Audiobook.Desktop;

public sealed class ViewLocator : IDataTemplate
{
    public Control? Build(object? parameter) => parameter switch
    {
        ConnectionsViewModel => new ConnectionsView(),
        BookshelfViewModel => new BookshelfView(),
        BookEditorViewModel => new BookEditorView(),
        CreateJobViewModel => new CreateJobView(),
        TaskListViewModel => new TaskListView(),
        JobDetailViewModel => new JobDetailView(),
        VoicesViewModel => new VoicesView(),
        ModelsViewModel => new ModelsView(),
        SettingsViewModel => new SettingsView(),
        _ => new TextBlock { Text = UiText.PageUnavailable },
    };

    public bool Match(object? data) => data is ViewModelBase;
}
