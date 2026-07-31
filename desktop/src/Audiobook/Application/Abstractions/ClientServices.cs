using Audiobook.Application.Models;

namespace Audiobook.Application.Abstractions;

public interface IServerProfileService
{
    Guid? CurrentProfileId { get; }
    Task<IReadOnlyList<ServerProfile>> GetProfilesAsync(CancellationToken cancellationToken = default);
    Task SaveAsync(ServerProfile profile, CancellationToken cancellationToken = default);
    Task DeleteAsync(Guid profileId, CancellationToken cancellationToken = default);
    Task SetCurrentAsync(Guid profileId, CancellationToken cancellationToken = default);
}

public interface ICredentialStore
{
    Task<string?> GetTokenAsync(string credentialId, CancellationToken cancellationToken);
    Task SetTokenAsync(string credentialId, string token, CancellationToken cancellationToken);
    Task DeleteTokenAsync(string credentialId, CancellationToken cancellationToken);
}

public sealed class CredentialStoreUnavailableException(string message, Exception? innerException = null)
    : Exception(message, innerException);

public interface IActiveServerContext
{
    ServerProfile? Current { get; }
    event EventHandler<ServerProfile?>? CurrentChanged;
    Task SelectAsync(Guid profileId, CancellationToken cancellationToken = default);
    Task ReloadAsync(CancellationToken cancellationToken = default);
}

public interface IAudiobookApiClient
{
    Task<ApiResult<HealthSnapshot>> GetHealthAsync(CancellationToken cancellationToken = default);
    Task<ApiResult<ServerVersion>> GetVersionAsync(CancellationToken cancellationToken = default);
    Task<ApiResult<IReadOnlyList<BookshelfBook>>> GetBookshelfAsync(CancellationToken cancellationToken = default);
    Task<ApiResult<BookshelfBookDetail>> GetBookAsync(string id, CancellationToken cancellationToken = default);
    Task<ApiResult<BookshelfBook>> AddBookAsync(Stream content, string fileName, CancellationToken cancellationToken = default);
    Task<ApiResult<BookshelfBookDetail>> UpdateBookAsync(string id, BookUpdateRequest update, CancellationToken cancellationToken = default);
    Task<ApiResult<bool>> DeleteBookAsync(string id, CancellationToken cancellationToken = default);
    Task<ApiResult<JobDetail>> CreateJobFromBookAsync(string id, string title, string author, string language, GenerationOptions options, CancellationToken cancellationToken = default);
    Task<ApiResult<IReadOnlyList<JobSummary>>> GetJobsAsync(CancellationToken cancellationToken = default);
    Task<ApiResult<JobDetail>> GetJobAsync(string id, CancellationToken cancellationToken = default);
    Task<ApiResult<bool>> RunJobActionAsync(string id, string action, CancellationToken cancellationToken = default);
    Task<ApiResult<bool>> DeleteJobAsync(string id, CancellationToken cancellationToken = default);
    Task<ApiResult<ReviewPage>> GetReviewAsync(string jobId, int page, int pageSize, string view, CancellationToken cancellationToken = default);
    Task<ApiResult<bool>> RegenerateSegmentAsync(string id, string text, CancellationToken cancellationToken = default);
    Task<ApiResult<bool>> AcceptSegmentAsync(string id, CancellationToken cancellationToken = default);
    Task<ApiResult<bool>> ReopenSegmentAsync(string id, CancellationToken cancellationToken = default);
    Task<ApiResult<VoicesResponse>> GetVoicesAsync(CancellationToken cancellationToken = default);
    Task<ApiResult<bool>> CreateVoiceAsync(Stream content, string fileName, string name, string referenceText, CancellationToken cancellationToken = default);
    Task<ApiResult<bool>> DeleteVoiceAsync(string id, CancellationToken cancellationToken = default);
    Task<ApiResult<RuntimeSettings>> GetRuntimeSettingsAsync(CancellationToken cancellationToken = default);
    Task<ApiResult<RuntimeSettings>> UpdateRuntimeSettingsAsync(RuntimeSettingsUpdate update, CancellationToken cancellationToken = default);
    Task<ApiResult<ModelProfilesResponse>> GetModelProfilesAsync(CancellationToken cancellationToken = default);
    Task<ApiResult<ModelProfile>> CreateModelProfileAsync(ModelProfileInput profile, CancellationToken cancellationToken = default);
    Task<ApiResult<ModelProfile>> UpdateModelProfileAsync(string id, ModelProfileInput profile, CancellationToken cancellationToken = default);
    Task<ApiResult<bool>> DeleteModelProfileAsync(string id, CancellationToken cancellationToken = default);
    Task<ApiResult<bool>> ApplyModelProfileAsync(string id, CancellationToken cancellationToken = default);
    Task<ApiResult<bool>> DownloadResourceAsync(string path, Stream destination, CancellationToken cancellationToken = default);
    Uri GetResourceUri(string path);
}

public interface IBackendConnectionService
{
    ConnectionSnapshot Current { get; }
    event EventHandler<ConnectionSnapshot>? Changed;
    Task ReconnectAsync(CancellationToken cancellationToken = default);
}

public interface ITaskMonitorService
{
    IObservable<TaskSnapshot> Snapshots { get; }
    IDisposable WatchJob(string jobId);
    Task RefreshNowAsync(CancellationToken cancellationToken = default);
}

public interface IAudioPlaybackService
{
    PlaybackState State { get; }
    Task PlaySegmentAsync(string segmentId, CancellationToken cancellationToken);
    void Pause();
    void Stop();
    void Seek(TimeSpan position);
}

public interface IUiDispatcher
{
    void Post(Action action);
}
