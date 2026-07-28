using Avalonia.Markup.Xaml;
using Avalonia.Controls;

namespace Audiobook.Desktop.Views;

public sealed partial class MainWindow : Window
{
    public MainWindow()
    {
        InitializeComponent();
    }

    private void InitializeComponent() => AvaloniaXamlLoader.Load(this);
}
