using Avalonia.Controls;

namespace Audiobook.Desktop.Views;

public sealed partial class BookshelfView : UserControl { public BookshelfView() => InitializeComponent(); }
public sealed partial class BookEditorView : UserControl { public BookEditorView() => InitializeComponent(); }
public sealed partial class CreateJobView : UserControl { public CreateJobView() => InitializeComponent(); }
public sealed partial class TaskListView : UserControl { public TaskListView() => InitializeComponent(); }
public sealed partial class JobDetailView : UserControl { public JobDetailView() => InitializeComponent(); }
public sealed partial class VoicesView : UserControl { public VoicesView() => InitializeComponent(); }
public sealed partial class ModelsView : UserControl { public ModelsView() => InitializeComponent(); }
public sealed partial class SettingsView : UserControl { public SettingsView() => InitializeComponent(); }
public sealed partial class MainView : UserControl
{
    public MainView()
    {
        InitializeComponent();
        InitializeWindowChrome();
    }
}
