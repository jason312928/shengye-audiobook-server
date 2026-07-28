using Audiobook.Application.Abstractions;
using Audiobook.Application.Models;

namespace Audiobook.Infrastructure.Configuration;

public sealed class ActiveServerContext(IServerProfileService profiles) : IActiveServerContext
{
    public ServerProfile? Current { get; private set; }

    public event EventHandler<ServerProfile?>? CurrentChanged;

    public async Task SelectAsync(Guid profileId, CancellationToken cancellationToken = default)
    {
        await profiles.SetCurrentAsync(profileId, cancellationToken).ConfigureAwait(false);
        await ReloadAsync(cancellationToken).ConfigureAwait(false);
    }

    public async Task ReloadAsync(CancellationToken cancellationToken = default)
    {
        var all = await profiles.GetProfilesAsync(cancellationToken).ConfigureAwait(false);
        var selected = profiles.CurrentProfileId is { } currentId
            ? all.FirstOrDefault(item => item.Id == currentId)
            : all.FirstOrDefault();

        if (selected == Current)
        {
            return;
        }

        Current = selected;
        CurrentChanged?.Invoke(this, Current);
    }
}
