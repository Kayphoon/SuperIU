// Standalone preview for the TaskOutputs / DiffBlock view.
// Query parameters:
//   ?theme=dark|light
//   ?mode=unified|split
import * as React from 'react';
import { createRoot } from 'react-dom/client';
import type { DiffFile } from '../../api/types';
import { TaskOutputs } from './TaskOutputs';
import type { DiffMode } from './DiffBlock';

const params = new URLSearchParams(window.location.search);
const theme: 'light' | 'dark' = params.get('theme') === 'dark' ? 'dark' : 'light';
const mode: DiffMode = params.get('mode') === 'split' ? 'split' : 'unified';
document.documentElement.dataset.theme = theme;

const goDiff = `diff --git a/internal/webui/task_outputs.go b/internal/webui/task_outputs.go
index 3f9a1c2..8b2d4e1 100644
--- a/internal/webui/task_outputs.go
+++ b/internal/webui/task_outputs.go
@@ -41,15 +41,20 @@ func (s *Server) handleGetTaskDetail(w http.ResponseWriter, r *http.Request) {
 \tif err := json.NewDecoder(r.Body).Decode(&req); err != nil {
 \t\twriteError(w, http.StatusBadRequest, "invalid request body")
 \t\treturn
 \t}
-\tfiles, err := s.collectDiff(r.Context(), req.TaskID)
+\t// Collect the task diff from the worktree first; fall back to the
+\t// project-level snapshot when the task has no isolated branch yet.
+\tfiles, err := s.collectTaskDiff(r.Context(), req.TaskID)
 \tif err != nil {
 \t\twriteError(w, http.StatusInternalServerError, err.Error())
 \t\treturn
 \t}
+\tif len(files) == 0 {
+\t\tfiles = s.lastKnownDiff(req.TaskID)
+\t}
 \twriteJSON(w, http.StatusOK, map[string]any{
 \t\t"task":    task,
 \t\t"threads": threads,
 \t\t"diff":    files,
 \t})
 }`;

const tsxDiff = `diff --git a/web/src/components/kanban/TaskCard.tsx b/web/src/components/kanban/TaskCard.tsx
index 6a1c9e0..f0b2a31 100644
--- a/web/src/components/kanban/TaskCard.tsx
+++ b/web/src/components/kanban/TaskCard.tsx
@@ -18,8 +18,13 @@ export function TaskCard({ task, onOpen }: TaskCardProps) {
   const progress = total > 0 ? Math.round((done / total) * 100) : 0;
+  const hasOutputs = task.status === 'review' || task.status === 'done';
   return (
-    <button className="kanban-card" onClick={() => onOpen(task.id)}>
+    <button
+      className={hasOutputs ? 'kanban-card kanban-card--has-outputs' : 'kanban-card'}
+      onClick={() => onOpen(task.id)}
+      data-task-id={task.id}
+    >
       <div className="kanban-card__head">
         <span className="kanban-card__title">{task.title}</span>
         <StatusDot status={task.status} />
       </div>
       {total > 0 && (
@@ -29,6 +34,11 @@ export function TaskCard({ task, onOpen }: TaskCardProps) {
           <span className="kanban-card__progress-label">
             {done}/{total}
           </span>
+          {hasOutputs && (
+            <span className="kanban-card__diff-pill" title="查看代码变更">
+              Diff
+            </span>
+          )}
         </div>
       )}
     </button>`;

const newFileDiff = `diff --git a/web/src/components/outputs/index.ts b/web/src/components/outputs/index.ts
new file mode 100644
index 0000000..c3d4e5f
--- /dev/null
+++ b/web/src/components/outputs/index.ts
@@ -0,0 +1,3 @@
+export { TaskOutputs } from './TaskOutputs';
+export { DiffBlock } from './DiffBlock';
+export type { TaskOutputsProps } from './TaskOutputs';`;

const previewFiles: DiffFile[] = [
  {
    path: 'internal/webui/task_outputs.go',
    status: 'M',
    additions: 6,
    deletions: 1,
    diff: goDiff,
  },
  {
    path: 'web/src/components/kanban/TaskCard.tsx',
    status: 'M',
    additions: 11,
    deletions: 1,
    diff: tsxDiff,
  },
  {
    path: 'web/src/components/outputs/index.ts',
    status: 'A',
    additions: 3,
    deletions: 0,
    diff: newFileDiff,
  },
];

function PreviewApp() {
  const [closed, setClosed] = React.useState(false);
  const query = `theme=${theme}&mode=${mode}`;

  return (
    <div className="preview-shell">
      <div className="preview-chrome">
        <div className="preview-chrome-title">
          <span className="preview-dot" />
          <span>TaskOutputs 预览</span>
          <span className="preview-sub">静态数据 · 3 个文件</span>
        </div>
        <nav className="preview-links" aria-label="预览参数">
          <a
            href={`?theme=light&mode=${mode}`}
            className={theme === 'light' ? 'is-active' : ''}
            aria-current={theme === 'light' ? 'true' : undefined}
          >
            浅色
          </a>
          <a
            href={`?theme=dark&mode=${mode}`}
            className={theme === 'dark' ? 'is-active' : ''}
            aria-current={theme === 'dark' ? 'true' : undefined}
          >
            深色
          </a>
          <span className="preview-divider" aria-hidden="true" />
          <a
            href={`?theme=${theme}&mode=unified`}
            className={mode === 'unified' ? 'is-active' : ''}
            aria-current={mode === 'unified' ? 'true' : undefined}
          >
            统一
          </a>
          <a
            href={`?theme=${theme}&mode=split`}
            className={mode === 'split' ? 'is-active' : ''}
            aria-current={mode === 'split' ? 'true' : undefined}
          >
            并排
          </a>
        </nav>
      </div>

      <div className="preview-frame">
        {closed ? (
          <div className="preview-closed">
            <span>预览面板已关闭（onClose 回调触发）</span>
            <button type="button" onClick={() => setClosed(false)}>
              重新打开
            </button>
          </div>
        ) : (
          <TaskOutputs
            projectId="preview-project"
            taskId="preview-task"
            diff={previewFiles}
            defaultMode={mode}
            onClose={() => setClosed(true)}
            onOpenThread={(threadId) => {
              console.log('open thread', threadId, query);
            }}
          />
        )}
      </div>
    </div>
  );
}

const container = document.getElementById('root');
if (container) {
  createRoot(container).render(
    <React.StrictMode>
      <PreviewApp />
    </React.StrictMode>,
  );
}
