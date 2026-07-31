using System.Linq;
using Avalonia.Controls;
using Avalonia.Input;
using Avalonia.Interactivity;
using Avalonia.VisualTree;

namespace Audiobook.Desktop.Views;

public sealed partial class MainView
{
    private const double ShellMargin = 0;
    private const double TitleBarHeight = 64;

    private Window? HostWindow => TopLevel.GetTopLevel(this) as Window;

    private void InitializeWindowChrome()
        => AddHandler(
            PointerPressedEvent,
            OnWindowChromePointerPressed,
            RoutingStrategies.Tunnel,
            handledEventsToo: true);

    private void OnWindowChromePointerPressed(object? sender, PointerPressedEventArgs e)
    {
        var point = e.GetCurrentPoint(this);
        var position = point.Position;
        if (!point.Properties.IsLeftButtonPressed ||
            position.Y < ShellMargin ||
            position.Y > ShellMargin + TitleBarHeight ||
            position.X < ShellMargin ||
            position.X > Bounds.Width - ShellMargin)
        {
            return;
        }

        if (e.Source is Control control &&
            (control is Button ||
             control is TextBox ||
             control.GetVisualAncestors().Any(ancestor => ancestor is Button or TextBox)))
        {
            return;
        }

        var window = HostWindow;
        if (window is null)
        {
            return;
        }

        if (e.ClickCount == 2)
        {
            window.WindowState = window.WindowState == WindowState.Maximized
                ? WindowState.Normal
                : WindowState.Maximized;
            e.Handled = true;
            return;
        }

        window.BeginMoveDrag(e);
    }

    private void OnCloseWindowClick(object? sender, Avalonia.Interactivity.RoutedEventArgs e)
        => HostWindow?.Close();

    private void OnMinimizeWindowClick(object? sender, Avalonia.Interactivity.RoutedEventArgs e)
    {
        if (HostWindow is { } window)
        {
            window.WindowState = WindowState.Minimized;
        }
    }

    private void OnMaximizeWindowClick(object? sender, Avalonia.Interactivity.RoutedEventArgs e)
    {
        if (HostWindow is { } window)
        {
            window.WindowState = window.WindowState == WindowState.Maximized
                ? WindowState.Normal
                : WindowState.Maximized;
        }
    }
}
