using Avalonia.Controls;
using Avalonia.Markup.Xaml;

namespace Audiobook.Desktop.Views;

public sealed partial class ConnectionsView : UserControl
{
    public ConnectionsView()
    {
        InitializeComponent();
    }

    private void InitializeComponent() => AvaloniaXamlLoader.Load(this);
}
