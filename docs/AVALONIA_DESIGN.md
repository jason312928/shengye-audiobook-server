# Avalonia Desktop 设计方案

状态：Proposed
适用范围：Audiobook 原生桌面客户端
目标平台：Windows、macOS、Linux
服务端：现有 Go Controller + Python 推理服务 + SQLite

## 1. 背景

Audiobook 当前由 Vue Web 前端、Go Controller、Python TTS/ASR 推理服务和
FFmpeg 组成。Go Controller 已经提供书架、任务、片段审核、声音、模型、设置、
健康检查和产物下载等 HTTP API。

Avalonia Desktop 的定位是完整的原生操作界面。模型推理、任务调度、业务状态机、
数据库和音频文件仍运行在服务器。桌面客户端通过 HTTPS 访问服务器，因此用户可以
在日常电脑上管理一台带 GPU 的远程服务器。

本设计不要求立即删除 Vue。迁移期间 Vue 继续作为浏览器入口和服务器应急管理界面，
等 Avalonia 覆盖全部工作流后再单独决定是否移除。

## 2. 设计目标

- 使用 Avalonia 完整实现日常管理 UI。
- 同一客户端支持本机服务器、局域网服务器和远程服务器。
- 服务端是任务和配置状态的唯一事实来源。
- 网络断开后客户端可明确显示离线状态，并在恢复后重新同步。
- 不在客户端保存模型服务密钥、SQLite 数据或服务器文件路径。
- 支持书籍上传、任务管理、片段试听审核和最终产物下载。
- 保持 Go/Python 现有职责边界，不在 C# 中重新实现任务状态机。
- 桌面端界面适合长时间、重复操作，强调信息密度和可扫描性。

## 3. 非目标

- 不使用 Avalonia 重写 Go Controller 或 Python 推理服务。
- 不让桌面端直接访问服务器 SQLite。
- 不让桌面端直接调用 TTS/ASR Python 端口。
- 第一阶段不实现完全离线的任务编辑和延迟提交。
- 第一阶段不要求多用户协作、权限角色或云端账号体系。
- 不把 Avalonia Browser/WASM 作为主要发布目标。

## 4. 总体架构

```mermaid
flowchart LR
    D["Avalonia Desktop"] -->|"HTTPS + Bearer Token"| P["Caddy / Nginx"]
    P -->|"HTTP 127.0.0.1:8787"| G["Go Controller"]
    G --> DB["SQLite WAL"]
    G --> TTS["Python TTS :8791"]
    G --> ASR["Python ASR :8792"]
    G --> F["FFmpeg"]
    G --> FS["书籍、片段和输出文件"]
```

### 4.1 边界

| 组件 | 职责 |
|---|---|
| Avalonia Desktop | 展示、输入、导航、客户端缓存、连接状态、文件上传下载、音频播放 |
| 反向代理 | TLS、请求大小、连接超时、可选访问控制 |
| Go Controller | API、业务校验、状态机、任务队列、数据库访问、Worker 生命周期 |
| Python TTS/ASR | 模型加载和推理 |
| SQLite/文件系统 | 服务端持久化 |

桌面端只依赖公开 `/api/*` 接口。任何需要业务判断的操作都提交给 Go Controller，
客户端只使用服务端返回的最新状态决定按钮是否可用。

## 5. 推荐技术组合

版本选择以开发时的 Avalonia 稳定版和 .NET LTS 为准，所有 NuGet 包锁定具体版本。

| 能力 | 推荐方案 | 说明 |
|---|---|---|
| UI | Avalonia | 原生跨平台桌面 UI |
| MVVM | CommunityToolkit.Mvvm | 属性和命令源生成，复杂度较低 |
| DI | Microsoft.Extensions.DependencyInjection | 应用级服务装配 |
| 配置 | Microsoft.Extensions.Configuration | 非敏感客户端设置 |
| HTTP | HttpClientFactory | 连接复用、Handler 管线、超时控制 |
| JSON | System.Text.Json | DTO 使用显式序列化策略 |
| 弹性 | Microsoft.Extensions.Http.Resilience 或 Polly | 只对安全请求自动重试 |
| 列表 | Avalonia.Controls.DataGrid | 任务、模型、章节等密集数据 |
| 音频 | LibVLCSharp.Avalonia | 跨平台片段试听 |
| 日志 | Serilog | 本地结构化诊断日志 |
| 测试 | xUnit + NSubstitute | ViewModel、服务与 API 适配测试 |

第一版不引入 ReactiveUI。当前需求以页面状态、异步命令和服务端同步为主，
CommunityToolkit.Mvvm 足够。如果以后出现大量跨页面响应式数据流，再针对局部能力评估。

## 6. Solution 结构

```text
desktop/
├── Audiobook.Desktop.sln
├── Directory.Build.props
├── src/
│   ├── Audiobook.Desktop/
│   │   ├── Program.cs
│   │   ├── App.axaml
│   │   ├── App.axaml.cs
│   │   ├── Views/
│   │   ├── Controls/
│   │   ├── Styles/
│   │   ├── Converters/
│   │   └── Assets/
│   ├── Audiobook.Presentation/
│   │   ├── ViewModels/
│   │   ├── Navigation/
│   │   ├── Dialogs/
│   │   └── Notifications/
│   ├── Audiobook.Application/
│   │   ├── Abstractions/
│   │   ├── Models/
│   │   └── Services/
│   └── Audiobook.Infrastructure/
│       ├── Api/
│       ├── Authentication/
│       ├── Audio/
│       ├── Configuration/
│       ├── Downloads/
│       └── Diagnostics/
└── tests/
    ├── Audiobook.Presentation.Tests/
    └── Audiobook.Infrastructure.Tests/
```

### 6.1 依赖方向

```text
Desktop          -> Presentation, Application, Infrastructure
Presentation     -> Application
Infrastructure   -> Application
Application      -> 无其他本项目依赖
```

- `Desktop` 包含 Avalonia 入口、View、样式和平台装配。
- `Presentation` 包含 ViewModel、导航模型、对话框请求和通知模型。
- `Application` 定义客户端用例、接口和与 UI 无关的模型。
- `Infrastructure` 实现 HTTP、凭据存储、下载和音频播放。

客户端不需要复制一套完整领域模型。DTO 和展示模型可以分开，但 Go 领域状态仍是权威定义。

## 7. 应用装配

应用只有一个组合根，位于 `Program.cs` 或独立的 `Bootstrapper`。ViewModel 不通过
Service Locator 获取依赖，也不直接 `new HttpClient()`。

```csharp
services.AddSingleton<IServerProfileService, ServerProfileService>();
services.AddSingleton<ICredentialStore, PlatformCredentialStore>();
services.AddSingleton<IBackendConnectionService, BackendConnectionService>();
services.AddSingleton<ITaskMonitorService, TaskMonitorService>();
services.AddSingleton<IAudioPlaybackService, VlcAudioPlaybackService>();
services.AddSingleton<INavigationService, NavigationService>();

services.AddTransient<BookshelfViewModel>();
services.AddTransient<BookEditorViewModel>();
services.AddTransient<CreateJobViewModel>();
services.AddTransient<TaskListViewModel>();
services.AddTransient<JobDetailViewModel>();
services.AddTransient<VoicesViewModel>();
services.AddTransient<ModelsViewModel>();
services.AddTransient<SettingsViewModel>();
```

ViewModel 默认按导航生命周期创建。连接服务、任务监控、音频播放和导航服务为单例。

## 8. 界面信息架构

### 8.1 主窗口

主窗口采用稳定的工作台布局：

```text
┌──────────────────────────────────────────────────────────────┐
│ 服务器：GPU Server       在线         搜索       通知   设置 │
├──────────────┬───────────────────────────────────────────────┤
│ 书架         │ 页面标题                         页面级操作   │
│ 新建任务     ├───────────────────────────────────────────────┤
│ 任务         │                                               │
│ 声音         │ 当前页面内容                                  │
│ 模型         │                                               │
│ 设置         │                                               │
├──────────────┴───────────────────────────────────────────────┤
│ 后台状态 / 下载进度 / 非阻塞错误                             │
└──────────────────────────────────────────────────────────────┘
```

- 左侧导航宽度固定，窗口较窄时折叠为图标导航。
- 顶栏始终显示当前服务器和连接状态。
- 页面标题使用普通工作台字号，不使用营销式大标题。
- 表格、表单和审核工具使用紧凑间距。
- 页面区域不包装成浮动大卡片，也不嵌套卡片。
- 破坏性操作必须使用确认对话框并明确显示目标名称。

### 8.2 页面映射

| 路由键 | View | ViewModel | 主要职责 |
|---|---|---|---|
| `bookshelf` | BookshelfView | BookshelfViewModel | 书籍列表、导入、删除、打开编辑 |
| `book/{id}` | BookEditorView | BookEditorViewModel | 元数据和章节编辑 |
| `create/{bookId}` | CreateJobView | CreateJobViewModel | 声音、质量、输出和分段参数 |
| `tasks` | TaskListView | TaskListViewModel | 状态筛选、进度、批量刷新 |
| `task/{id}` | JobDetailView | JobDetailViewModel | 任务控制、章节、事件、产物 |
| `task/{id}/review` | SegmentReviewView | SegmentReviewViewModel | 试听、文本修改、接受、重生成 |
| `voices` | VoicesView | VoicesViewModel | 预设音色和克隆声音 |
| `models` | ModelsView | ModelsViewModel | TTS/ASR 模型配置与应用 |
| `settings` | SettingsView | SettingsViewModel | 服务端运行设置 |
| `connections` | ConnectionsView | ConnectionsViewModel | 服务器配置和连接测试 |

### 8.3 导航

使用客户端 `NavigationService` 保存当前导航项和有限返回栈。导航参数只保存稳定 ID，
不把完整 DTO 放入导航状态。打开页面后重新从服务端加载对象。

```csharp
public interface INavigationService
{
    object? Current { get; }
    bool CanGoBack { get; }
    Task NavigateAsync(Route route, CancellationToken cancellationToken = default);
    Task GoBackAsync(CancellationToken cancellationToken = default);
}
```

切换服务器时清空页面缓存和返回栈，停止当前任务监控与音频播放，然后导航到书架。

## 9. ViewModel 约定

所有页面 ViewModel 统一包含：

- `IsLoading`：首次或整页加载。
- `IsRefreshing`：已有内容上的后台刷新。
- `ErrorMessage`：可恢复的页面级错误。
- `LoadCommand`、`RefreshCommand`：显式加载入口。
- 页面关闭时使用 `CancellationTokenSource` 取消在途请求。
- 命令执行期间禁止重复提交，但不阻塞无关操作。

不要通过异常控制正常 UI 状态。API 错误统一转换为客户端错误类型：

```csharp
public abstract record ApiError
{
    public sealed record Unauthorized : ApiError;
    public sealed record Forbidden : ApiError;
    public sealed record NotFound(string Message) : ApiError;
    public sealed record Conflict(string Message) : ApiError;
    public sealed record Validation(string Message) : ApiError;
    public sealed record Offline(string Message) : ApiError;
    public sealed record Server(string Message, string? RequestId) : ApiError;
}
```

`409 Conflict` 应重新加载对象并显示服务端信息，因为这通常表示任务状态已变化。

## 10. 服务器连接设计

### 10.1 Server Profile

客户端支持保存多个服务器，但同一窗口一次只连接一个服务器。

```csharp
public sealed record ServerProfile(
    Guid Id,
    string Name,
    Uri BaseUri,
    string CredentialId,
    bool AllowInvalidCertificate = false);
```

要求：

- `BaseUri` 必须是绝对 URI。
- 非 loopback 地址默认只允许 `https`。
- 正式构建中不得允许无效证书；该选项只能用于显式启用的开发模式。
- Token 不写入 Profile，只保存凭据系统中的引用 ID。
- 最近使用的服务器 ID 可以写入普通客户端配置。

### 10.2 凭据存储

定义统一接口并分别实现：

```csharp
public interface ICredentialStore
{
    Task<string?> GetTokenAsync(string credentialId, CancellationToken ct);
    Task SetTokenAsync(string credentialId, string token, CancellationToken ct);
    Task DeleteTokenAsync(string credentialId, CancellationToken ct);
}
```

| 平台 | 存储 |
|---|---|
| Windows | Credential Manager |
| macOS | Keychain |
| Linux | Secret Service/libsecret |

如果 Linux 环境没有可用的 Secret Service，客户端应要求用户每次启动输入 Token，
而不是自动降级为明文文件。

### 10.3 连接状态

```text
Unknown -> Connecting -> Online
                  \----> Unauthorized
                  \----> Offline
Online -> Degraded -> Online
Online/Degraded -> Offline -> Connecting
```

`BackendConnectionService` 定期调用健康检查，但只有窗口处于活动状态或存在活跃任务时
保持较高频率。推荐间隔：

- 在线且有活跃任务：5 秒。
- 在线且无活跃任务：30 秒。
- 离线重连：2、5、10、20、30 秒退避，之后保持 30 秒。
- 用户点击“重新连接”时立即尝试一次。

网络在线不等于推理服务健康。客户端分别展示 Controller、TTS、ASR、磁盘等
`/api/health` 组件状态。

## 11. HTTP API 客户端

### 11.1 Handler 管线

```text
HttpClient
  -> User-Agent / Client-Version
  -> Bearer Token
  -> X-Request-ID
  -> Structured Logging
  -> Safe Request Resilience
  -> SocketsHttpHandler
```

每个请求发送：

```http
Authorization: Bearer <token>
X-Request-ID: <uuid>
User-Agent: Audiobook-Desktop/<version> (<os>)
```

日志不得记录 Authorization、服务端模型 API Key、书籍全文或声音参考音频内容。

### 11.2 超时

不要为整个客户端设置一个过长的全局超时。按操作分类：

| 操作 | 建议超时 |
|---|---|
| 健康检查、列表、详情 | 15 秒 |
| 设置和普通命令 | 30 秒 |
| TXT/EPUB 上传 | 10 分钟，并显示上传进度 |
| 声音参考文件上传 | 10 分钟，并显示上传进度 |
| 音频/产物下载 | 由 CancellationToken 控制，不设短超时 |

### 11.3 重试

只自动重试可安全重复的读取请求：

- `GET`、`HEAD` 可以对连接失败、`408`、`429` 和部分 `5xx` 做有限重试。
- `POST`、`PUT`、`PATCH`、`DELETE` 默认不自动重试。
- 创建任务后如果响应丢失，客户端先刷新任务列表，不直接再次提交。
- 后端增加 Idempotency Key 后，指定写操作才可安全重试。

### 11.4 DTO

- DTO 保持与 Go JSON 字段一致，使用显式 `[JsonPropertyName]` 或统一 snake_case 策略。
- 时间统一解析为 `DateTimeOffset`。
- 状态字段使用可容忍未知值的转换器，避免服务端新增状态导致整个页面反序列化失败。
- 不把服务端物理路径当作客户端可访问地址。
- 音频和产物始终通过 API 路径访问。

## 12. 现有 API 映射

| 客户端能力 | HTTP API |
|---|---|
| 健康检查 | `GET /api/health` |
| 书籍预览 | `POST /api/books/preview` |
| 书架 | `GET/POST /api/bookshelf` |
| 书籍详情 | `GET/PUT/DELETE /api/bookshelf/:id` |
| 从书架创建任务 | `POST /api/bookshelf/:id/create-job` |
| 任务列表和详情 | `GET /api/jobs`、`GET /api/jobs/:id` |
| 任务控制 | `POST /api/jobs/:id/:action` |
| 删除任务 | `DELETE /api/jobs/:id` |
| 任务事件 | `GET /api/jobs/:id/events` |
| 审核列表 | `GET /api/jobs/:id/segments/review` |
| 修改并重生成 | `PATCH /api/segments/:id/regenerate` |
| 接受或重开 | `POST /api/segments/:id/accept|reopen` |
| 片段试听 | `GET /api/segments/:id/audio` |
| 成品下载 | `GET /api/jobs/:id/outputs/:format` |
| 声音 | `GET/POST/DELETE /api/voices` |
| 运行设置 | `GET/PUT /api/settings/runtime` |
| 模型配置 | `/api/models` 相关接口 |

当前 `GET /api/jobs/:id/events` 是事件列表查询，不是真正的流式事件接口。

## 13. 状态同步

### 13.1 第一阶段：轮询

`TaskMonitorService` 是唯一的周期刷新入口，页面不各自创建 Timer。

```csharp
public interface ITaskMonitorService
{
    IObservable<TaskSnapshot> Snapshots { get; }
    IDisposable WatchJob(string jobId);
    Task RefreshNowAsync(CancellationToken cancellationToken = default);
}
```

实现可以不依赖 ReactiveUI，内部使用 `PeriodicTimer`，通过普通事件或轻量 observable
发布不可变快照。监控服务聚合当前订阅：

- 任务列表打开时刷新 `/api/jobs`。
- 任务详情打开时同时刷新该任务详情。
- 存在 queued/running/pausing/cancelling/assembling 状态时使用 2 至 5 秒间隔。
- 全部任务静止后降低频率或停止，等待手动刷新。
- 应用进入后台时降低频率。

轮询结果采用“新快照替换旧快照”，不要在客户端模拟服务端状态转换。

### 13.2 后续阶段：SSE

后端增加认证后的事件流：

```http
GET /api/events?after=<event-id>
Accept: text/event-stream
```

建议事件结构：

```json
{
  "id": 12345,
  "type": "job.updated",
  "job_id": "...",
  "occurred_at": "2026-07-27T12:00:00Z"
}
```

事件只作为“某对象已变化”的提示。客户端收到事件后拉取权威资源，而不是依赖事件
负载拼装完整状态。SSE 断线后使用最后事件 ID 恢复；无法恢复时执行全量刷新。

## 14. 文件上传与下载

### 14.1 上传

- 使用流式 `MultipartFormDataContent`，不要一次性把大文件读入内存。
- 客户端先做扩展名和空文件检查，服务端继续执行最终安全校验。
- 显示文件名、大小、已上传字节、速率和取消按钮。
- 上传过程中窗口关闭时提示用户，允许取消或继续后台上传。
- 不把本地路径写入日志。

### 14.2 下载

- 用户通过系统文件选择器决定保存位置。
- 先写入同目录的临时文件，下载完成后原子重命名。
- 取消或失败后清理临时文件。
- 显示下载进度；服务器未返回 Content-Length 时显示不确定进度。
- 已存在文件必须询问覆盖，不进行静默覆盖。

## 15. 音频试听

`IAudioPlaybackService` 负责全应用唯一播放会话：

```csharp
public interface IAudioPlaybackService
{
    PlaybackState State { get; }
    Task PlaySegmentAsync(string segmentId, CancellationToken ct);
    void Pause();
    void Stop();
    void Seek(TimeSpan position);
}
```

- 播放地址由 API 客户端生成，并携带认证信息。
- 如果播放器库不方便为媒体请求添加 Header，则由客户端通过认证 HTTP 下载到受控临时目录后播放。
- 切换服务器、退出登录或删除正在播放的片段时立即停止播放并清理临时文件。
- 审核页面支持播放/暂停、进度、当前时间、总时长和音量。
- 第一阶段不制作波形；后续如确有审核效率收益再增加。

## 16. 设置和模型编辑

- 表单加载后保存服务端返回的原始快照。
- 只有发生改变时启用“保存”。
- 服务端提供的字段类型、范围、选项和环境变量覆盖状态决定控件形式。
- `overridden_by_env=true` 的字段只读，并明确显示由环境变量控制。
- Provider API Key 不得通过模型或设置 DTO 回传完整内容。读取接口只返回
  `has_api_key` 或掩码；更新时空值表示保留原密钥，显式清除使用独立字段或操作。
- API Key 不出现在客户端日志、错误详情、诊断导出和普通配置中。
- 应用模型配置后如果返回 `restart_required=true`，显示持久通知，但不假装已经生效。
- 离开未保存表单时显示放弃更改确认。

## 17. 安全设计

当前 Go API 可以监听 `0.0.0.0:8787`，但在没有认证和 TLS 的情况下不得直接暴露公网。

### 17.1 推荐部署

公网或正式环境：

```text
Internet/VPN -> HTTPS :443 -> Caddy/Nginx -> 127.0.0.1:8787
                                               -> 127.0.0.1:8791/8792
```

- Go Controller 绑定 `127.0.0.1:8787`。
- Python TTS/ASR 只绑定 loopback。
- 防火墙只开放 `443`，SSH 使用受控来源或 VPN。
- Caddy/Nginx 设置合理的上传大小和长下载超时。
- 个人部署优先考虑 Tailscale；即使使用 VPN，也建议保留 API Token。

### 17.2 API 认证

第一阶段增加静态 Personal Access Token：

- 服务端只保存 Token 哈希。
- Token 至少 256 bit 随机生成，只在创建时显示一次。
- 所有 `/api/*` 接口默认需要 `Authorization: Bearer`。
- `/api/health` 是否匿名开放由配置决定，默认也需要认证。
- 日志中禁止记录 Token。
- 比较 Token 哈希时使用恒定时间比较。

如果未来引入多用户，再升级为短期 Access Token + Refresh Token，并增加资源归属和角色。

### 17.3 CORS

原生 Avalonia 客户端不受浏览器 CORS 限制，不需要为它开放跨域来源。保留 Vue 时，
Vue 推荐继续由 Go 或同一反向代理同源提供。不要用 `Access-Control-Allow-Origin: *`
代替认证。

## 18. 建议补充的服务端能力

Avalonia 第一版可使用现有 API，但正式远程客户端建议增加：

1. API Bearer Token 中间件。
2. `GET /api/version`：返回服务端版本、API 版本和功能能力。
3. `GET /api/events`：全局 SSE 事件流。
4. 创建任务等接口支持 `Idempotency-Key`。
5. 下载接口提供稳定的 Content-Length、Content-Disposition 和 ETag。
6. 错误响应统一包含 `code`、`detail` 和 `request_id`。
7. 明确的 API 版本兼容策略。
8. 模型和设置读取接口不再返回完整 Provider API Key，改为返回是否已配置。

推荐版本响应：

```json
{
  "server_version": "0.3.0",
  "api_version": 1,
  "minimum_desktop_version": "0.1.0",
  "capabilities": ["sse", "idempotency", "authenticated-media"]
}
```

客户端不能只比较服务端产品版本，应基于 `api_version` 和 `capabilities` 决定是否启用功能。

## 19. 客户端配置和本地数据

普通配置保存在用户应用数据目录：

```text
Audiobook/
├── settings.json
├── logs/
├── cache/
└── downloads-state/
```

允许保存：

- 服务器 Profile，不包含 Token。
- 当前服务器 ID。
- 主题、窗口大小、表格列宽和最后使用目录。
- 可重新获取的短期缓存。
- 未完成下载的非敏感元数据。

禁止保存：

- 明文 Token。
- 服务端模型 Provider API Key。
- 书籍全文的长期副本。
- 服务器 SQLite 或内部物理路径。

缓存必须带服务器 Profile ID，防止切换服务器后展示上一台服务器的数据。

## 20. 日志和诊断

- 默认保留滚动日志，例如 7 天或总计 100 MB。
- 每个 API 请求记录方法、路径模板、状态码、耗时和 Request ID。
- 不记录请求正文、Authorization、API Key、书籍正文和参考音频。
- 提供“打开日志目录”和“导出诊断信息”操作。
- 导出前再次执行敏感字段过滤。
- UI 未处理异常写入日志并显示可恢复错误页面，避免整个应用退出。

## 21. 可访问性和本地化

- 所有图标按钮设置可访问名称和 Tooltip。
- 键盘可以完成主要工作流，焦点顺序与视觉顺序一致。
- 状态不能只依赖颜色，同时提供文本或图标。
- 动态进度更新避免频繁打断屏幕阅读器。
- 所有用户可见字符串进入资源文件，第一阶段提供简体中文。
- 日期、时间、文件大小和时长通过格式化服务输出。
- 支持 100%、125%、150%、200% DPI，避免固定像素文字布局。

## 22. 测试策略

### 22.1 单元测试

- ViewModel 加载、刷新、取消和错误状态。
- 不同 JobStatus 下命令是否可用。
- DTO 映射和未知状态兼容。
- 连接状态机和重连退避。
- 写请求不被自动重试。
- 切换服务器后缓存和监控是否清理。

### 22.2 API 契约测试

- 使用真实 Go 测试服务器或固定 JSON Fixture 验证 DTO。
- 覆盖成功、`401`、`404`、`409`、`422`、`500` 和无效 JSON。
- 验证 Multipart 上传字段与当前 Go handler 一致。
- 验证音频和产物下载的 Header 与流式处理。

### 22.3 UI 测试

- Windows、macOS、Linux 各执行基础启动和关键工作流冒烟测试。
- 验证窄窗口、常用桌面尺寸和高 DPI。
- 验证长标题、长作者名、长错误信息不会遮挡控件。
- 验证离线、Token 失效和服务器升级不兼容页面。

## 23. 发布和更新

- Windows：优先 MSIX 或签名安装包。
- macOS：`.app` + 签名/公证后的 DMG。
- Linux：优先 AppImage，按需要增加 deb/rpm。
- LibVLC 等原生依赖必须按 RID 打包并纳入许可证清单。
- 桌面端和服务端独立发布，依靠 API 版本协商兼容。
- 自动更新不是第一阶段硬要求，但版本页必须能检查新版本并打开下载地址。

## 24. 实施阶段

### Phase 0：服务端远程访问基线

- 增加 Token 认证。
- 配置 HTTPS 或 Tailscale。
- Go/Python 端口收敛到 loopback。
- 增加版本/能力接口。

验收：从开发机使用带 Token 的 HTTP 客户端完成健康检查、任务读取和文件下载。

### Phase 1：Desktop 骨架

- 创建 Solution、DI、主题、主窗口和导航。
- 实现服务器 Profile、系统凭据存储和连接测试。
- 实现统一 API Client、错误映射、日志和连接状态。

验收：客户端可以选择服务器、认证、展示健康组件和处理离线状态。

### Phase 2：核心闭环

- 书架、书籍编辑、创建任务。
- 任务列表、任务详情、暂停/继续/取消/重试。
- 成品下载。
- 集中式任务轮询。

验收：不依赖浏览器即可从上传书籍完成到下载有声书。

### Phase 3：质量审核

- 片段列表、试听、接受、重开、编辑并重生成。
- 音频临时缓存和统一播放服务。
- 事件和错误展示。

验收：可以完整处理 needs_review 和 failed 片段。

### Phase 4：配置管理

- 声音、模型和运行设置。
- 环境变量覆盖状态和重启提示。
- SSE 推送和 Idempotency Key。

验收：Avalonia 覆盖现有 Vue 的全部管理功能。

### Phase 5：发布

- 三平台打包、签名和安装测试。
- 高 DPI、可访问性和长时间运行测试。
- 决定 Vue 继续保留、进入维护模式或移除。

## 25. 完成标准

Avalonia UI 可认为达到完整替代条件，需要同时满足：

- 能连接本机和远程服务器，并安全保存凭据。
- 覆盖书架、任务、审核、声音、模型和设置页面。
- 支持上传、试听和产物下载的进度及取消。
- 网络中断不会造成重复任务或客户端崩溃。
- 客户端重启后从服务端恢复真实任务状态。
- 服务端拒绝未认证请求，公网链路使用 TLS 或受控 VPN。
- Windows、macOS、Linux 关键工作流通过测试。
- API 版本不兼容时显示明确升级提示，而不是产生未定义行为。

## 26. 已确认的架构决策

| 决策 | 结论 |
|---|---|
| 是否前后端分离 | 是 |
| 桌面端是否可访问远程服务器 | 是，作为首要运行方式 |
| 是否重写后端 | 否，复用现有 Go/Python |
| MVVM 框架 | CommunityToolkit.Mvvm |
| 是否直接访问 SQLite | 否 |
| 服务端是否为状态真相 | 是 |
| 第一阶段实时更新 | 集中轮询 |
| 后续实时更新 | SSE 通知 + 权威资源重取 |
| 远程安全 | HTTPS/VPN + Bearer Token |
| Vue 是否立即删除 | 否，迁移期保留 |
