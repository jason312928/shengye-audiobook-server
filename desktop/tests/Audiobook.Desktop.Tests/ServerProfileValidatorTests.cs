using Audiobook.Application.Models;

namespace Audiobook.Desktop.Tests;

public sealed class ServerProfileValidatorTests
{
    [Fact]
    public void RejectsPlainHttpForRemoteServer()
    {
        var profile = new ServerProfile(
            Guid.NewGuid(),
            "Remote",
            new Uri("http://gpu.example.test:8787/"),
            "credential");

        var errors = ServerProfileValidator.Validate(profile);

        Assert.Contains(errors, error => error.Contains("HTTPS", StringComparison.Ordinal));
    }

    [Fact]
    public void AllowsPlainHttpForLoopback()
    {
        var profile = new ServerProfile(
            Guid.NewGuid(),
            "Local",
            new Uri("http://127.0.0.1:8787/"),
            "credential");

        Assert.Empty(ServerProfileValidator.Validate(profile));
    }

    [Fact]
    public void RejectsInvalidCertificateOutsideDevelopmentMode()
    {
        var profile = new ServerProfile(
            Guid.NewGuid(),
            "Remote",
            new Uri("https://gpu.example.test/"),
            "credential",
            true);

        Assert.NotEmpty(ServerProfileValidator.Validate(profile, false));
    }
}
