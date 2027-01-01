import * as React from 'react';
import type { ApiBridge, InboxItem, Project, WorkerThread } from '../../api/types';
import { AgentIcon } from './AgentIcon';
import { computeLiveStatus, liveStatusText, useLiveStatus } from '../shell/live-status';

export interface WorkingStripProps {
  workers?: WorkerThread[];
  projectId?: string;
  bridge?: ApiBridge;
  project?: Project;
  inbox?: InboxItem[];
  onOpenThread?: (id: string) => void;
}

/**
 * Current activity strip above the composer. Uses the exact same shared live
 * signal store and computeLiveStatus classifier as the left sidebar and right
 * feature tree, so a worker's current action text cannot diverge from the rails
 * while bootstrap/lastNote snapshots are still catching up.
 */
export function WorkingStrip({ workers, projectId, bridge, project, inbox, onOpenThread }: WorkingStripProps) {
  const liveStore = useLiveStatus(bridge);

  const active = React.useMemo(() => (workers ?? []).filter((w) => w.status === 'working'), [workers]);

  if (active.length === 0) return null;

  return (
    <div className="siu-working-strip" aria-label="Active workers">
      <span className="siu-working-strip-label">
        <span className="siu-spinner siu-spinner--xs" />
        Working
      </span>
      <div className="siu-working-strip-list siu-scroll">
        {active.map((w) => {
          const pid = w.projectId || projectId || '';
          const live = computeLiveStatus({
            projectId: pid,
            threadId: w.id,
            thread: w,
            project,
            inbox,
            signals: liveStore?.getSignals(pid, w.id),
          });
          const statusText = liveStatusText(live);
          const hasSteps = w.stepTotal !== undefined && w.stepTotal > 0;
          return (
            <button
              key={w.id}
              type="button"
              className="siu-worker-chip"
              onClick={() => onOpenThread?.(w.id)}
              title={[w.title, statusText].filter(Boolean).join(' — ')}
            >
              <AgentIcon agent={w.agent} size={16} bare className="siu-worker-chip-icon" />
              <span className="siu-worker-chip-title">{w.title}</span>
              {hasSteps && (
                <span className="siu-worker-chip-steps">
                  {w.stepDone ?? 0}/{w.stepTotal}
                </span>
              )}
              {statusText && <span className="siu-worker-chip-note">{statusText}</span>}
            </button>
          );
        })}
      </div>
    </div>
  );
}

export default WorkingStrip;
