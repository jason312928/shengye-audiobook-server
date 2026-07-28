using System.Text.Json.Serialization;

namespace Audiobook.Infrastructure.Api;

internal sealed record HealthComponentDto(
    [property: JsonPropertyName("status")] string Status,
    [property: JsonPropertyName("detail")] string Detail);

internal sealed record HealthResponseDto(
    [property: JsonPropertyName("status")] string Status,
    [property: JsonPropertyName("components")] Dictionary<string, HealthComponentDto> Components);

internal sealed record VersionResponseDto(
    [property: JsonPropertyName("server_version")] string ServerVersion,
    [property: JsonPropertyName("api_version")] int ApiVersion,
    [property: JsonPropertyName("minimum_desktop_version")] string MinimumDesktopVersion,
    [property: JsonPropertyName("capabilities")] HashSet<string> Capabilities);

internal sealed record ErrorResponseDto(
    [property: JsonPropertyName("code")] string? Code,
    [property: JsonPropertyName("detail")] string? Detail,
    [property: JsonPropertyName("request_id")] string? RequestId);

internal sealed record SegmentTextRequestDto(
    [property: JsonPropertyName("text")] string Text);

internal sealed record CommandResponseDto(
    [property: JsonPropertyName("status")] string? Status,
    [property: JsonPropertyName("restart_required")] bool? RestartRequired);
