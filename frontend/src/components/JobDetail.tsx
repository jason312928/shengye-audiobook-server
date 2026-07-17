import { useCallback, useEffect, useState } from "react";
import { api } from "../api";
import { usePolling } from "../hooks/usePolling";
import type { JobStatus, ReviewSegment } from "../types";
import { Icon } from "./Icon";
import { Status } from "./Status";

function clock(seconds?: number) { if (seconds == null) return "—"; const h = Math.floor(seconds / 3600); const m = Math.floor(seconds % 3600 / 60); const s = Math.floor(seconds % 60); return [h, m, s].map((v) => String(v).padStart(2, "0")).join(":"); }
function size(bytes: number) { return `${(bytes / 1024 / 1024).toFixed(1)} MB`; }
function actionFor(status: JobStatus) { if (status === "running") return "pause"; if (status === "paused") return "resume"; if (status === "failed" || status === "cancelled") return "retry"; return null; }
function modelName(mode: "preset" | "clone" | "design") {
  if (mode === "clone") return "Qwen3‑TTS Base";
  if (mode === "design") return "Qwen3‑TTS VoiceDesign";
  return "Qwen3‑TTS CustomVoice";
}

const REVIEW_PAGE_SIZE = 10;
const SPEAKABLE_TEXT = /[\p{L}\p{N}]/u;

function SegmentReview({ jobId, onResolved }: { jobId: string; onResolved: () => Promise<void> }) {
  const [view, setView] = useState<"review" | "accepted">("review");
  const [page, setPage] = useState(1);
  const [drafts, setDrafts] = useState<Record<string, string>>({});
  const [busy, setBusy] = useState<string>();
  const [actionError, setActionError] = useState<string>();
  const [lastAccepted, setLastAccepted] = useState<ReviewSegment>();
  const loader = useCallback(
    () => api.reviewSegments(jobId, page, REVIEW_PAGE_SIZE, view),
    [jobId, page, view],
  );
  const { data, error: pollingError, refresh } = usePolling(loader, 3000, [jobId, page, view]);
  const segments = data?.items ?? [];
  useEffect(() => {
    if (!data) return;
    setDrafts((current) => {
      const next = { ...current };
      for (const row of data.items) next[row.id] ??= row.model_text;
      return next;
    });
    if (data.pages > 0 && page > data.pages) setPage(data.pages);
  }, [data, page]);
  if (data && data.review_total === 0 && data.accepted_total === 0 && !actionError && !pollingError) return null;
  const resolve = async (segment: ReviewSegment, action: "accept" | "regenerate" | "reopen") => {
    setBusy(segment.id);
    setActionError(undefined);
    try {
      if (action === "accept") {
        await api.acceptSegment(segment.id);
        setLastAccepted(segment);
      } else if (action === "reopen") {
        await api.reopenSegment(segment.id);
        setLastAccepted(undefined);
        setView("review");
        setPage(1);
      } else {
        await api.regenerateSegment(segment.id, drafts[segment.id] ?? segment.model_text);
      }
      await refresh();
      await onResolved();
    } catch (reason) {
      setActionError(reason instanceof Error ? reason.message : "操作失败");
    } finally {
      setBusy(undefined);
    }
  };
  return <section className="review-section" aria-labelledby="review-heading">
    <div className="section-heading"><span id="review-heading">异常片段复核</span><small>每 3 秒自动更新</small></div>
    <div className="review-toolbar" role="tablist" aria-label="复核片段分类">
      <button className={view === "review" ? "active" : ""} role="tab" aria-selected={view === "review"} onClick={() => { setView("review"); setPage(1); }}>待处理 {data?.review_total ?? 0}</button>
      <button className={view === "accepted" ? "active" : ""} role="tab" aria-selected={view === "accepted"} onClick={() => { setView("accepted"); setPage(1); }}>已人工接受 {data?.accepted_total ?? 0}</button>
    </div>
    {lastAccepted ? <div className="undo-banner"><span>已接受片段 {lastAccepted.global_position + 1}</span><button disabled={busy === lastAccepted.id} onClick={() => void resolve(lastAccepted, "reopen")}>撤销并重新处理</button></div> : null}
    {actionError || pollingError ? <div className="inline-error">{actionError || pollingError}</div> : null}
    {!segments.length ? <div className="review-empty">{view === "review" ? "当前没有待处理片段" : "还没有人工接受的片段"}</div> : null}
    <div className="review-list">{segments.map((segment) => <article className="review-card" key={segment.id}>
      <header><div><strong>片段 {segment.global_position + 1}</strong><small>{segment.chapter_title} · 已尝试 {segment.attempts} 次</small></div><span className="review-state">{segment.status === "accepted" ? "已人工接受" : segment.status === "needs_review" ? "需要复核" : "失败"}</span></header>
      {segment.error ? <p className="review-error">{segment.error}</p> : null}
      {segment.audio_path ? <audio controls preload="none" src={`/api/segments/${segment.id}/audio`} /> : null}
      {segment.asr_text ? <p className="asr-result"><span>识别结果</span>{segment.asr_text}{segment.similarity != null ? `（相似度 ${Math.round(segment.similarity * 100)}%）` : ""}</p> : null}
      <div className="source-text"><span>原始片段</span><p>{segment.source_text || "（空白）"}</p></div>
      <label><span>实际朗读文本（可用同音字修正多音字读法）</span><textarea rows={4} value={drafts[segment.id] ?? segment.model_text} onChange={(event) => setDrafts((current) => ({ ...current, [segment.id]: event.target.value }))} /></label>
      {!SPEAKABLE_TEXT.test(drafts[segment.id] ?? segment.model_text) ? <p className="silence-hint">此片段将只保留停顿，不调用 TTS 或 Whisper。</p> : null}
      <footer>
        {segment.status === "accepted" ? <button className="secondary-button" disabled={busy === segment.id} onClick={() => void resolve(segment, "reopen")}>撤销接受</button> : segment.audio_path ? <button className="secondary-button" disabled={busy === segment.id} onClick={() => void resolve(segment, "accept")}>接受当前音频</button> : null}
        <button className="primary-button" disabled={busy === segment.id} onClick={() => void resolve(segment, "regenerate")}>{SPEAKABLE_TEXT.test(drafts[segment.id] ?? segment.model_text) ? "修改并重新生成" : "保存为停顿"}</button>
      </footer>
    </article>)}</div>
    {data && data.pages > 1 ? <nav className="review-pagination" aria-label="异常片段分页"><button disabled={page <= 1 || Boolean(busy)} onClick={() => setPage((current) => Math.max(1, current - 1))}>上一页</button><span>第 {data.page} / {data.pages} 页 · 共 {data.total} 个</span><button disabled={page >= data.pages || Boolean(busy)} onClick={() => setPage((current) => current + 1)}>下一页</button></nav> : null}
  </section>;
}

export function JobDetail({ id, onBack }: { id: string; onBack: () => void }) {
  const { data: job, error, refresh } = usePolling(() => api.job(id), 2000, [id]);
  const [busy, setBusy] = useState(false);
  if (error) return <div className="page"><button className="text-button" onClick={onBack}>← 返回任务</button><div className="inline-error">{error}</div></div>;
  if (!job) return <div className="page loading-page">正在读取任务…</div>;
  const action = actionFor(job.status);
  const runAction = async (name: string) => { setBusy(true); try { await api.action(id, name); await refresh(); } finally { setBusy(false); } };
  return <div className="page detail-page"><button className="back-button" onClick={onBack}>← 所有任务</button>
    <header className="detail-header"><div className="large-cover"><Icon name="book" size={34} /></div><div className="detail-title"><Status value={job.status} /><h1>{job.title}</h1><p>{job.author || job.source_filename}</p></div><div className="detail-actions">{action ? <button className="secondary-button" disabled={busy} onClick={() => void runAction(action)}><Icon name={action === "pause" ? "pause" : "play"} />{action === "pause" ? "暂停" : action === "resume" ? "继续" : "重试"}</button> : null}{["running", "queued", "paused", "pausing"].includes(job.status) ? <button className="danger-button" disabled={busy} onClick={() => void runAction("cancel")}><Icon name="stop" />取消</button> : null}</div></header>
    <section className="progress-hero"><div className="progress-title"><span>整体进度</span><strong>{Math.round(job.progress * 100)}%</strong></div><div className="hero-progress"><i style={{ width: `${job.progress * 100}%` }} /></div><div className="metric-strip"><div><span>片段</span><strong>{job.completed_segments} / {job.total_segments}</strong></div><div><span>已生成</span><strong>{clock(job.generated_duration_seconds)}</strong></div><div><span>处理速度</span><strong>{job.realtime_factor ? `${job.realtime_factor.toFixed(2)}x` : "—"}</strong></div><div><span>预计剩余</span><strong>{job.estimated_remaining_seconds ? `${clock(job.estimated_remaining_seconds)}（估算）` : "—"}</strong></div></div></section>
    {job.error ? <div className="error-panel"><Icon name="alert" /><div><strong>任务需要处理</strong><p>{job.error}</p></div></div> : null}
    <section className="output-section"><div className="section-heading"><span>生成追溯清单</span><small>模型、版本、参考音频哈希和全部参数</small></div><a className="output-row" href={`/api/jobs/${job.id}/manifest`}><span className="output-icon"><Icon name="download" /></span><span><strong>MANIFEST.JSON</strong><small>可复现参数与严格缓存指纹</small></span><span>下载</span></a></section>
    {job.outputs.length ? <section className="output-section"><div className="section-heading"><span>生成文件</span><small>已通过 ffprobe 验证</small></div>{job.outputs.map((output) => <a className="output-row" key={output.format} href={`/api/jobs/${job.id}/outputs/${output.format}`}><span className="output-icon"><Icon name="download" /></span><span><strong>{output.format.toUpperCase()}</strong><small>{output.codec.toUpperCase()} · {size(output.size_bytes)} · {clock(output.duration_seconds)} · {output.chapter_count} 章</small></span><span>下载</span></a>)}</section> : null}
    <SegmentReview jobId={job.id} onResolved={refresh} />
    <div className="detail-grid"><section><div className="section-heading"><span>章节</span><small>{job.current_chapter ? `当前：${job.current_chapter}` : `${job.chapters.length} 个章节`}</small></div><div className="chapter-list">{job.chapters.map((chapter) => { const progress = chapter.total_segments ? chapter.completed_segments / chapter.total_segments : 0; return <div className="chapter-row" key={chapter.id}><span className="chapter-number">{String(chapter.position + 1).padStart(2, "0")}</span><span><strong>{chapter.title}</strong><small>{chapter.completed_segments} / {chapter.total_segments} 片段</small></span><span className="chapter-progress"><i style={{ width: `${progress * 100}%` }} /></span></div>; })}</div></section>
      <aside className="inspector"><div className="section-heading"><span>运行信息</span></div><dl><div><dt>模型</dt><dd>{modelName(job.options.voice_mode)}</dd></div><div><dt>质量</dt><dd>{job.options.quality}</dd></div><div><dt>声音</dt><dd>{job.options.voice_mode === "design" ? job.options.voice_design : job.options.voice_mode === "clone" ? job.options.voice_id : job.options.speaker}</dd></div><div><dt>重试</dt><dd>{job.retry_count}</dd></div><div><dt>开始时间</dt><dd>{job.started_at ? new Date(job.started_at).toLocaleString("zh-CN") : "—"}</dd></div></dl></aside></div>
    <section className="events"><div className="section-heading"><span>运行日志</span><small>最近 {job.recent_events.length} 条</small></div>{job.recent_events.slice(0, 30).map((event) => <div className={`event-row event-${event.level}`} key={event.id}><span>{new Date(event.created_at).toLocaleTimeString("zh-CN")}</span><strong>{event.category}</strong><p>{event.message}</p></div>)}</section>
  </div>;
}
