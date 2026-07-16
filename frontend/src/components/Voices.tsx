import { useRef, useState } from "react";
import { api } from "../api";
import { usePolling } from "../hooks/usePolling";
import { Icon } from "./Icon";

export function Voices() {
  const { data, error, refresh } = usePolling(api.voices, 10000);
  const [open, setOpen] = useState(false);
  const [file, setFile] = useState<File | null>(null);
  const [name, setName] = useState("");
  const [text, setText] = useState("");
  const [message, setMessage] = useState<string | null>(null);
  const input = useRef<HTMLInputElement>(null);
  const save = async () => { if (!file || !name) { setMessage("请填写名称并上传参考音频"); return; } const form = new FormData(); form.set("file", file); form.set("name", name); form.set("reference_text", text); try { await api.createVoice(form); setOpen(false); setFile(null); setName(""); setText(""); await refresh(); } catch (reason) { setMessage(reason instanceof Error ? reason.message : String(reason)); } };
  return <div className="page voices-page"><header className="page-header"><div><h1>声音管理</h1><p>官方预设和克隆声音都只在这台服务器上使用。</p></div><button className="primary-button" onClick={() => setOpen(true)}><Icon name="add" />添加声音</button></header>{error ? <div className="inline-error">{error}</div> : null}
    <section className="voice-section"><div className="section-heading"><span>官方预设</span><small>Qwen3‑TTS CustomVoice</small></div><div className="management-list">{data?.presets.map((voice) => <div className="management-row" key={voice.id}><span className="voice-avatar">{voice.name.slice(0, 1)}</span><span><strong>{voice.name}</strong><small>{voice.description}</small></span><span className="language-code">{voice.native_language.toUpperCase()}</span></div>)}</div></section>
    <section className="voice-section"><div className="section-heading"><span>我的声音</span><small>{data?.custom.length || 0} 个克隆声音</small></div><div className="management-list">{data?.custom.length ? data.custom.map((voice) => <div className="management-row" key={voice.id}><span className="voice-avatar custom"><Icon name="voice" /></span><span><strong>{voice.name}</strong><small>{voice.language.toUpperCase()} · {voice.reference_text || "仅使用声纹模式"}</small></span><button className="icon-button" aria-label={`删除 ${voice.name}`} onClick={() => void api.deleteVoice(voice.id).then(refresh)}><Icon name="trash" /></button></div>) : <div className="empty-list">添加 10–30 秒清晰人声，创建本地克隆声音。</div>}</div></section>
    {open ? <div className="drawer-backdrop" onMouseDown={() => setOpen(false)}><aside className="voice-drawer" onMouseDown={(event) => event.stopPropagation()}><header><div><h2>添加克隆声音</h2><p>参考音频不会离开服务器。</p></div><button className="icon-button" onClick={() => setOpen(false)}>×</button></header><button className="reference-drop" onClick={() => input.current?.click()}><input ref={input} hidden type="file" accept="audio/*" onChange={(event) => setFile(event.target.files?.[0] || null)} /><Icon name="upload" /><strong>{file?.name || "上传参考音频"}</strong><span>建议 10–30 秒清晰人声</span></button><label>声音名称<input value={name} onChange={(event) => setName(event.target.value)} placeholder="例如：夜读男声" /></label><label>参考文本<textarea value={text} onChange={(event) => setText(event.target.value)} placeholder="准确填写音频中说出的内容，可提高克隆质量" rows={5} /></label>{message ? <div className="inline-error">{message}</div> : null}<button className="primary-button drawer-save" onClick={() => void save()}>保存声音</button></aside></div> : null}
  </div>;
}

