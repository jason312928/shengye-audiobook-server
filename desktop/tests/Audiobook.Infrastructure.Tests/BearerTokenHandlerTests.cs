using System.Net;
using Audiobook.Application.Abstractions;
using Audiobook.Application.Models;
using Audiobook.Infrastructure.Api;

namespace Audiobook.Infrastructure.Tests;

public sealed class BearerTokenHandlerTests
{
    [Fact]
    public async Task StopsRequestWhenServerChangesDuringCredentialRead()
    {
        var first = new ServerProfile(
            Guid.NewGuid(),
            "First",
            new Uri("https://first.example.test/"),
            "credential-first");
        var context = new MutableActiveServerContext { Current = first };
        var credentials = new SwitchingCredentialStore(() =>
            context.Current = new ServerProfile(
                Guid.NewGuid(),
                "Second",
                new Uri("https://second.example.test/"),
                "credential-second"));
        var networkReached = false;
        using var handler = new BearerTokenHandler(context, credentials)
        {
            InnerHandler = new CallbackHandler(() => networkReached = true),
        };
        using var invoker = new HttpMessageInvoker(handler);
        using var request = new HttpRequestMessage(HttpMethod.Get, new Uri(first.BaseUri, "/api/health"));
        request.Options.Set(ApiRequestOptions.ProfileId, first.Id);
        request.Options.Set(ApiRequestOptions.ProfileBaseUri, first.BaseUri);
        request.Options.Set(ApiRequestOptions.CredentialId, first.CredentialId);

        await Assert.ThrowsAsync<HttpRequestException>(() =>
            invoker.SendAsync(request, CancellationToken.None));

        Assert.False(networkReached);
    }

    private sealed class SwitchingCredentialStore(Action beforeReturn) : ICredentialStore
    {
        public Task<string?> GetTokenAsync(string credentialId, CancellationToken cancellationToken)
        {
            beforeReturn();
            return Task.FromResult<string?>("secret-token");
        }

        public Task SetTokenAsync(string credentialId, string token, CancellationToken cancellationToken) =>
            Task.CompletedTask;

        public Task DeleteTokenAsync(string credentialId, CancellationToken cancellationToken) =>
            Task.CompletedTask;
    }

    private sealed class MutableActiveServerContext : IActiveServerContext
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

    private sealed class CallbackHandler(Action callback) : HttpMessageHandler
    {
        protected override Task<HttpResponseMessage> SendAsync(
            HttpRequestMessage request,
            CancellationToken cancellationToken)
        {
            callback();
            return Task.FromResult(new HttpResponseMessage(HttpStatusCode.OK));
        }
    }
}
