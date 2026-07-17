import { useEffect, useMemo, useRef, useState } from "react";
import { api } from "../api";
import type { GenerationOptions, VoicesResponse } from "../types";
import { Icon } from "./Icon";

const initialOptions: GenerationOptions = {
  voice_mode: "preset", speaker: "Vivian", language: "auto", quality: "standard", output_formats: ["m4a", "m4b"],
  bitrate: "96k", segment_target_chars: 280, segment_max_chars: 420, pause_sentence_ms: 260,
  pause_paragraph_ms: 620, pause_chapter_ms: 1200, seed: 42,
  voice_design: "沉稳、温暖、清晰的成年女声，适合文学有声书叙述，语速自然，情绪克制",
};

export function CreateJob({ onCreated }: { onCreated: (id: string) => void }) {
  const input = useRef<HTMLInputElement>(null);
  const [file, setFile] = useState<File | null>(null);
  const [title, setTitle] = useState("");
  const [author, setAuthor] = useState("");
  const [options, setOptions] = useState(initialOptions);
  const [voices, setVoices] = useState<VoicesResponse | null>(null);
  const [advanced, setAdvanced] = useState(false);
  const [submitting, setSubmitting] = useState(false);
  const [error, setError] = useState<string | null>(null);
  useEffect(() => { void api.voices().then(setVoices).catch((reason: Error) => setError(reason.message)); }, []);

  const activeVoice = useMemo(() => {
    if (options.voice_mode === "preset") return voices?.presets.find((voice) => voice.id === options.speaker)?.description;
    if (options.voice_mode === "clone") return voices?.custom.find((voice) => voice.id === options.voice_id)?.name;
    return options.voice_design || "用自然语言描述想要的声音";
  }, [options, voices]);
  const voiceSelectionReady = options.voice_mode === "preset"
    || (options.voice_mode === "clone" && Boolean(options.voice_id))
    || (options.voice_mode === "design" && Boolean(options.voice_design?.trim()));

  const selectFile = (next: File | undefined) => {
    if (!next) return;
    if (!/\.(txt|epub)$/i.test(next.name)) { setError("请选择 TXT 或 EPUB 文件"); return; }
    setFile(next); setTitle(next.name.replace(/\.(txt|epub)$/i, "")); setError(null);
  };

  const submit = async () => {
    if (!file) { setError("请先选择电子书"); return; }
    setSubmitting(true); setError(null);
    try {
      const form = new FormData();
      form.set("file", file); form.set("title", title); form.set("author", author);
      form.set("language", options.language); form.set("options_json", JSON.stringify(options));
      const job = await api.createJob(form); onCreated(job.id);
    } catch (reason) { setError(reason instanceof Error ? reason.message : String(reason)); }
    finally { setSubmitting(false); }
  };

  return <div className="page create-page">
    <header className="page-header"><div><h1>新建任务</h1><p>上传电子书，选择声音，然后让服务器在后台完成整本生成。</p></div></header>
    <div className="create-layout">
      <section className="form-column">
        <button className={file ? "drop-zone has-file" : "drop-zone"} onClick={() => input.current?.click()} onDragOver={(event) => event.preventDefault()} onDrop={(event) => { event.preventDefault(); selectFile(event.dataTransfer.files[0]); }}>
          <input ref={input} type="file" accept=".txt,.epub,text/plain,application/epub+zip" hidden onChange={(event) => selectFile(event.target.files?.[0])} />
          <span className="drop-icon"><Icon name={file ? "book" : "upload"} size={26} /></span>
          <strong>{file ? file.name : "上传电子书"}</strong>
          <span>{file ? `${(file.size / 1024 / 1024).toFixed(2)} MB · 点击更换` : "拖放或选择 TXT / EPUB，最大 500 MB"}</span>
        </button>

        <div className="form-section"><div className="section-heading"><span>书籍信息</span><small>EPUB 元数据会自动解析，可在这里覆盖</small></div>
          <div className="field-grid"><label>书名<input value={title} onChange={(event) => setTitle(event.target.value)} placeholder="上传后自动填写" /></label><label>作者<input value={author} onChange={(event) => setAuthor(event.target.value)} placeholder="可选" /></label></div>
        </div>

        <div className="form-section"><div className="section-heading"><span>朗读声音</span><small>{activeVoice || "选择官方预设、设计声音或已保存的克隆声音"}</small></div>
          <div className="segmented"><button className={options.voice_mode === "preset" ? "selected" : ""} onClick={() => setOptions({ ...options, voice_mode: "preset" })}>官方预设</button><button className={options.voice_mode === "design" ? "selected" : ""} onClick={() => setOptions({ ...options, voice_mode: "design" })}>描述声音</button><button className={options.voice_mode === "clone" ? "selected" : ""} onClick={() => setOptions({ ...options, voice_mode: "clone" })}>我的声音</button></div>
          {options.voice_mode === "preset" ? <div className="voice-list">{voices?.presets.map((voice) => <button key={voice.id} className={options.speaker === voice.id ? "voice-row selected" : "voice-row"} onClick={() => setOptions({ ...options, speaker: voice.id })}><span className="voice-avatar">{voice.name.slice(0, 1)}</span><span><strong>{voice.name}</strong><small>{voice.description}</small></span><span className="language-code">{voice.native_language.toUpperCase()}</span></button>)}</div>
          : options.voice_mode === "design" ? <label>声音描述<textarea rows={4} maxLength={500} value={options.voice_design || ""} onChange={(event) => setOptions({ ...options, voice_design: event.target.value })} placeholder="例如：沉稳温暖的成年女声，语速自然，适合文学叙述" /></label>
          : <select aria-label="已保存声音" value={options.voice_id || ""} onChange={(event) => setOptions({ ...options, voice_id: event.target.value })}><option value="">选择已保存声音</option>{voices?.custom.map((voice) => <option key={voice.id} value={voice.id}>{voice.name}</option>)}</select>}
        </div>

        <div className="form-section"><div className="section-heading"><span>生成设置</span></div>
          <div className="field-grid three"><label>语言<select value={options.language} onChange={(event) => setOptions({ ...options, language: event.target.value })}><option value="auto">自动识别</option><option value="zh">中文</option><option value="en">English</option><option value="ja">日本語</option></select></label><label>质量模式<select value={options.quality} onChange={(event) => setOptions({ ...options, quality: event.target.value as GenerationOptions["quality"] })}><option value="fast">快速</option><option value="standard">标准</option><option value="high">高质量</option></select></label><label>AAC 码率<select value={options.bitrate} onChange={(event) => setOptions({ ...options, bitrate: event.target.value })}><option>64k</option><option>96k</option><option>128k</option></select></label></div>
          <div className="format-toggle"><span>输出格式</span>{(["m4a", "m4b"] as const).map((format) => <label key={format}><input type="checkbox" checked={options.output_formats.includes(format)} onChange={(event) => setOptions({ ...options, output_formats: event.target.checked ? [...options.output_formats, format] : options.output_formats.filter((item) => item !== format) })} />{format.toUpperCase()}</label>)}</div>
          <button className="disclosure" onClick={() => setAdvanced((value) => !value)}>高级参数 <span className={advanced ? "rotated" : ""}><Icon name="chevron" size={16} /></span></button>
          {advanced ? <div className="advanced-grid"><label>目标片段长度<input type="number" value={options.segment_target_chars} onChange={(event) => setOptions({ ...options, segment_target_chars: Number(event.target.value) })} /></label><label>最大片段长度<input type="number" value={options.segment_max_chars} onChange={(event) => setOptions({ ...options, segment_max_chars: Number(event.target.value) })} /></label><label>段落停顿（ms）<input type="number" value={options.pause_paragraph_ms} onChange={(event) => setOptions({ ...options, pause_paragraph_ms: Number(event.target.value) })} /></label><label>随机种子<input type="number" value={options.seed} onChange={(event) => setOptions({ ...options, seed: Number(event.target.value) })} /></label></div> : null}
        </div>
        {error ? <div className="inline-error"><Icon name="alert" size={18} />{error}</div> : null}
        <button className="primary-button submit" disabled={submitting || !file || !voiceSelectionReady || options.output_formats.length === 0} onClick={submit}>{submitting ? "正在解析…" : "开始生成"}<Icon name="chevron" size={17} /></button>
      </section>
      <aside className="readiness-rail"><h2>任务说明</h2><div className="rail-row"><span>后台执行</span><strong>关闭网页后继续</strong></div><div className="rail-row"><span>断点恢复</span><strong>片段级检查点</strong></div><div className="rail-row"><span>中间音频</span><strong>无损 FLAC</strong></div><div className="rail-row"><span>最终输出</span><strong>M4A + M4B</strong></div><p>首次任务需要下载并加载 Qwen3‑TTS 模型，耗时会明显长于后续任务。</p></aside>
    </div>
  </div>;
}
