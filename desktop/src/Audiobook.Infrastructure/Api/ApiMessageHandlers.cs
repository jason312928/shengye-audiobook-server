using System.Diagnostics;
using System.Net.Http.Headers;
using System.Reflection;
using Audiobook.Application.Abstractions;
using Audiobook.Application.Localization;
using Audiobook.Application.Models;
using Microsoft.Extensions.Logging;

namespace Audiobook.Infrastructure.Api;

internal static class ApiRequestOptions
{
    public static readonly HttpRequestOptionsKey<Guid> ProfileId = new("Audiobook.ProfileId");
    public static readonly HttpRequestOptionsKey<Uri> ProfileBaseUri = new("Audiobook.ProfileBaseUri");
    public static readonly HttpRequestOptionsKey<string> CredentialId = new("Audiobook.CredentialId");
    public static readonly HttpRequestOptionsKey<bool> AllowInvalidCertificate = new("Audiobook.AllowInvalidCertificate");
}

internal sealed class ServerProfileHandler(IActiveServerContext context) : DelegatingHandler
{
    protected override Task<HttpResponseMessage> SendAsync(
        HttpRequestMessage request,
        CancellationToken cancellationToken)
    {
        var profile = context.Current
            ?? throw new HttpRequestException(UiText.NoServerSelected, null, System.Net.HttpStatusCode.ServiceUnavailable);

        if (request.RequestUri is null)
        {
            throw new InvalidOperationException(UiText.RequestUriRequired);
        }

        if (!request.RequestUri.IsAbsoluteUri)
        {
            request.RequestUri = new Uri(profile.BaseUri, request.RequestUri);
        }

        if (request.Options.TryGetValue(ApiRequestOptions.ProfileId, out var requestProfileId) &&
            requestProfileId != profile.Id)
        {
            throw new HttpRequestException(UiText.CannotConnect, null, System.Net.HttpStatusCode.ServiceUnavailable);
        }

        if (request.Options.TryGetValue(ApiRequestOptions.ProfileBaseUri, out var requestBaseUri) &&
            requestBaseUri != profile.BaseUri)
        {
            throw new HttpRequestException(UiText.CannotConnect, null, System.Net.HttpStatusCode.ServiceUnavailable);
        }

        return base.SendAsync(request, cancellationToken);
    }
}

internal sealed class ClientIdentityHandler : DelegatingHandler
{
    private static readonly ProductInfoHeaderValue Product = new(
        "Audiobook-Desktop",
        Assembly.GetEntryAssembly()?.GetName().Version?.ToString(3) ?? "0.1.0");

    protected override Task<HttpResponseMessage> SendAsync(
        HttpRequestMessage request,
        CancellationToken cancellationToken)
    {
        request.Headers.UserAgent.Add(Product);
        request.Headers.UserAgent.Add(new ProductInfoHeaderValue($"({Environment.OSVersion.Platform})"));
        return base.SendAsync(request, cancellationToken);
    }
}

internal sealed class BearerTokenHandler(
    IActiveServerContext context,
    ICredentialStore credentials) : DelegatingHandler
{
    protected override async Task<HttpResponseMessage> SendAsync(
        HttpRequestMessage request,
        CancellationToken cancellationToken)
    {
        if (request.Options.TryGetValue(ApiRequestOptions.CredentialId, out var credentialId) &&
            !string.IsNullOrWhiteSpace(credentialId))
        {
            var token = await credentials.GetTokenAsync(credentialId, cancellationToken).ConfigureAwait(false);
            if (!string.IsNullOrWhiteSpace(token))
            {
                request.Headers.Authorization = new AuthenticationHeaderValue("Bearer", token);
            }
        }

        if (!RequestStillTargetsCurrentProfile(request, context.Current))
        {
            throw new HttpRequestException(UiText.CannotConnect, null, System.Net.HttpStatusCode.ServiceUnavailable);
        }

        return await base.SendAsync(request, cancellationToken).ConfigureAwait(false);
    }

    private static bool RequestStillTargetsCurrentProfile(
        HttpRequestMessage request,
        ServerProfile? current) =>
        current is not null &&
        request.Options.TryGetValue(ApiRequestOptions.ProfileId, out var profileId) &&
        request.Options.TryGetValue(ApiRequestOptions.ProfileBaseUri, out var baseUri) &&
        profileId == current.Id &&
        baseUri == current.BaseUri;
}

internal sealed class RequestIdHandler : DelegatingHandler
{
    internal const string HeaderName = "X-Request-ID";

    protected override Task<HttpResponseMessage> SendAsync(
        HttpRequestMessage request,
        CancellationToken cancellationToken)
    {
        request.Headers.Remove(HeaderName);
        request.Headers.TryAddWithoutValidation(HeaderName, Guid.NewGuid().ToString("D"));
        return base.SendAsync(request, cancellationToken);
    }
}

internal sealed class StructuredLoggingHandler(
    ILogger<StructuredLoggingHandler> logger) : DelegatingHandler
{
    protected override async Task<HttpResponseMessage> SendAsync(
        HttpRequestMessage request,
        CancellationToken cancellationToken)
    {
        var stopwatch = Stopwatch.StartNew();
        var requestId = request.Headers.TryGetValues(RequestIdHandler.HeaderName, out var values)
            ? values.FirstOrDefault()
            : null;
        try
        {
            var response = await base.SendAsync(request, cancellationToken).ConfigureAwait(false);
            logger.LogInformation(
                "HTTP {Method} {Path} returned {StatusCode} in {ElapsedMs} ms ({RequestId})",
                request.Method.Method,
                request.RequestUri?.AbsolutePath,
                (int)response.StatusCode,
                stopwatch.Elapsed.TotalMilliseconds,
                requestId);
            return response;
        }
        catch (Exception exception) when (exception is not OperationCanceledException)
        {
            logger.LogWarning(
                exception,
                "HTTP {Method} {Path} failed in {ElapsedMs} ms ({RequestId})",
                request.Method.Method,
                request.RequestUri?.AbsolutePath,
                stopwatch.Elapsed.TotalMilliseconds,
                requestId);
            throw;
        }
    }
}
