import * as React from 'react';
import type { ApiBridge, InboxItem, Project, WorkerThread } from '../../api/types';
import { AgentIcon } from './AgentIcon';
import { computeLiveStatus, isWorkingLiveStatus, liveStatusText, useLiveStatus } from '../shell/live-status';

export interface WorkingStripProps {
  workers?: WorkerThread[];
  projectId?: string;
  bridge?: ApiBridge;
  project?: Project;
  inbox?: InboxItem[];
  /** Local ms timestamp when the current bootstrap snapshot request started. */
  baseObservedAt?: number;
  onOpenThread?: (id: string) => void;
}

/**
 * Current activity strip above the composer. Uses the exact same shared live
 * signal store and computeLiveStatus classifier as the left sidebar and right
 * feature tree. Membership also derives from the shared live status (active
 * running steps only) instead of bootstrap `status === 'working'`, so a stale
 * snapshot cannot hide a worker whose new turn is already streaming tools;
 * approval and terminal states stay hidden.
 */
export function WorkingStrip({ workers, projectId, bridge, project, inbox, baseObservedAt, onOpenThread }: WorkingStripProps) {
  const liveStore = useLiveStatus(bridge);

  const activeItems = (workers ?? [])
    .map((w) => {
      const pid = w.projectId || projectId || '';
      const live = computeLiveStatus({
        projectId: pid,
        threadId: w.id,
        thread: w,
        project,
        inbox,
        signals: liveStore?.getSignals(pid, w.id),
        baseObservedAt,
      });
      return { w, live };
    })
    .filter(({ live }) => isWorkingLiveStatus(live));

  if (activeItems.length === 0) return null;

  return (
    <div className="siu-working-strip" aria-label="Active workers">
      <span className="siu-working-strip-label">
        <span className="siu-spinner siu-spinner--xs" />
        Working
      </span>
      <div className="siu-working-strip-list siu-scroll">
        {activeItems.map(({ w, live }) => {
          const statusText = liveStatusText(live);
          const hasSteps = w.stepTotal !== undefined && w.stepTotal > 0;
          return (
            <button
              key={`${w.projectId || projectId || ''}:${w.id}`}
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
