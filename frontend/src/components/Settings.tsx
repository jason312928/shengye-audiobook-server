import { api } from "../api";
import { usePolling } from "../hooks/usePolling";
import { Icon } from "./Icon";

const labels: Record<string, string> = { web: "网页服务", database: "数据库", ffmpeg: "FFmpeg", worker: "任务 worker", tts_model: "TTS 模型", compute_device: "计算设备", disk: "磁盘空间" };

export function Settings() {
  const health = usePolling(api.health, 5000);
  const settings = usePolling(api.settings, 60000);
  return <div className="page settings-page"><header className="page-header"><div><h1>设置</h1><p>查看系统健康、模型和音频默认参数。</p></div></header>
    <section><div className="section-heading"><span>系统健康</span><small>每 5 秒更新</small></div><div className="health-list">{health.data ? Object.entries(health.data.components).map(([key, component]) => <div className="health-row" key={key}><span className={`health-icon ${component.status}`}><Icon name={component.status === "ok" ? "check" : component.status === "loading" ? "activity" : "alert"} /></span><span><strong>{labels[key] || key}</strong><small>{component.detail}</small></span><span className={`health-state ${component.status}`}>{component.status}</span></div>) : <div className="empty-list">正在检查系统…</div>}</div></section>
    <section><div className="section-heading"><span>运行参数</span><small>通过 .env 修改后重启生效</small></div><dl className="settings-list">{settings.data ? Object.entries(settings.data).map(([key, value]) => <div key={key}><dt>{key}</dt><dd>{typeof value === "object" ? JSON.stringify(value) : String(value)}</dd></div>) : null}</dl></section>
  </div>;
}

