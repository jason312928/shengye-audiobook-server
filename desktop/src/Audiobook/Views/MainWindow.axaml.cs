using System.Runtime.InteropServices;
using Avalonia.Markup.Xaml;
using Avalonia.Controls;
using Avalonia.Platform;

namespace Audiobook.Desktop.Views;

public sealed partial class MainWindow : Window
{
    public MainWindow()
    {
        InitializeComponent();
        Opened += (_, _) => ApplyWindowsChrome();
        SizeChanged += (_, _) => ApplyWindowsChrome();
    }

    private void InitializeComponent() => AvaloniaXamlLoader.Load(this);

    private void ApplyWindowsChrome()
    {
        if (!OperatingSystem.IsWindows() ||
            this.TryGetPlatformHandle()?.Handle is not { } handle ||
            handle == IntPtr.Zero)
        {
            return;
        }

        // Let DWM clip the Acrylic backdrop to the window and draw its native
        // translucent shadow instead of reserving an Acrylic-filled shadow margin.
        var cornerPreference = 1; // DWMWCP_DONOTROUND; SetWindowRgn owns the exact radius.
        _ = DwmSetWindowAttribute(
            handle,
            33, // DWMWA_WINDOW_CORNER_PREFERENCE
            ref cornerPreference,
            sizeof(int));

        var borderColor = 0xFFFFFFFEu; // DWMWA_COLOR_NONE
        _ = DwmSetWindowAttribute(
            handle,
            34, // DWMWA_BORDER_COLOR
            ref borderColor,
            sizeof(uint));

        ApplyRoundedWindowRegion(handle);
    }

    private void ApplyRoundedWindowRegion(IntPtr handle)
    {
        var scaling = RenderScaling;
        var width = (int)Math.Ceiling(ClientSize.Width * scaling);
        var height = (int)Math.Ceiling(ClientSize.Height * scaling);
        if (width <= 0 || height <= 0)
        {
            return;
        }

        var region = WindowState == WindowState.Maximized
            ? CreateRectRgn(0, 0, width + 1, height + 1)
            : CreateRoundRectRgn(
                0,
                0,
                width + 1,
                height + 1,
                (int)Math.Round(48 * scaling),
                (int)Math.Round(48 * scaling));

        if (region == IntPtr.Zero || SetWindowRgn(handle, region, true) != 0)
        {
            if (region != IntPtr.Zero)
            {
                _ = DeleteObject(region);
            }
        }
    }

    [DllImport("dwmapi.dll")]
    private static extern int DwmSetWindowAttribute(
        IntPtr window,
        int attribute,
        ref int value,
        int valueSize);

    [DllImport("dwmapi.dll")]
    private static extern int DwmSetWindowAttribute(
        IntPtr window,
        int attribute,
        ref uint value,
        int valueSize);

    [DllImport("gdi32.dll")]
    private static extern IntPtr CreateRoundRectRgn(
        int left,
        int top,
        int right,
        int bottom,
        int width,
        int height);

    [DllImport("gdi32.dll")]
    private static extern IntPtr CreateRectRgn(
        int left,
        int top,
        int right,
        int bottom);

    [DllImport("user32.dll")]
    private static extern int SetWindowRgn(
        IntPtr window,
        IntPtr region,
        bool redraw);

    [DllImport("gdi32.dll")]
    private static extern bool DeleteObject(IntPtr handle);
}
