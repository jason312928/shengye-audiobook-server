using System.Net;
using System.Text;
using Audiobook.Application.Abstractions;
using Audiobook.Application.Models;
using Audiobook.Infrastructure.Api;

namespace Audiobook.Infrastructure.Tests;

public sealed class AudiobookApiClientTests
{
    [Fact]
    public async Task MapsUnauthorizedResponse()
    {
        var client = CreateClient(new HttpResponseMessage(HttpStatusCode.Unauthorized)
        {
            Content = new StringContent("{\"detail\":\"invalid token\"}", Encoding.UTF8, "application/json"),
        });

        var result = await client.GetHealthAsync(CancellationToken.None);

        Assert.False(result.IsSuccess);
        Assert.IsType<ApiError.Unauthorized>(result.Error);
    }

    [Fact]
    public async Task AcceptsUnknownHealthComponentStatus()
    {
        var client = CreateClient(new HttpResponseMessage(HttpStatusCode.OK)
        {
            Content = new StringContent(
                "{\"status\":\"degraded\",\"components\":{\"tts\":{\"status\":\"warming\",\"detail\":\"loading\"}}}",
                Encoding.UTF8,
                "application/json"),
        });

        var result = await client.GetHealthAsync(CancellationToken.None);

        Assert.True(result.IsSuccess);
        Assert.Equal("warming", result.Value!.Components["tts"].Status);
    }

    [Fact]
    public async Task MapsInvalidJsonToServerError()
    {
        var client = CreateClient(new HttpResponseMessage(HttpStatusCode.OK)
        {
            Content = new StringContent("not-json", Encoding.UTF8, "application/json"),
        });

        var result = await client.GetHealthAsync(CancellationToken.None);

        Assert.False(result.IsSuccess);
        Assert.IsType<ApiError.Server>(result.Error);
    }

    [Fact]
    public async Task BuildsRequestAgainstCurrentServer()
    {
        Uri? requestedUri = null;
        var handler = new CallbackHandler(request =>
        {
            requestedUri = request.RequestUri;
            return new HttpResponseMessage(HttpStatusCode.OK)
            {
                Content = new StringContent(
                    "{\"status\":\"ok\",\"components\":{}}",
                    Encoding.UTF8,
                    "application/json"),
            };
        });
        var context = new StubActiveServerContext
        {
            Current = new ServerProfile(
                Guid.NewGuid(),
                "GPU",
                new Uri("https://gpu.example.test/base/"),
                "credential"),
        };
        var client = new AudiobookApiClient(new HttpClient(handler), context);

        await client.GetHealthAsync(CancellationToken.None);

        Assert.Equal(new Uri("https://gpu.example.test/api/health"), requestedUri);
    }

    [Fact]
    public async Task DownloadsResourceThroughConfiguredHttpClient()
    {
        Uri? requestedUri = null;
        var handler = new CallbackHandler(request =>
        {
            requestedUri = request.RequestUri;
            return new HttpResponseMessage(HttpStatusCode.OK)
            {
                Content = new ByteArrayContent([1, 2, 3, 4]),
            };
        });
        var context = new StubActiveServerContext
        {
            Current = new ServerProfile(
                Guid.NewGuid(),
                "GPU",
                new Uri("https://gpu.example.test/"),
                "credential"),
        };
        var client = new AudiobookApiClient(new HttpClient(handler), context);
        await using var destination = new MemoryStream();

        var result = await client.DownloadResourceAsync(
            "/api/jobs/job-1/outputs/m4b",
            destination,
            CancellationToken.None);

        Assert.True(result.IsSuccess);
        Assert.Equal(new Uri("https://gpu.example.test/api/jobs/job-1/outputs/m4b"), requestedUri);
        Assert.Equal([1, 2, 3, 4], destination.ToArray());
    }

    [Fact]
    public async Task ReadsBackendVersionContract()
    {
        var client = CreateClient(new HttpResponseMessage(HttpStatusCode.OK)
        {
            Content = new StringContent(
                "{\"server_version\":\"1.2.3\",\"api_version\":1,\"minimum_desktop_version\":\"0.1.0\",\"capabilities\":[\"bookshelf\"]}",
                Encoding.UTF8,
                "application/json"),
        });

        var result = await client.GetVersionAsync(CancellationToken.None);

        Assert.True(result.IsSuccess);
        Assert.Equal("1.2.3", result.Value!.ServerVersionValue);
        Assert.Contains("bookshelf", result.Value.Capabilities);
    }

    private static AudiobookApiClient CreateClient(HttpResponseMessage response) =>
        new(
            new HttpClient(new StubHandler(response)),
            new StubActiveServerContext
            {
                Current = new ServerProfile(
                    Guid.NewGuid(),
                    "Test",
                    new Uri("https://example.test/"),
                    "credential"),
            });

    private sealed class StubHandler(HttpResponseMessage response) : HttpMessageHandler
    {
        protected override Task<HttpResponseMessage> SendAsync(
            HttpRequestMessage request,
            CancellationToken cancellationToken) => Task.FromResult(response);
    }

    private sealed class CallbackHandler(Func<HttpRequestMessage, HttpResponseMessage> callback) : HttpMessageHandler
    {
        protected override Task<HttpResponseMessage> SendAsync(
            HttpRequestMessage request,
            CancellationToken cancellationToken) => Task.FromResult(callback(request));
    }

    private sealed class StubActiveServerContext : IActiveServerContext
    {
        public ServerProfile? Current { get; set; }
        public event EventHandler<ServerProfile?>? CurrentChanged
        {
            add { }
            remove { }
        }

        public Task SelectAsync(Guid profileId, CancellationToken cancellationToken = default) =>
            Task.CompletedTask;

        public Task ReloadAsync(CancellationToken cancellationToken = default) =>
            Task.CompletedTask;
    }
}
