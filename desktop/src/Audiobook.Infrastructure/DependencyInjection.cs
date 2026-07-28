using Audiobook.Application.Abstractions;
using Audiobook.Infrastructure.Api;
using Audiobook.Infrastructure.Authentication;
using Audiobook.Infrastructure.Configuration;
using Audiobook.Infrastructure.Services;
using Microsoft.Extensions.DependencyInjection;
using Microsoft.Extensions.Http.Resilience;
using System.Net.Security;

namespace Audiobook.Infrastructure;

public static class DependencyInjection
{
    public static IServiceCollection AddAudiobookInfrastructure(
        this IServiceCollection services,
        string? dataRootOverride = null)
    {
        services.AddSingleton(new ClientDataDirectories(dataRootOverride));
        services.AddSingleton<IServerProfileService, ServerProfileService>();
        services.AddSingleton<ICredentialStore, PlatformCredentialStore>();
        services.AddSingleton<IActiveServerContext, ActiveServerContext>();
        services.AddSingleton<ITaskMonitorService, TaskMonitorService>();
        services.AddSingleton<IAudioPlaybackService, AudioPlaybackService>();

        services.AddTransient<ServerProfileHandler>();
        services.AddTransient<ClientIdentityHandler>();
        services.AddTransient<BearerTokenHandler>();
        services.AddTransient<RequestIdHandler>();
        services.AddTransient<StructuredLoggingHandler>();

        services.AddHttpClient<IAudiobookApiClient, AudiobookApiClient>(client =>
            {
                client.Timeout = Timeout.InfiniteTimeSpan;
            })
            .AddHttpMessageHandler<ServerProfileHandler>()
            .AddHttpMessageHandler<ClientIdentityHandler>()
            .AddHttpMessageHandler<BearerTokenHandler>()
            .AddHttpMessageHandler<RequestIdHandler>()
            .AddHttpMessageHandler<StructuredLoggingHandler>()
            .ConfigurePrimaryHttpMessageHandler(() => new HttpClientHandler
            {
                ServerCertificateCustomValidationCallback = (request, _, _, errors) =>
                    errors == SslPolicyErrors.None ||
                    (DevelopmentCertificateMode.Enabled &&
                     request.Options.TryGetValue(ApiRequestOptions.AllowInvalidCertificate, out var allowed) &&
                     allowed),
            })
            .AddStandardResilienceHandler(options =>
            {
                options.Retry.MaxRetryAttempts = 2;
                options.Retry.DisableForUnsafeHttpMethods();
                options.AttemptTimeout.Timeout = TimeSpan.FromSeconds(15);
                options.TotalRequestTimeout.Timeout = TimeSpan.FromSeconds(45);
            });

        services.AddSingleton<BackendConnectionService>();
        services.AddSingleton<IBackendConnectionService>(provider =>
            provider.GetRequiredService<BackendConnectionService>());
        services.AddHostedService(provider => provider.GetRequiredService<BackendConnectionService>());

        return services;
    }
}
