namespace Audiobook.Application.Models;

public enum PlaybackStatus
{
    Stopped,
    Loading,
    Playing,
    Paused,
    Failed,
}

public sealed record PlaybackState(
    PlaybackStatus Status,
    string? SegmentId,
    TimeSpan Position,
    TimeSpan Duration,
    double Volume,
    string? ErrorMessage);

public sealed record TaskSnapshot(
    DateTimeOffset CapturedAt,
    IReadOnlyList<string> ActiveJobIds);
