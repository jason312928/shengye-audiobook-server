namespace Audiobook.Application.Models;

public abstract record ApiError
{
    public sealed record Unauthorized : ApiError;
    public sealed record Forbidden : ApiError;
    public sealed record NotFound(string Message) : ApiError;
    public sealed record Conflict(string Message) : ApiError;
    public sealed record Validation(string Message) : ApiError;
    public sealed record Offline(string Message) : ApiError;
    public sealed record Server(string Message, string? RequestId) : ApiError;
}

public sealed record ApiResult<T>(T? Value, ApiError? Error)
{
    public bool IsSuccess => Error is null;

    public static ApiResult<T> Success(T value) => new(value, null);

    public static ApiResult<T> Failure(ApiError error) => new(default, error);
}

public sealed record HealthComponent(string Status, string Detail);

public sealed record HealthSnapshot(
    string Status,
    IReadOnlyDictionary<string, HealthComponent> Components);

public sealed record ServerVersion(
    string ServerVersionValue,
    int ApiVersion,
    string MinimumDesktopVersion,
    IReadOnlySet<string> Capabilities);

public enum ConnectionStatus
{
    Unknown,
    Connecting,
    Online,
    Degraded,
    Unauthorized,
    Offline,
}

public sealed record ConnectionSnapshot(
    ConnectionStatus Status,
    ServerProfile? Profile,
    HealthSnapshot? Health,
    string? Message,
    DateTimeOffset CheckedAt);
