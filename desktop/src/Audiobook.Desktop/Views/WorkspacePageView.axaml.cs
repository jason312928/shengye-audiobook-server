using Avalonia.Controls;
using Avalonia.Markup.Xaml;

namespace Audiobook.Desktop.Views;

public sealed partial class WorkspacePageView : UserControl
{
    public WorkspacePageView()
    {
        InitializeComponent();
    }

    private void InitializeComponent() => AvaloniaXamlLoader.Load(this);
}
