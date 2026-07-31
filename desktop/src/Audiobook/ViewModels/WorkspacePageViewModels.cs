using System.Collections.ObjectModel;
using System.Globalization;
using System.Text.Json;
using Audiobook.Application.Abstractions;
using Audiobook.Application.Models;
using Audiobook.Desktop.Navigation;
using Audiobook.Desktop.Services;
using Avalonia.Platform.Storage;
using CommunityToolkit.Mvvm.ComponentModel;
using CommunityToolkit.Mvvm.Input;

namespace Audiobook.Desktop.ViewModels;

public interface IRouteAware
{
    void SetRoute(Route route);
}

public abstract partial class WorkspacePageViewModel : ViewModelBase, IRouteAware
{
    protected WorkspacePageViewModel(IAudiobookApiClient api, INavigationService navigation, IUiDispatcher dispatcher)
    {
        Api = api;
        Navigation = navigation;
        Dispatcher = dispatcher;
    }

    protected IAudiobookApiClient Api { get; }
    protected INavigationService Navigation { get; }
    protected IUiDispatcher Dispatcher { get; }
    protected Route Route { get; private set; } = new(RouteKey.Bookshelf);
    public string EmptyMessage => "正在加载页面内容";

    [ObservableProperty]
    private string? _notice;

    public void SetRoute(Route route) => Route = route;

    protected void ShowError(ApiError? error) => ErrorMessage = error switch
    {
        ApiError.Offline value => value.Message,
        ApiError.NotFound value => value.Message,
        ApiError.Conflict value => value.Message,
        ApiError.Validation value => value.Message,
        ApiError.Server value => value.Message,
        ApiError.Unauthorized => "认证失败，请检查服务器 Token。",
        ApiError.Forbidden => "当前凭据没有执行此操作的权限。",
        _ => "请求失败。",
    };
}

public sealed partial class BookshelfViewModel(
    IAudiobookApiClient api,
    INavigationService navigation,
    IUiDispatcher dispatcher,
    IFileDialogService files) : WorkspacePageViewModel(api, navigation, dispatcher)
{
    public ObservableCollection<BookshelfRow> Books { get; } = [];

    [ObservableProperty] private bool _isUploading;

    protected override Task LoadAsync(CancellationToken cancellationToken) => RefreshAsync(cancellationToken);

    protected override async Task RefreshAsync(CancellationToken cancellationToken)
    {
        IsRefreshing = true;
        ErrorMessage = null;
        var result = await Api.GetBookshelfAsync(cancellationToken).ConfigureAwait(false);
        Dispatcher.Post(() =>
        {
            IsRefreshing = false;
            if (!result.IsSuccess)
            {
                ShowError(result.Error);
                return;
            }

            Books.Clear();
            foreach (var book in result.Value ?? [])
            {
                Books.Add(new BookshelfRow(book, OpenBookAsync, DeleteBookAsync));
            }
        });
    }

    [RelayCommand]
    private async Task ImportBookAsync(CancellationToken cancellationToken)
    {
        var file = await files.PickAsync("导入 TXT 或 EPUB", ["*.txt", "*.epub"]);
        if (file is null)
        {
            return;
        }

        IsUploading = true;
        ErrorMessage = null;
        try
        {
            await using var stream = await file.OpenReadAsync();
            var result = await Api.AddBookAsync(stream, file.Name, cancellationToken).ConfigureAwait(false);
            if (!result.IsSuccess)
            {
                Dispatcher.Post(() => ShowError(result.Error));
                return;
            }

            await RefreshAsync(cancellationToken).ConfigureAwait(false);
        }
        finally
        {
            Dispatcher.Post(() => IsUploading = false);
        }
    }

    private Task OpenBookAsync(BookshelfBook book) => Navigation.NavigateAsync(new Route(RouteKey.Book, book.Id));

    private async Task DeleteBookAsync(BookshelfRow row)
    {
        if (!row.ConfirmDelete)
        {
            row.ConfirmDelete = true;
            return;
        }

        var result = await Api.DeleteBookAsync(row.Book.Id, LifetimeToken).ConfigureAwait(false);
        Dispatcher.Post(() =>
        {
            if (result.IsSuccess)
            {
                Books.Remove(row);
            }
            else
            {
                ShowError(result.Error);
                row.ConfirmDelete = false;
            }
        });
    }
}

public sealed partial class BookshelfRow : ObservableObject
{
    private readonly Func<BookshelfBook, Task> _open;
    private readonly Func<BookshelfRow, Task> _delete;

    public BookshelfRow(BookshelfBook book, Func<BookshelfBook, Task> open, Func<BookshelfRow, Task> delete)
    {
        Book = book;
        _open = open;
        _delete = delete;
    }

    public BookshelfBook Book { get; }
    public string DateText => FormatDate(Book.CreatedAt);
    public string DeleteLabel => ConfirmDelete ? "确认移除" : "移除";

    [ObservableProperty]
    [NotifyPropertyChangedFor(nameof(DeleteLabel))]
    private bool _confirmDelete;

    [RelayCommand] private Task OpenAsync() => _open(Book);
    [RelayCommand] private Task DeleteAsync() => _delete(this);

    private static string FormatDate(string value) =>
        DateTimeOffset.TryParse(value, out var date) ? date.LocalDateTime.ToString("MM-dd HH:mm", CultureInfo.CurrentCulture) : value;
}

public sealed partial class BookEditorViewModel(
    IAudiobookApiClient api,
    INavigationService navigation,
    IUiDispatcher dispatcher) : WorkspacePageViewModel(api, navigation, dispatcher)
{
    public ObservableCollection<BookChapterRow> Chapters { get; } = [];
    public ObservableCollection<string> Warnings { get; } = [];

    [ObservableProperty] private string _title = string.Empty;
    [ObservableProperty] private string _author = string.Empty;
    [ObservableProperty] private string _language = "auto";
    [ObservableProperty] private BookChapterRow? _selectedChapter;
    [ObservableProperty] private bool _isSaving;

    public int IncludedCount => Chapters.Count(item => item.Included);
    public int CharacterCount => Chapters.Where(item => item.Included).Sum(item => item.Text.Length);

    protected override async Task LoadAsync(CancellationToken cancellationToken)
    {
        if (string.IsNullOrWhiteSpace(Route.Id))
        {
            ErrorMessage = "未指定书籍。";
            return;
        }

        IsLoading = true;
        var result = await Api.GetBookAsync(Route.Id, cancellationToken).ConfigureAwait(false);
        Dispatcher.Post(() =>
        {
            IsLoading = false;
            if (!result.IsSuccess || result.Value is null)
            {
                ShowError(result.Error);
                return;
            }

            Title = result.Value.Title;
            Author = result.Value.Author;
            Language = result.Value.Language;
            Chapters.Clear();
            foreach (var chapter in result.Value.Chapters)
            {
                var row = new BookChapterRow(chapter);
                row.PropertyChanged += (_, _) =>
                {
                    OnPropertyChanged(nameof(IncludedCount));
                    OnPropertyChanged(nameof(CharacterCount));
                };
                Chapters.Add(row);
            }
            SelectedChapter = Chapters.FirstOrDefault();
            Warnings.Clear();
            foreach (var warning in result.Value.Warnings)
            {
                Warnings.Add(warning);
            }
            OnPropertyChanged(nameof(IncludedCount));
            OnPropertyChanged(nameof(CharacterCount));
        });
    }

    protected override Task RefreshAsync(CancellationToken cancellationToken) => LoadAsync(cancellationToken);

    [RelayCommand] private void SelectAll() => SetAll(true);
    [RelayCommand] private void DeselectAll() => SetAll(false);

    [RelayCommand]
    private async Task SaveAsync(CancellationToken cancellationToken)
    {
        if (string.IsNullOrWhiteSpace(Route.Id))
        {
            return;
        }

        IsSaving = true;
        ErrorMessage = null;
        var update = new BookUpdateRequest(Title.Trim(), Author.Trim(), Language, Chapters.Select(item => item.ToModel()).ToArray());
        var result = await Api.UpdateBookAsync(Route.Id, update, cancellationToken).ConfigureAwait(false);
        Dispatcher.Post(() =>
        {
            IsSaving = false;
            if (result.IsSuccess)
            {
                Notice = "书籍内容已保存。";
            }
            else
            {
                ShowError(result.Error);
            }
        });
    }

    [RelayCommand]
    private async Task CreateTaskAsync(CancellationToken cancellationToken)
    {
        if (IncludedCount == 0)
        {
            ErrorMessage = "请至少选择一个章节。";
            return;
        }

        await SaveAsync(cancellationToken).ConfigureAwait(false);
        if (ErrorMessage is null && Route.Id is { } id)
        {
            await Navigation.NavigateAsync(new Route(RouteKey.CreateJob, id), cancellationToken).ConfigureAwait(false);
        }
    }

    private void SetAll(bool included)
    {
        foreach (var chapter in Chapters)
        {
            chapter.Included = included;
        }
    }
}

public sealed partial class BookChapterRow : ObservableObject
{
    public BookChapterRow(BookChapter chapter)
    {
        Position = chapter.Position;
        Title = chapter.Title;
        Text = chapter.Text;
        Included = chapter.Included;
    }

    public int Position { get; }
    [ObservableProperty] private string _title;
    [ObservableProperty] private string _text;
    [ObservableProperty] private bool _included;
    public string Summary => $"{Text.Length:N0} 字";
    public BookChapter ToModel() => new(Position, Title, Text, Included);
}

public sealed partial class CreateJobViewModel(
    IAudiobookApiClient api,
    INavigationService navigation,
    IUiDispatcher dispatcher) : WorkspacePageViewModel(api, navigation, dispatcher)
{
    public ObservableCollection<VoiceChoice> Voices { get; } = [];
    public ObservableCollection<string> Qualities { get; } = ["fast", "standard", "high"];
    public ObservableCollection<string> Languages { get; } = ["auto", "zh", "en", "ja"];
    public ObservableCollection<string> Bitrates { get; } = ["64k", "96k", "128k"];

    [ObservableProperty] private string _title = string.Empty;
    [ObservableProperty] private string _author = string.Empty;
    [ObservableProperty] private int _chapterCount;
    [ObservableProperty] private int _characterCount;
    [ObservableProperty] private string _voiceMode = "preset";
    [ObservableProperty] private VoiceChoice? _selectedVoice;
    [ObservableProperty] private string _voiceDesign = "沉稳、温暖、清晰的成年女声，适合文学有声书叙述，语速自然，情绪克制";
    [ObservableProperty] private string _language = "auto";
    [ObservableProperty] private string _quality = "standard";
    [ObservableProperty] private string _bitrate = "96k";
    [ObservableProperty] private bool _outputM4A = true;
    [ObservableProperty] private bool _outputM4B = true;
    [ObservableProperty] private int _segmentTargetChars = 280;
    [ObservableProperty] private int _segmentMaxChars = 420;
    [ObservableProperty] private int _pauseSentenceMs = 260;
    [ObservableProperty] private int _pauseParagraphMs = 620;
    [ObservableProperty] private int _pauseChapterMs = 1200;
    [ObservableProperty] private int _seed = 42;
    [ObservableProperty] private bool _showAdvanced;
    [ObservableProperty] private bool _isSubmitting;

    public bool IsPreset => VoiceMode == "preset";
    public bool IsClone => VoiceMode == "clone";
    public bool IsDesign => VoiceMode == "design";

    partial void OnVoiceModeChanged(string value)
    {
        OnPropertyChanged(nameof(IsPreset));
        OnPropertyChanged(nameof(IsClone));
        OnPropertyChanged(nameof(IsDesign));
        SelectedVoice = Voices.FirstOrDefault(item => item.Mode == value);
    }

    protected override async Task LoadAsync(CancellationToken cancellationToken)
    {
        if (string.IsNullOrWhiteSpace(Route.Id))
        {
            ErrorMessage = "请先从书架选择一本书。";
            return;
        }

        IsLoading = true;
        var bookTask = Api.GetBookAsync(Route.Id, cancellationToken);
        var voicesTask = Api.GetVoicesAsync(cancellationToken);
        await Task.WhenAll(bookTask, voicesTask).ConfigureAwait(false);
        var book = await bookTask.ConfigureAwait(false);
        var voices = await voicesTask.ConfigureAwait(false);
        Dispatcher.Post(() =>
        {
            IsLoading = false;
            if (!book.IsSuccess || book.Value is null)
            {
                ShowError(book.Error);
                return;
            }

            Title = book.Value.Title;
            Author = book.Value.Author;
            Language = NormalizeLanguage(book.Value.Language);
            ChapterCount = book.Value.Chapters.Count(item => item.Included);
            CharacterCount = book.Value.Chapters.Where(item => item.Included).Sum(item => item.Text.Length);
            Voices.Clear();
            if (voices.Value is { } response)
            {
                foreach (var voice in response.Presets)
                {
                    Voices.Add(new VoiceChoice(voice.Id, voice.Name, "preset", voice.Description));
                }
                foreach (var voice in response.Custom)
                {
                    Voices.Add(new VoiceChoice(voice.Id, voice.Name, "clone", voice.ReferenceText ?? voice.Notes));
                }
            }
            SelectedVoice = Voices.FirstOrDefault(item => item.Mode == VoiceMode);
        });
    }

    [RelayCommand] private void UsePreset() => VoiceMode = "preset";
    [RelayCommand] private void UseClone() => VoiceMode = "clone";
    [RelayCommand] private void UseDesign() => VoiceMode = "design";
    [RelayCommand] private void ToggleAdvanced() => ShowAdvanced = !ShowAdvanced;

    [RelayCommand]
    private async Task SubmitAsync(CancellationToken cancellationToken)
    {
        if (Route.Id is not { } id)
        {
            return;
        }
        if (!OutputM4A && !OutputM4B)
        {
            ErrorMessage = "请至少选择一种输出格式。";
            return;
        }
        if (VoiceMode != "design" && SelectedVoice is null)
        {
            ErrorMessage = "请选择朗读声音。";
            return;
        }

        IsSubmitting = true;
        var options = new GenerationOptions
        {
            VoiceMode = VoiceMode,
            Speaker = VoiceMode == "preset" ? SelectedVoice?.Id ?? string.Empty : string.Empty,
            VoiceId = VoiceMode == "clone" ? SelectedVoice?.Id : null,
            VoiceDesign = VoiceMode == "design" ? VoiceDesign.Trim() : null,
            Language = Language,
            Quality = Quality,
            Bitrate = Bitrate,
            OutputFormats = new[] { OutputM4A ? "m4a" : null, OutputM4B ? "m4b" : null }.OfType<string>().ToList(),
            SegmentTargetChars = SegmentTargetChars,
            SegmentMaxChars = SegmentMaxChars,
            PauseSentenceMs = PauseSentenceMs,
            PauseParagraphMs = PauseParagraphMs,
            PauseChapterMs = PauseChapterMs,
            Seed = Seed,
        };
        var result = await Api.CreateJobFromBookAsync(id, Title, Author, Language, options, cancellationToken).ConfigureAwait(false);
        Dispatcher.Post(() =>
        {
            IsSubmitting = false;
            if (!result.IsSuccess || result.Value is null)
            {
                ShowError(result.Error);
                return;
            }
            _ = Navigation.NavigateAsync(new Route(RouteKey.Job, result.Value.Id));
        });
    }

    private static string NormalizeLanguage(string value) => value.ToLowerInvariant() switch
    {
        var language when language.StartsWith("zh", StringComparison.Ordinal) => "zh",
        var language when language.StartsWith("en", StringComparison.Ordinal) => "en",
        var language when language.StartsWith("ja", StringComparison.Ordinal) => "ja",
        _ => "auto",
    };
}

public sealed record VoiceChoice(string Id, string Name, string Mode, string Detail);

public sealed partial class TaskListViewModel(
    IAudiobookApiClient api,
    INavigationService navigation,
    IUiDispatcher dispatcher) : WorkspacePageViewModel(api, navigation, dispatcher)
{
    private bool _pollingStarted;
    public ObservableCollection<JobRow> Jobs { get; } = [];

    protected override async Task LoadAsync(CancellationToken cancellationToken)
    {
        await RefreshAsync(cancellationToken).ConfigureAwait(false);
        if (!_pollingStarted)
        {
            _pollingStarted = true;
            _ = PollAsync();
        }
    }

    protected override async Task RefreshAsync(CancellationToken cancellationToken)
    {
        var result = await Api.GetJobsAsync(cancellationToken).ConfigureAwait(false);
        Dispatcher.Post(() =>
        {
            if (!result.IsSuccess)
            {
                ShowError(result.Error);
                return;
            }
            Jobs.Clear();
            foreach (var job in result.Value ?? [])
            {
                Jobs.Add(new JobRow(job, () => Navigation.NavigateAsync(new Route(RouteKey.Job, job.Id))));
            }
        });
    }

    [RelayCommand] private Task GoToBookshelfAsync() => Navigation.NavigateAsync(new Route(RouteKey.Bookshelf));

    private async Task PollAsync()
    {
        using var timer = new PeriodicTimer(TimeSpan.FromSeconds(3));
        try
        {
            while (await timer.WaitForNextTickAsync(LifetimeToken).ConfigureAwait(false))
            {
                await RefreshAsync(LifetimeToken).ConfigureAwait(false);
            }
        }
        catch (OperationCanceledException) when (LifetimeToken.IsCancellationRequested)
        {
        }
    }
}

public sealed class JobRow(JobSummary job, Func<Task> open)
{
    public JobSummary Job { get; } = job;
    public string ProgressText => $"{Job.CompletedSegments}/{Job.TotalSegments} · {Job.Progress:P0}";
    public string UpdatedText => DateTimeOffset.TryParse(Job.UpdatedAt, out var date) ? date.LocalDateTime.ToString("MM-dd HH:mm") : Job.UpdatedAt;
    public IAsyncRelayCommand OpenCommand { get; } = new AsyncRelayCommand(open);
}

public partial class JobDetailViewModel(
    IAudiobookApiClient api,
    INavigationService navigation,
    IUiDispatcher dispatcher,
    IFileDialogService files) : WorkspacePageViewModel(api, navigation, dispatcher)
{
    private bool _pollingStarted;
    public ObservableCollection<JobChapter> Chapters { get; } = [];
    public ObservableCollection<JobOutputRow> Outputs { get; } = [];
    public ObservableCollection<JobEvent> Events { get; } = [];
    public ObservableCollection<ReviewSegmentRow> ReviewSegments { get; } = [];

    [ObservableProperty] private JobDetail? _job;
    [ObservableProperty] private string _actionLabel = string.Empty;
    [ObservableProperty] private bool _canRunAction;
    [ObservableProperty] private bool _isBusy;
    [ObservableProperty] private string _reviewView = "review";
    [ObservableProperty] private int _reviewPage = 1;
    [ObservableProperty] private int _reviewPages;
    [ObservableProperty] private int _reviewTotal;
    [ObservableProperty] private int _acceptedTotal;

    protected override async Task LoadAsync(CancellationToken cancellationToken)
    {
        await RefreshAsync(cancellationToken).ConfigureAwait(false);
        if (!_pollingStarted)
        {
            _pollingStarted = true;
            _ = PollAsync();
        }
    }

    protected override async Task RefreshAsync(CancellationToken cancellationToken)
    {
        if (Route.Id is not { } id)
        {
            ErrorMessage = "未指定任务。";
            return;
        }

        var jobTask = Api.GetJobAsync(id, cancellationToken);
        var reviewTask = Api.GetReviewAsync(id, ReviewPage, 10, ReviewView, cancellationToken);
        await Task.WhenAll(jobTask, reviewTask).ConfigureAwait(false);
        var job = await jobTask.ConfigureAwait(false);
        var review = await reviewTask.ConfigureAwait(false);
        Dispatcher.Post(() =>
        {
            if (!job.IsSuccess || job.Value is null)
            {
                ShowError(job.Error);
                return;
            }
            ApplyJob(job.Value);
            if (review.IsSuccess && review.Value is { } page)
            {
                ApplyReview(page);
            }
        });
    }

    [RelayCommand]
    private async Task RunActionAsync(CancellationToken cancellationToken)
    {
        if (Route.Id is not { } id || ActionFor(Job?.Status) is not { } action)
        {
            return;
        }
        IsBusy = true;
        var result = await Api.RunJobActionAsync(id, action, cancellationToken).ConfigureAwait(false);
        Dispatcher.Post(() =>
        {
            IsBusy = false;
            if (!result.IsSuccess) ShowError(result.Error);
        });
        await RefreshAsync(cancellationToken).ConfigureAwait(false);
    }

    [RelayCommand]
    private async Task DeleteJobAsync(CancellationToken cancellationToken)
    {
        if (Route.Id is not { } id)
        {
            return;
        }
        if (Notice != "再次点击删除任务以确认。")
        {
            Notice = "再次点击删除任务以确认。";
            return;
        }
        var result = await Api.DeleteJobAsync(id, cancellationToken).ConfigureAwait(false);
        if (result.IsSuccess)
        {
            await Navigation.NavigateAsync(new Route(RouteKey.Tasks), cancellationToken).ConfigureAwait(false);
        }
        else
        {
            Dispatcher.Post(() => ShowError(result.Error));
        }
    }

    [RelayCommand] private Task ShowReviewAsync() => SetReviewViewAsync("review");
    [RelayCommand] private Task ShowAcceptedAsync() => SetReviewViewAsync("accepted");
    [RelayCommand] private Task PreviousReviewPageAsync() => ChangeReviewPageAsync(-1);
    [RelayCommand] private Task NextReviewPageAsync() => ChangeReviewPageAsync(1);

    private async Task ResolveSegmentAsync(ReviewSegmentRow row, string action)
    {
        row.IsBusy = true;
        ApiResult<bool> result = action switch
        {
            "accept" => await Api.AcceptSegmentAsync(row.Segment.Id, LifetimeToken).ConfigureAwait(false),
            "reopen" => await Api.ReopenSegmentAsync(row.Segment.Id, LifetimeToken).ConfigureAwait(false),
            _ => await Api.RegenerateSegmentAsync(row.Segment.Id, row.DraftText, LifetimeToken).ConfigureAwait(false),
        };
        Dispatcher.Post(() =>
        {
            row.IsBusy = false;
            if (!result.IsSuccess) ShowError(result.Error);
        });
        await RefreshAsync(LifetimeToken).ConfigureAwait(false);
    }

    private Task PlaySegmentAsync(ReviewSegment segment) =>
        files.OpenUriAsync(Api.GetResourceUri($"/api/segments/{Uri.EscapeDataString(segment.Id)}/audio"));

    private Task DownloadOutputAsync(JobOutput output) => files.SaveAsync(
        $"{Job?.Title ?? "audiobook"}.{output.Format}",
        async (destination, cancellationToken) =>
        {
            var result = await Api.DownloadResourceAsync(
                $"/api/jobs/{Uri.EscapeDataString(Route.Id!)}/outputs/{Uri.EscapeDataString(output.Format)}",
                destination,
                cancellationToken).ConfigureAwait(false);
            if (!result.IsSuccess)
            {
                Dispatcher.Post(() => ShowError(result.Error));
            }
        },
        LifetimeToken);

    private void ApplyJob(JobDetail value)
    {
        Job = value;
        var action = ActionFor(value.Status);
        CanRunAction = action is not null;
        ActionLabel = action switch { "pause" => "暂停", "resume" => "继续", "retry" => "重试", _ => string.Empty };
        Chapters.Clear();
        foreach (var chapter in value.Chapters.Where(item => item.TotalSegments > 0)) Chapters.Add(chapter);
        Outputs.Clear();
        foreach (var output in value.Outputs) Outputs.Add(new JobOutputRow(output, DownloadOutputAsync));
        Events.Clear();
        foreach (var item in value.RecentEvents) Events.Add(item);
    }

    private void ApplyReview(ReviewPage page)
    {
        ReviewPages = page.Pages;
        ReviewTotal = page.ReviewTotal;
        AcceptedTotal = page.AcceptedTotal;
        ReviewSegments.Clear();
        foreach (var item in page.Items)
        {
            ReviewSegments.Add(new ReviewSegmentRow(item, ResolveSegmentAsync, PlaySegmentAsync));
        }
    }

    private async Task SetReviewViewAsync(string view)
    {
        ReviewView = view;
        ReviewPage = 1;
        await RefreshAsync(LifetimeToken).ConfigureAwait(false);
    }

    private async Task ChangeReviewPageAsync(int delta)
    {
        ReviewPage = Math.Clamp(ReviewPage + delta, 1, Math.Max(1, ReviewPages));
        await RefreshAsync(LifetimeToken).ConfigureAwait(false);
    }

    private async Task PollAsync()
    {
        using var timer = new PeriodicTimer(TimeSpan.FromSeconds(3));
        try
        {
            while (await timer.WaitForNextTickAsync(LifetimeToken).ConfigureAwait(false))
            {
                await RefreshAsync(LifetimeToken).ConfigureAwait(false);
            }
        }
        catch (OperationCanceledException) when (LifetimeToken.IsCancellationRequested)
        {
        }
    }

    private static string? ActionFor(string? status) => status switch
    {
        "running" => "pause",
        "paused" => "resume",
        "failed" or "cancelled" => "retry",
        _ => null,
    };
}

public sealed class JobOutputRow(JobOutput output, Func<JobOutput, Task> download)
{
    public JobOutput Output { get; } = output;
    public string SizeText => $"{Output.SizeBytes / 1024d / 1024d:N1} MB";
    public IAsyncRelayCommand DownloadCommand { get; } = new AsyncRelayCommand(() => download(output));
}

public sealed partial class ReviewSegmentRow : ObservableObject
{
    private readonly Func<ReviewSegmentRow, string, Task> _resolve;

    public ReviewSegmentRow(
        ReviewSegment segment,
        Func<ReviewSegmentRow, string, Task> resolve,
        Func<ReviewSegment, Task> play)
    {
        Segment = segment;
        DraftText = segment.ModelText;
        _resolve = resolve;
        PlayCommand = new AsyncRelayCommand(() => play(segment));
    }

    public ReviewSegment Segment { get; }
    public IAsyncRelayCommand PlayCommand { get; }
    [ObservableProperty] private string _draftText;
    [ObservableProperty] private bool _isBusy;
    [RelayCommand] private Task AcceptAsync() => _resolve(this, "accept");
    [RelayCommand] private Task RegenerateAsync() => _resolve(this, "regenerate");
    [RelayCommand] private Task ReopenAsync() => _resolve(this, "reopen");
}

public sealed class SegmentReviewViewModel(
    IAudiobookApiClient api,
    INavigationService navigation,
    IUiDispatcher dispatcher,
    IFileDialogService files) : JobDetailViewModel(api, navigation, dispatcher, files);

public sealed partial class VoicesViewModel(
    IAudiobookApiClient api,
    INavigationService navigation,
    IUiDispatcher dispatcher,
    IFileDialogService files) : WorkspacePageViewModel(api, navigation, dispatcher)
{
    private IStorageFile? _selectedFile;
    public ObservableCollection<PresetVoice> Presets { get; } = [];
    public ObservableCollection<VoiceRow> CustomVoices { get; } = [];

    [ObservableProperty] private string _name = string.Empty;
    [ObservableProperty] private string _referenceText = string.Empty;
    [ObservableProperty] private string _selectedFileName = "尚未选择音频";
    [ObservableProperty] private bool _isSaving;

    protected override Task LoadAsync(CancellationToken cancellationToken) => RefreshAsync(cancellationToken);

    protected override async Task RefreshAsync(CancellationToken cancellationToken)
    {
        var result = await Api.GetVoicesAsync(cancellationToken).ConfigureAwait(false);
        Dispatcher.Post(() =>
        {
            if (!result.IsSuccess || result.Value is null)
            {
                ShowError(result.Error);
                return;
            }
            Presets.Clear();
            foreach (var item in result.Value.Presets) Presets.Add(item);
            CustomVoices.Clear();
            foreach (var item in result.Value.Custom) CustomVoices.Add(new VoiceRow(item, DeleteVoiceAsync));
        });
    }

    [RelayCommand]
    private async Task PickAudioAsync()
    {
        _selectedFile = await files.PickAsync("选择参考音频", ["*.wav", "*.mp3", "*.m4a", "*.flac", "*.ogg"]);
        SelectedFileName = _selectedFile?.Name ?? "尚未选择音频";
    }

    [RelayCommand]
    private async Task SaveVoiceAsync(CancellationToken cancellationToken)
    {
        if (_selectedFile is null || string.IsNullOrWhiteSpace(Name))
        {
            ErrorMessage = "请填写名称并选择参考音频。";
            return;
        }
        IsSaving = true;
        await using var stream = await _selectedFile.OpenReadAsync();
        var result = await Api.CreateVoiceAsync(stream, _selectedFile.Name, Name.Trim(), ReferenceText.Trim(), cancellationToken).ConfigureAwait(false);
        Dispatcher.Post(() =>
        {
            IsSaving = false;
            if (!result.IsSuccess) ShowError(result.Error);
        });
        if (result.IsSuccess)
        {
            Dispatcher.Post(() =>
            {
                Name = string.Empty;
                ReferenceText = string.Empty;
                SelectedFileName = "尚未选择音频";
                _selectedFile = null;
            });
            await RefreshAsync(cancellationToken).ConfigureAwait(false);
        }
    }

    private async Task DeleteVoiceAsync(VoiceRow row)
    {
        if (!row.ConfirmDelete)
        {
            row.ConfirmDelete = true;
            return;
        }
        var result = await Api.DeleteVoiceAsync(row.Voice.Id, LifetimeToken).ConfigureAwait(false);
        Dispatcher.Post(() =>
        {
            if (result.IsSuccess) CustomVoices.Remove(row); else ShowError(result.Error);
        });
    }
}

public sealed partial class VoiceRow(CustomVoice voice, Func<VoiceRow, Task> delete) : ObservableObject
{
    public CustomVoice Voice { get; } = voice;
    public string DeleteLabel => ConfirmDelete ? "确认删除" : "删除";
    [ObservableProperty]
    [NotifyPropertyChangedFor(nameof(DeleteLabel))]
    private bool _confirmDelete;
    [RelayCommand] private Task DeleteAsync() => delete(this);
}

public sealed partial class ModelsViewModel(
    IAudiobookApiClient api,
    INavigationService navigation,
    IUiDispatcher dispatcher) : WorkspacePageViewModel(api, navigation, dispatcher)
{
    public ObservableCollection<ModelProfileRow> Profiles { get; } = [];
    public ObservableCollection<string> Kinds { get; } = ["tts", "asr"];
    public ObservableCollection<string> Providers { get; } = ["local", "dashscope", "openai", "generic"];
    public ObservableCollection<string> Roles { get; } = ["preset", "clone", "design"];

    [ObservableProperty] private ModelProfileRow? _selectedProfile;
    [ObservableProperty] private string? _editingId;
    [ObservableProperty] private string _name = string.Empty;
    [ObservableProperty] private string _kind = "tts";
    [ObservableProperty] private string _role = "preset";
    [ObservableProperty] private string _provider = "local";
    [ObservableProperty] private string _model = string.Empty;
    [ObservableProperty] private string _apiUrl = string.Empty;
    [ObservableProperty] private string _apiKey = string.Empty;
    [ObservableProperty] private bool _fallbackLocal;
    [ObservableProperty] private string _localModel = string.Empty;
    [ObservableProperty] private string _localUrl = "http://127.0.0.1:8791";
    [ObservableProperty] private string _requestTemplate = string.Empty;
    [ObservableProperty] private string _responsePath = string.Empty;
    [ObservableProperty] private string _extraHeaders = string.Empty;
    [ObservableProperty] private bool _isSaving;

    partial void OnKindChanged(string value)
    {
        Roles.Clear();
        foreach (var roleValue in value == "tts" ? new[] { "preset", "clone", "design" } : new[] { "small", "medium" }) Roles.Add(roleValue);
        if (!Roles.Contains(Role)) Role = Roles[0];
        if (EditingId is null) LocalUrl = value == "tts" ? "http://127.0.0.1:8791" : "http://127.0.0.1:8792";
    }

    partial void OnSelectedProfileChanged(ModelProfileRow? value)
    {
        if (value is null) return;
        LoadForm(value.Profile);
    }

    protected override Task LoadAsync(CancellationToken cancellationToken) => RefreshAsync(cancellationToken);

    protected override async Task RefreshAsync(CancellationToken cancellationToken)
    {
        var result = await Api.GetModelProfilesAsync(cancellationToken).ConfigureAwait(false);
        Dispatcher.Post(() =>
        {
            if (!result.IsSuccess || result.Value is null)
            {
                ShowError(result.Error);
                return;
            }
            Profiles.Clear();
            foreach (var profile in result.Value.Items)
            {
                Profiles.Add(new ModelProfileRow(profile, ApplyAsync, DeleteAsync));
            }
        });
    }

    [RelayCommand] private void NewProfile() => ClearForm();

    [RelayCommand]
    private async Task SaveProfileAsync(CancellationToken cancellationToken)
    {
        IsSaving = true;
        ErrorMessage = null;
        var input = BuildInput();
        var result = EditingId is { } id
            ? await Api.UpdateModelProfileAsync(id, input, cancellationToken).ConfigureAwait(false)
            : await Api.CreateModelProfileAsync(input, cancellationToken).ConfigureAwait(false);
        Dispatcher.Post(() =>
        {
            IsSaving = false;
            if (result.IsSuccess) Notice = EditingId is null ? "模型已添加。" : "模型配置已更新。"; else ShowError(result.Error);
        });
        if (result.IsSuccess) await RefreshAsync(cancellationToken).ConfigureAwait(false);
    }

    private async Task ApplyAsync(ModelProfileRow row)
    {
        var result = await Api.ApplyModelProfileAsync(row.Profile.Id, LifetimeToken).ConfigureAwait(false);
        Dispatcher.Post(() =>
        {
            if (result.IsSuccess) Notice = $"已启用“{row.Profile.Name}”，重启服务后生效。"; else ShowError(result.Error);
        });
        if (result.IsSuccess) await RefreshAsync(LifetimeToken).ConfigureAwait(false);
    }

    private async Task DeleteAsync(ModelProfileRow row)
    {
        if (!row.ConfirmDelete)
        {
            row.ConfirmDelete = true;
            return;
        }
        var result = await Api.DeleteModelProfileAsync(row.Profile.Id, LifetimeToken).ConfigureAwait(false);
        Dispatcher.Post(() =>
        {
            if (result.IsSuccess) Profiles.Remove(row); else ShowError(result.Error);
        });
    }

    private void LoadForm(ModelProfile profile)
    {
        EditingId = profile.Id;
        Name = profile.Name; Kind = profile.Kind; Role = profile.Role; Provider = profile.Provider; Model = profile.Model;
        ApiUrl = profile.ApiUrl; ApiKey = profile.ApiKey; FallbackLocal = profile.FallbackLocal; LocalModel = profile.LocalModel;
        LocalUrl = profile.LocalUrl; RequestTemplate = profile.RequestTemplate; ResponsePath = profile.ResponsePath; ExtraHeaders = profile.ExtraHeaders;
    }

    private void ClearForm()
    {
        SelectedProfile = null; EditingId = null; Name = string.Empty; Kind = "tts"; Role = "preset"; Provider = "local";
        Model = string.Empty; ApiUrl = string.Empty; ApiKey = string.Empty; FallbackLocal = false; LocalModel = string.Empty;
        LocalUrl = "http://127.0.0.1:8791"; RequestTemplate = string.Empty; ResponsePath = string.Empty; ExtraHeaders = string.Empty;
    }

    private ModelProfileInput BuildInput() => new()
    {
        Name = Name.Trim(), Kind = Kind, Role = Role, Provider = Provider, Model = Model.Trim(), ApiUrl = ApiUrl.Trim(), ApiKey = ApiKey,
        FallbackLocal = FallbackLocal, LocalModel = LocalModel.Trim(), LocalUrl = LocalUrl.Trim(), RequestTemplate = RequestTemplate,
        ResponsePath = ResponsePath.Trim(), ExtraHeaders = ExtraHeaders,
    };
}

public sealed partial class ModelProfileRow(ModelProfile profile, Func<ModelProfileRow, Task> apply, Func<ModelProfileRow, Task> delete) : ObservableObject
{
    public ModelProfile Profile { get; } = profile;
    public string RouteText => $"{Profile.Kind.ToUpperInvariant()} · {Profile.Role}";
    public string DeleteLabel => ConfirmDelete ? "确认删除" : "删除";
    [ObservableProperty]
    [NotifyPropertyChangedFor(nameof(DeleteLabel))]
    private bool _confirmDelete;
    [RelayCommand] private Task ApplyAsync() => apply(this);
    [RelayCommand] private Task DeleteAsync() => delete(this);
}

public sealed partial class SettingsViewModel(
    IAudiobookApiClient api,
    INavigationService navigation,
    IUiDispatcher dispatcher) : WorkspacePageViewModel(api, navigation, dispatcher)
{
    public ObservableCollection<RuntimeFieldRow> Fields { get; } = [];
    public ObservableCollection<HealthComponentRow> Health { get; } = [];
    [ObservableProperty] private string _configPath = string.Empty;
    [ObservableProperty] private bool _isSaving;

    protected override async Task LoadAsync(CancellationToken cancellationToken)
    {
        await RefreshAsync(cancellationToken).ConfigureAwait(false);
    }

    protected override async Task RefreshAsync(CancellationToken cancellationToken)
    {
        var settingsTask = Api.GetRuntimeSettingsAsync(cancellationToken);
        var healthTask = Api.GetHealthAsync(cancellationToken);
        await Task.WhenAll(settingsTask, healthTask).ConfigureAwait(false);
        var settings = await settingsTask.ConfigureAwait(false);
        var health = await healthTask.ConfigureAwait(false);
        Dispatcher.Post(() =>
        {
            if (settings.IsSuccess && settings.Value is { } payload)
            {
                ConfigPath = payload.ConfigPath;
                Fields.Clear();
                foreach (var item in payload.Fields) Fields.Add(new RuntimeFieldRow(item));
            }
            else ShowError(settings.Error);

            Health.Clear();
            if (health.Value is { } snapshot)
            {
                foreach (var pair in snapshot.Components.OrderBy(item => item.Key))
                    Health.Add(new HealthComponentRow(pair.Key, pair.Value.Status, pair.Value.Detail));
            }
        });
    }

    [RelayCommand]
    private async Task SaveSettingsAsync(CancellationToken cancellationToken)
    {
        var values = new Dictionary<string, JsonElement>(StringComparer.Ordinal);
        foreach (var field in Fields.Where(item => !item.OverriddenByEnvironment))
        {
            if (!field.TryGetJsonValue(out var value, out var error))
            {
                ErrorMessage = error;
                return;
            }
            values[field.Key] = value;
        }
        IsSaving = true;
        var result = await Api.UpdateRuntimeSettingsAsync(new RuntimeSettingsUpdate(values), cancellationToken).ConfigureAwait(false);
        Dispatcher.Post(() =>
        {
            IsSaving = false;
            if (result.IsSuccess) Notice = "运行设置已保存，重启服务后生效。"; else ShowError(result.Error);
        });
    }
}

public sealed partial class RuntimeFieldRow : ObservableObject
{
    public RuntimeFieldRow(RuntimeField field)
    {
        Key = field.Key; Label = field.Label; Group = field.Group; Type = field.Type; Choices = field.Choices ?? [];
        Minimum = field.Minimum; Maximum = field.Maximum; Hint = field.Hint; OverriddenByEnvironment = field.OverriddenByEnvironment;
        if (Type == "bool") BoolValue = field.Value.ValueKind == JsonValueKind.True;
        else TextValue = field.Value.ToString();
    }

    public string Key { get; }
    public string Label { get; }
    public string Group { get; }
    public string Type { get; }
    public IReadOnlyList<string> Choices { get; }
    public double? Minimum { get; }
    public double? Maximum { get; }
    public string? Hint { get; }
    public bool OverriddenByEnvironment { get; }
    public bool IsBoolean => Type == "bool";
    public bool IsSelection => Type == "select";
    public bool IsText => !IsBoolean && !IsSelection;
    [ObservableProperty] private string _textValue = string.Empty;
    [ObservableProperty] private bool _boolValue;

    public bool TryGetJsonValue(out JsonElement value, out string? error)
    {
        error = null;
        if (IsBoolean)
        {
            value = ParseElement(BoolValue ? "true" : "false");
            return true;
        }
        if (Type == "int" && long.TryParse(TextValue, NumberStyles.Integer, CultureInfo.InvariantCulture, out var integer))
        {
            value = ParseElement(integer.ToString(CultureInfo.InvariantCulture));
            return true;
        }
        if (Type == "float" && double.TryParse(TextValue, NumberStyles.Float, CultureInfo.InvariantCulture, out var number))
        {
            value = ParseElement(number.ToString("R", CultureInfo.InvariantCulture));
            return true;
        }
        if (Type is "int" or "float")
        {
            value = default;
            error = $"{Label} 必须是有效数字。";
            return false;
        }
        value = ParseElement($"\"{JsonEncodedText.Encode(TextValue)}\"");
        return true;
    }

    private static JsonElement ParseElement(string json)
    {
        using var document = JsonDocument.Parse(json);
        return document.RootElement.Clone();
    }
}
