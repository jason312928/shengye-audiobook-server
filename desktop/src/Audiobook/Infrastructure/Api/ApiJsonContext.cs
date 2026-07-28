using System.Text.Json.Serialization;
using Audiobook.Application.Models;

namespace Audiobook.Infrastructure.Api;

[JsonSourceGenerationOptions(PropertyNamingPolicy = JsonKnownNamingPolicy.CamelCase)]
[JsonSerializable(typeof(HealthResponseDto))]
[JsonSerializable(typeof(VersionResponseDto))]
[JsonSerializable(typeof(ErrorResponseDto))]
[JsonSerializable(typeof(SegmentTextRequestDto))]
[JsonSerializable(typeof(CommandResponseDto))]
[JsonSerializable(typeof(IReadOnlyList<BookshelfBook>))]
[JsonSerializable(typeof(BookshelfBookDetail))]
[JsonSerializable(typeof(BookshelfBook))]
[JsonSerializable(typeof(BookUpdateRequest))]
[JsonSerializable(typeof(GenerationOptions))]
[JsonSerializable(typeof(IReadOnlyList<JobSummary>))]
[JsonSerializable(typeof(JobDetail))]
[JsonSerializable(typeof(ReviewPage))]
[JsonSerializable(typeof(VoicesResponse))]
[JsonSerializable(typeof(RuntimeSettings))]
[JsonSerializable(typeof(RuntimeSettingsUpdate))]
[JsonSerializable(typeof(ModelProfilesResponse))]
[JsonSerializable(typeof(ModelProfile))]
[JsonSerializable(typeof(ModelProfileInput))]
internal sealed partial class ApiJsonContext : JsonSerializerContext;
