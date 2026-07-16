import { useState } from "react";
import { AppShell, type View } from "./components/AppShell";
import { CreateJob } from "./components/CreateJob";
import { JobDetail } from "./components/JobDetail";
import { Settings } from "./components/Settings";
import { TaskList } from "./components/TaskList";
import { Voices } from "./components/Voices";

function initialRoute(): { view: View; jobId?: string } {
  const match = location.hash.match(/^#\/tasks\/([a-f0-9-]+)$/);
  if (match) return { view: "tasks", jobId: match[1] };
  const view = location.hash.replace(/^#\//, "") as View;
  return { view: ["create", "tasks", "voices", "settings"].includes(view) ? view : "create" };
}

export default function App() {
  const [route, setRoute] = useState(initialRoute);
  const navigate = (view: View, jobId?: string) => { location.hash = jobId ? `#/tasks/${jobId}` : `#/${view}`; setRoute({ view, jobId }); };
  let content;
  if (route.view === "create") content = <CreateJob onCreated={(id) => navigate("tasks", id)} />;
  else if (route.view === "tasks" && route.jobId) content = <JobDetail id={route.jobId} onBack={() => navigate("tasks")} />;
  else if (route.view === "tasks") content = <TaskList onOpen={(id) => navigate("tasks", id)} onCreate={() => navigate("create")} />;
  else if (route.view === "voices") content = <Voices />;
  else content = <Settings />;
  return <AppShell view={route.view} onView={(view) => navigate(view)}>{content}</AppShell>;
}

