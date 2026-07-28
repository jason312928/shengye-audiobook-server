using Audiobook.Application.Abstractions;
using Audiobook.Application.Localization;
using Audiobook.Application.Models;

namespace Audiobook.Infrastructure.Services;

public sealed class TaskMonitorService : ITaskMonitorService
{
    private readonly SnapshotObservable _snapshots = new();

    public IObservable<TaskSnapshot> Snapshots => _snapshots;

    public IDisposable WatchJob(string jobId)
    {
        ArgumentException.ThrowIfNullOrWhiteSpace(jobId);
        return NoopDisposable.Instance;
    }

    public Task RefreshNowAsync(CancellationToken cancellationToken = default)
    {
        cancellationToken.ThrowIfCancellationRequested();
        _snapshots.Publish(new TaskSnapshot(DateTimeOffset.UtcNow, []));
        return Task.CompletedTask;
    }

    private sealed class SnapshotObservable : IObservable<TaskSnapshot>
    {
        private readonly object _gate = new();
        private readonly List<IObserver<TaskSnapshot>> _observers = [];

        public IDisposable Subscribe(IObserver<TaskSnapshot> observer)
        {
            ArgumentNullException.ThrowIfNull(observer);
            lock (_gate)
            {
                _observers.Add(observer);
            }

            return new Subscription(this, observer);
        }

        public void Publish(TaskSnapshot snapshot)
        {
            IObserver<TaskSnapshot>[] observers;
            lock (_gate)
            {
                observers = [.. _observers];
            }

            foreach (var observer in observers)
            {
                observer.OnNext(snapshot);
            }
        }

        private void Unsubscribe(IObserver<TaskSnapshot> observer)
        {
            lock (_gate)
            {
                _observers.Remove(observer);
            }
        }

        private sealed class Subscription(SnapshotObservable owner, IObserver<TaskSnapshot> observer) : IDisposable
        {
            private int _disposed;

            public void Dispose()
            {
                if (Interlocked.Exchange(ref _disposed, 1) == 0)
                {
                    owner.Unsubscribe(observer);
                }
            }
        }
    }

    private sealed class NoopDisposable : IDisposable
    {
        public static NoopDisposable Instance { get; } = new();
        public void Dispose() { }
    }
}

public sealed class AudioPlaybackService : IAudioPlaybackService
{
    public PlaybackState State { get; private set; } = new(
        PlaybackStatus.Stopped,
        null,
        TimeSpan.Zero,
        TimeSpan.Zero,
        1,
        null);

    public Task PlaySegmentAsync(string segmentId, CancellationToken cancellationToken)
    {
        ArgumentException.ThrowIfNullOrWhiteSpace(segmentId);
        cancellationToken.ThrowIfCancellationRequested();
        State = State with
        {
            Status = PlaybackStatus.Failed,
            SegmentId = segmentId,
            ErrorMessage = UiText.AudioUnavailable,
        };
        return Task.CompletedTask;
    }

    public void Pause() => State = State with { Status = PlaybackStatus.Paused };

    public void Stop() => State = State with
    {
        Status = PlaybackStatus.Stopped,
        SegmentId = null,
        Position = TimeSpan.Zero,
        Duration = TimeSpan.Zero,
        ErrorMessage = null,
    };

    public void Seek(TimeSpan position) => State = State with { Position = position };
}
