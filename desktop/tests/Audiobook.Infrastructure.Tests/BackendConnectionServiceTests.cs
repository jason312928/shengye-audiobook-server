using Audiobook.Application.Abstractions;
using Audiobook.Application.Models;
using Audiobook.Infrastructure.Api;
using NSubstitute;

namespace Audiobook.Infrastructure.Tests;

public sealed class BackendConnectionServiceTests
{
    [Fact]
    public async Task TreatsUnavailableInferenceAsOnline()
    {
        var profile = new ServerProfile(
            Guid.NewGuid(),
            "Local",
            new Uri("http://127.0.0.1:8787/"),
            "credential");
        var activeServer = Substitute.For<IActiveServerContext>();
        activeServer.Current.Returns(profile);
        var api = Substitute.For<IAudiobookApiClient>();
        api.GetHealthAsync(Arg.Any<CancellationToken>()).Returns(ApiResult<HealthSnapshot>.Success(
            new HealthSnapshot(
                "degraded",
                new Dictionary<string, HealthComponent>
                {
                    ["database"] = new("ok", "SQLite 正常"),
                    ["workers"] = new("ok", "workers ready"),
                    ["inference"] = new("unavailable", "未启动推理服务"),
                })));
        await using var service = new BackendConnectionService(api, activeServer);

        await service.ReconnectAsync();

        Assert.Equal(ConnectionStatus.Online, service.Current.Status);
        Assert.Null(service.Current.Message);
    }
}
