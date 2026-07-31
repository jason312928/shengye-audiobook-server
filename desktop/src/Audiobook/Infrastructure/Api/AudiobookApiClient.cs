using System.Net;
using System.Net.Http.Json;
using System.Text;
using System.Text.Json;
using Audiobook.Application.Abstractions;
using Audiobook.Application.Localization;
using Audiobook.Application.Models;

namespace Audiobook.Infrastructure.Api;

public sealed class AudiobookApiClient(
    HttpClient httpClient,
    IActiveServerContext activeServer) : IAudiobookApiClient
{
    private static readonly TimeSpan ReadTimeout = TimeSpan.FromSeconds(15);
    private static readonly TimeSpan WriteTimeout = TimeSpan.FromSeconds(30);
    private static readonly TimeSpan UploadTimeout = TimeSpan.FromMinutes(10);

    public Task<ApiResult<HealthSnapshot>> GetHealthAsync(CancellationToken cancellationToken = default) =>
        GetMappedAsync<HealthResponseDto, HealthSnapshot>(
            "/api/health",
            dto => new HealthSnapshot(
                dto.Status,
                dto.Components.ToDictionary(
                    pair => pair.Key,
                    pair => new HealthComponent(pair.Value.Status, pair.Value.Detail))),
            cancellationToken);

    public Task<ApiResult<ServerVersion>> GetVersionAsync(CancellationToken cancellationToken = default) =>
        GetMappedAsync<VersionResponseDto, ServerVersion>(
            "/api/version",
            dto => new ServerVersion(dto.ServerVersion, dto.ApiVersion, dto.MinimumDesktopVersion, dto.Capabilities),
            cancellationToken);

    public Task<ApiResult<IReadOnlyList<BookshelfBook>>> GetBookshelfAsync(CancellationToken cancellationToken = default) =>
        SendAsync<IReadOnlyList<BookshelfBook>>(HttpMethod.Get, "/api/bookshelf", null, ReadTimeout, cancellationToken);

    public Task<ApiResult<BookshelfBookDetail>> GetBookAsync(string id, CancellationToken cancellationToken = default) =>
        SendAsync<BookshelfBookDetail>(HttpMethod.Get, $"/api/bookshelf/{Escape(id)}", null, ReadTimeout, cancellationToken);

    public Task<ApiResult<BookshelfBook>> AddBookAsync(
        Stream content,
        string fileName,
        CancellationToken cancellationToken = default)
    {
        var multipart = new MultipartFormDataContent();
        multipart.Add(new StreamContent(content), "file", fileName);
        return SendAsync<BookshelfBook>(HttpMethod.Post, "/api/bookshelf", multipart, UploadTimeout, cancellationToken);
    }

    public Task<ApiResult<BookshelfBookDetail>> UpdateBookAsync(
        string id,
        BookUpdateRequest update,
        CancellationToken cancellationToken = default) =>
        SendJsonAsync<BookshelfBookDetail>(HttpMethod.Put, $"/api/bookshelf/{Escape(id)}", update, WriteTimeout, cancellationToken);

    public Task<ApiResult<bool>> DeleteBookAsync(string id, CancellationToken cancellationToken = default) =>
        SendCommandAsync(HttpMethod.Delete, $"/api/bookshelf/{Escape(id)}", null, cancellationToken);

    public Task<ApiResult<JobDetail>> CreateJobFromBookAsync(
        string id,
        string title,
        string author,
        string language,
        GenerationOptions options,
        CancellationToken cancellationToken = default)
    {
        var multipart = new MultipartFormDataContent
        {
            { new StringContent(title), "title" },
            { new StringContent(author), "author" },
            { new StringContent(language), "language" },
            { new StringContent(JsonSerializer.Serialize(options, ApiJsonContext.Default.GenerationOptions), Encoding.UTF8), "options_json" },
        };
        return SendAsync<JobDetail>(HttpMethod.Post, $"/api/bookshelf/{Escape(id)}/create-job", multipart, UploadTimeout, cancellationToken);
    }

    public Task<ApiResult<IReadOnlyList<JobSummary>>> GetJobsAsync(CancellationToken cancellationToken = default) =>
        SendAsync<IReadOnlyList<JobSummary>>(HttpMethod.Get, "/api/jobs", null, ReadTimeout, cancellationToken);

    public Task<ApiResult<JobDetail>> GetJobAsync(string id, CancellationToken cancellationToken = default) =>
        SendAsync<JobDetail>(HttpMethod.Get, $"/api/jobs/{Escape(id)}", null, ReadTimeout, cancellationToken);

    public Task<ApiResult<bool>> RunJobActionAsync(string id, string action, CancellationToken cancellationToken = default) =>
        SendCommandAsync(HttpMethod.Post, $"/api/jobs/{Escape(id)}/{Escape(action)}", null, cancellationToken);

    public Task<ApiResult<bool>> DeleteJobAsync(string id, CancellationToken cancellationToken = default) =>
        SendCommandAsync(HttpMethod.Delete, $"/api/jobs/{Escape(id)}", null, cancellationToken);

    public Task<ApiResult<ReviewPage>> GetReviewAsync(
        string jobId,
        int page,
        int pageSize,
        string view,
        CancellationToken cancellationToken = default) =>
        SendAsync<ReviewPage>(
            HttpMethod.Get,
            $"/api/jobs/{Escape(jobId)}/segments/review?page={page}&page_size={pageSize}&view={Escape(view)}",
            null,
            ReadTimeout,
            cancellationToken);

    public Task<ApiResult<bool>> RegenerateSegmentAsync(string id, string text, CancellationToken cancellationToken = default) =>
        SendCommandJsonAsync(HttpMethod.Patch, $"/api/segments/{Escape(id)}/regenerate", new SegmentTextRequestDto(text), cancellationToken);

    public Task<ApiResult<bool>> AcceptSegmentAsync(string id, CancellationToken cancellationToken = default) =>
        SendCommandAsync(HttpMethod.Post, $"/api/segments/{Escape(id)}/accept", null, cancellationToken);

    public Task<ApiResult<bool>> ReopenSegmentAsync(string id, CancellationToken cancellationToken = default) =>
        SendCommandAsync(HttpMethod.Post, $"/api/segments/{Escape(id)}/reopen", null, cancellationToken);

    public Task<ApiResult<VoicesResponse>> GetVoicesAsync(CancellationToken cancellationToken = default) =>
        SendAsync<VoicesResponse>(HttpMethod.Get, "/api/voices", null, ReadTimeout, cancellationToken);

    public Task<ApiResult<bool>> CreateVoiceAsync(
        Stream content,
        string fileName,
        string name,
        string referenceText,
        CancellationToken cancellationToken = default)
    {
        var multipart = new MultipartFormDataContent
        {
            { new StreamContent(content), "file", fileName },
            { new StringContent(name), "name" },
            { new StringContent(referenceText), "reference_text" },
        };
        return SendCommandAsync(HttpMethod.Post, "/api/voices", multipart, cancellationToken, UploadTimeout);
    }

    public Task<ApiResult<bool>> DeleteVoiceAsync(string id, CancellationToken cancellationToken = default) =>
        SendCommandAsync(HttpMethod.Delete, $"/api/voices/{Escape(id)}", null, cancellationToken);

    public Task<ApiResult<RuntimeSettings>> GetRuntimeSettingsAsync(CancellationToken cancellationToken = default) =>
        SendAsync<RuntimeSettings>(HttpMethod.Get, "/api/settings/runtime", null, ReadTimeout, cancellationToken);

    public Task<ApiResult<RuntimeSettings>> UpdateRuntimeSettingsAsync(
        RuntimeSettingsUpdate update,
        CancellationToken cancellationToken = default) =>
        SendJsonAsync<RuntimeSettings>(HttpMethod.Put, "/api/settings/runtime", update, WriteTimeout, cancellationToken);

    public Task<ApiResult<ModelProfilesResponse>> GetModelProfilesAsync(CancellationToken cancellationToken = default) =>
        SendAsync<ModelProfilesResponse>(HttpMethod.Get, "/api/models", null, ReadTimeout, cancellationToken);

    public Task<ApiResult<ModelProfile>> CreateModelProfileAsync(ModelProfileInput profile, CancellationToken cancellationToken = default) =>
        SendJsonAsync<ModelProfile>(HttpMethod.Post, "/api/models", profile, WriteTimeout, cancellationToken);

    public Task<ApiResult<ModelProfile>> UpdateModelProfileAsync(
        string id,
        ModelProfileInput profile,
        CancellationToken cancellationToken = default) =>
        SendJsonAsync<ModelProfile>(HttpMethod.Put, $"/api/models/{Escape(id)}", profile, WriteTimeout, cancellationToken);

    public Task<ApiResult<bool>> DeleteModelProfileAsync(string id, CancellationToken cancellationToken = default) =>
        SendCommandAsync(HttpMethod.Delete, $"/api/models/{Escape(id)}", null, cancellationToken);

    public Task<ApiResult<bool>> ApplyModelProfileAsync(string id, CancellationToken cancellationToken = default) =>
        SendCommandAsync(HttpMethod.Post, $"/api/models/{Escape(id)}/apply", null, cancellationToken);

    public async Task<ApiResult<bool>> DownloadResourceAsync(
        string path,
        Stream destination,
        CancellationToken cancellationToken = default)
    {
        ArgumentException.ThrowIfNullOrWhiteSpace(path);
        ArgumentNullException.ThrowIfNull(destination);

        var response = await SendRawAsync(HttpMethod.Get, path, null, UploadTimeout, cancellationToken)
            .ConfigureAwait(false);
        if (response.Error is not null)
        {
            return ApiResult<bool>.Failure(response.Error);
        }

        using var message = response.Response!;
        await using var source = await message.Content.ReadAsStreamAsync(cancellationToken).ConfigureAwait(false);
        await source.CopyToAsync(destination, cancellationToken).ConfigureAwait(false);
        return ApiResult<bool>.Success(true);
    }

    public Uri GetResourceUri(string path)
    {
        var profile = activeServer.Current ?? throw new InvalidOperationException(UiText.NoServerSelected);
        return new Uri(profile.BaseUri, path);
    }

    private Task<ApiResult<TResponse>> SendJsonAsync<TResponse>(
        HttpMethod method,
        string path,
        object body,
        TimeSpan timeout,
        CancellationToken cancellationToken)
    {
        var content = CreateJsonContent(body);
        return SendAsync<TResponse>(method, path, content, timeout, cancellationToken);
    }

    private Task<ApiResult<bool>> SendCommandJsonAsync(
        HttpMethod method,
        string path,
        object body,
        CancellationToken cancellationToken) =>
        SendCommandAsync(
            method,
            path,
            CreateJsonContent(body),
            cancellationToken);

    private static HttpContent CreateJsonContent(object body) =>
        new StringContent(
            JsonSerializer.Serialize(body, body.GetType(), ApiJsonContext.Default),
            Encoding.UTF8,
            "application/json");

    private async Task<ApiResult<bool>> SendCommandAsync(
        HttpMethod method,
        string path,
        HttpContent? content,
        CancellationToken cancellationToken,
        TimeSpan? timeout = null)
    {
        var response = await SendRawAsync(method, path, content, timeout ?? WriteTimeout, cancellationToken)
            .ConfigureAwait(false);
        if (response.Error is not null)
        {
            return ApiResult<bool>.Failure(response.Error);
        }

        response.Response!.Dispose();
        return ApiResult<bool>.Success(true);
    }

    private async Task<ApiResult<T>> SendAsync<T>(
        HttpMethod method,
        string path,
        HttpContent? content,
        TimeSpan timeout,
        CancellationToken cancellationToken)
    {
        var response = await SendRawAsync(method, path, content, timeout, cancellationToken).ConfigureAwait(false);
        if (response.Error is not null)
        {
            return ApiResult<T>.Failure(response.Error);
        }

        using var message = response.Response!;
        try
        {
            await using var stream = await message.Content.ReadAsStreamAsync(cancellationToken).ConfigureAwait(false);
            var value = await JsonSerializer.DeserializeAsync(stream, typeof(T), ApiJsonContext.Default, cancellationToken)
                .ConfigureAwait(false);
            return value is T typed
                ? ApiResult<T>.Success(typed)
                : ApiResult<T>.Failure(new ApiError.Server(UiText.EmptyServerResponse, GetRequestId(message)));
        }
        catch (JsonException exception)
        {
            return ApiResult<T>.Failure(new ApiError.Server($"{UiText.ServerResponseInvalid}: {exception.Message}", GetRequestId(message)));
        }
    }

    private async Task<ApiResult<TModel>> GetMappedAsync<TDto, TModel>(
        string path,
        Func<TDto, TModel> map,
        CancellationToken cancellationToken)
    {
        var result = await SendAsync<TDto>(HttpMethod.Get, path, null, ReadTimeout, cancellationToken).ConfigureAwait(false);
        return result.IsSuccess && result.Value is { } value
            ? ApiResult<TModel>.Success(map(value))
            : ApiResult<TModel>.Failure(result.Error ?? new ApiError.Server(UiText.EmptyServerResponse, null));
    }

    private async Task<RawResponse> SendRawAsync(
        HttpMethod method,
        string path,
        HttpContent? content,
        TimeSpan requestTimeout,
        CancellationToken cancellationToken)
    {
        using var timeout = CancellationTokenSource.CreateLinkedTokenSource(cancellationToken);
        timeout.CancelAfter(requestTimeout);
        try
        {
            var profile = activeServer.Current;
            if (profile is null)
            {
                content?.Dispose();
                return new RawResponse(null, new ApiError.Offline(UiText.NoServerSelected));
            }

            using var request = new HttpRequestMessage(method, new Uri(profile.BaseUri, path)) { Content = content };
            request.Options.Set(ApiRequestOptions.ProfileId, profile.Id);
            request.Options.Set(ApiRequestOptions.ProfileBaseUri, profile.BaseUri);
            request.Options.Set(ApiRequestOptions.CredentialId, profile.CredentialId);
            request.Options.Set(ApiRequestOptions.AllowInvalidCertificate, profile.AllowInvalidCertificate);
            var response = await httpClient.SendAsync(request, HttpCompletionOption.ResponseHeadersRead, timeout.Token)
                .ConfigureAwait(false);
            if (response.IsSuccessStatusCode)
            {
                return new RawResponse(response, null);
            }

            var error = await MapErrorAsync(response, timeout.Token).ConfigureAwait(false);
            response.Dispose();
            return new RawResponse(null, error);
        }
        catch (OperationCanceledException) when (!cancellationToken.IsCancellationRequested)
        {
            return new RawResponse(null, new ApiError.Offline(UiText.ConnectionTimeout));
        }
        catch (HttpRequestException)
        {
            return new RawResponse(null, new ApiError.Offline(UiText.CannotConnect));
        }
    }

    private static async Task<ApiError> MapErrorAsync(HttpResponseMessage response, CancellationToken cancellationToken)
    {
        ErrorResponseDto? payload = null;
        try
        {
            payload = await response.Content.ReadFromJsonAsync(ApiJsonContext.Default.ErrorResponseDto, cancellationToken)
                .ConfigureAwait(false);
        }
        catch (JsonException)
        {
            // Older servers may still return an unstructured error body.
        }

        var message = payload?.Detail ?? response.ReasonPhrase ?? UiText.RequestFailed;
        var requestId = payload?.RequestId ?? GetRequestId(response);
        return response.StatusCode switch
        {
            HttpStatusCode.Unauthorized => new ApiError.Unauthorized(),
            HttpStatusCode.Forbidden => new ApiError.Forbidden(),
            HttpStatusCode.NotFound => new ApiError.NotFound(message),
            HttpStatusCode.Conflict => new ApiError.Conflict(message),
            HttpStatusCode.UnprocessableEntity or HttpStatusCode.BadRequest => new ApiError.Validation(message),
            _ => new ApiError.Server(message, requestId),
        };
    }

    private static string? GetRequestId(HttpResponseMessage response) =>
        response.Headers.TryGetValues(RequestIdHandler.HeaderName, out var values) ? values.FirstOrDefault() : null;

    private static string Escape(string value) => Uri.EscapeDataString(value);

    private sealed record RawResponse(HttpResponseMessage? Response, ApiError? Error);
}
