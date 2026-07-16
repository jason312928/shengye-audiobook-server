import { api } from "../api";
import { usePolling } from "../hooks/usePolling";
import { Icon } from "./Icon";
import { Status } from "./Status";

function formatDate(value: string) { return new Intl.DateTimeFormat("zh-CN", { month: "short", day: "numeric", hour: "2-digit", minute: "2-digit" }).format(new Date(value)); }

export function TaskList({ onOpen, onCreate }: { onOpen: (id: string) => void; onCreate: () => void }) {
  const { data, error, loading } = usePolling(api.jobs, 3000);
  return <div className="page tasks-page"><header className="page-header"><div><h1>任务</h1><p>所有进度都来自服务器数据库，刷新或关闭网页不会丢失。</p></div><button className="primary-button" onClick={onCreate}><Icon name="add" />新建任务</button></header>
    {error ? <div className="inline-error">{error}</div> : null}
    <div className="task-table"><div className="task-head"><span>书籍</span><span>状态</span><span>进度</span><span>更新时间</span><span /></div>
      {loading ? <div className="empty-state">正在读取任务…</div> : data?.length ? data.map((job) => <button className="task-row" key={job.id} onClick={() => onOpen(job.id)}><span className="book-cell"><span className="mini-cover"><Icon name="book" /></span><span><strong>{job.title}</strong><small>{job.author || job.language.toUpperCase()}</small></span></span><Status value={job.status} /><span className="progress-cell"><span className="thin-progress"><i style={{ width: `${job.progress * 100}%` }} /></span><small>{job.completed_segments} / {job.total_segments}</small></span><span className="date-cell">{formatDate(job.updated_at)}</span><Icon name="chevron" size={17} /></button>) : <div className="empty-state"><Icon name="book" size={30} /><strong>还没有任务</strong><span>上传一本 TXT 或 EPUB 开始生成。</span></div>}
    </div>
  </div>;
}

