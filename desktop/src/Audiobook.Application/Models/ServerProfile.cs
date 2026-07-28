using Audiobook.Application.Localization;

namespace Audiobook.Application.Models;

public sealed record ServerProfile(
    Guid Id,
    string Name,
    Uri BaseUri,
    string CredentialId,
    bool AllowInvalidCertificate = false);

public static class ServerProfileValidator
{
    public static IReadOnlyList<string> Validate(
        ServerProfile profile,
        bool developmentCertificateMode = false)
    {
        var errors = new List<string>();

        if (profile.Id == Guid.Empty)
        {
            errors.Add(UiText.ProfileIdInvalid);
        }

        if (string.IsNullOrWhiteSpace(profile.Name))
        {
            errors.Add(UiText.ProfileNameRequired);
        }

        if (!profile.BaseUri.IsAbsoluteUri)
        {
            errors.Add(UiText.AbsoluteUriRequired);
        }
        else
        {
            if (profile.BaseUri.Scheme is not ("http" or "https"))
            {
                errors.Add(UiText.HttpOrHttpsRequired);
            }

            if (!profile.BaseUri.IsLoopback && profile.BaseUri.Scheme != Uri.UriSchemeHttps)
            {
                errors.Add(UiText.RemoteHttpsRequired);
            }

            if (!string.IsNullOrEmpty(profile.BaseUri.Query) ||
                !string.IsNullOrEmpty(profile.BaseUri.Fragment))
            {
                errors.Add(UiText.UriQueryNotAllowed);
            }
        }

        if (string.IsNullOrWhiteSpace(profile.CredentialId))
        {
            errors.Add(UiText.CredentialReferenceRequired);
        }

        if (profile.AllowInvalidCertificate && !developmentCertificateMode)
        {
            errors.Add(UiText.InvalidCertificateForbidden);
        }

        return errors;
    }
}
