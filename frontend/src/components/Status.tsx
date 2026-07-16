import type { JobStatus } from "../types";

const names: Record<JobStatus, string> = {
  queued: "等待中", running: "生成中", pausing: "暂停中", paused: "已暂停", cancelling: "取消中",
  cancelled: "已取消", failed: "失败", assembling: "正在合并", completed: "已完成",
};

export function Status({ value }: { value: JobStatus }) {
  return <span className={`status status-${value}`}><span />{names[value]}</span>;
}

