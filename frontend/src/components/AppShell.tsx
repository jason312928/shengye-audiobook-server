import type { ReactNode } from "react";
import { Icon } from "./Icon";

export type View = "create" | "tasks" | "voices" | "settings";

const items: Array<{ id: View; label: string; icon: "add" | "tasks" | "voice" | "settings" }> = [
  { id: "create", label: "新建任务", icon: "add" },
  { id: "tasks", label: "任务", icon: "tasks" },
  { id: "voices", label: "声音", icon: "voice" },
  { id: "settings", label: "设置", icon: "settings" },
];

export function AppShell({ view, onView, children }: { view: View; onView: (view: View) => void; children: ReactNode }) {
  return <div className="app-shell">
    <aside className="sidebar">
      <button className="brand" onClick={() => onView("create")} aria-label="声页首页">
        <span className="brand-mark"><Icon name="wave" size={22} /></span><span>声页</span>
      </button>
      <nav aria-label="主导航">
        {items.map((item) => <button key={item.id} className={view === item.id ? "nav-item active" : "nav-item"} onClick={() => onView(item.id)}>
          <Icon name={item.icon} /><span>{item.label}</span>
        </button>)}
      </nav>
      <div className="sidebar-foot"><span className="privacy-dot" />仅在本机存储</div>
    </aside>
    <main className="main-surface">{children}</main>
  </div>;
}

