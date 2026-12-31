import * as React from 'react';
import type { WorkerThread } from '../../api/types';
import { AgentIcon } from './AgentIcon';

export interface WorkingStripProps {
  workers?: WorkerThread[];
  onOpenThread?: (id: string) => void;
}

export function WorkingStrip({ workers, onOpenThread }: WorkingStripProps) {
  const active = React.useMemo(
    () => (workers ?? []).filter((w) => w.status === 'working'),
    [workers],
  );

  if (active.length === 0) return null;

  return (
    <div className="siu-working-strip" aria-label="Active workers">
      <span className="siu-working-strip-label">
        <span className="siu-spinner siu-spinner--xs" />
        Working
      </span>
      <div className="siu-working-strip-list siu-scroll">
        {active.map((w) => {
          const hasSteps = w.stepTotal !== undefined && w.stepTotal > 0;
          const note = w.lastNote || w.summary || '';
          return (
            <button
              key={w.id}
              type="button"
              className="siu-worker-chip"
              onClick={() => onOpenThread?.(w.id)}
              title={[w.title, note].filter(Boolean).join(' — ')}
            >
              <AgentIcon agent={w.agent} size={16} bare className="siu-worker-chip-icon" />
              <span className="siu-worker-chip-title">{w.title}</span>
              {hasSteps && (
                <span className="siu-worker-chip-steps">
                  {w.stepDone ?? 0}/{w.stepTotal}
                </span>
              )}
              {note && !hasSteps && <span className="siu-worker-chip-note">{note}</span>}
            </button>
          );
        })}
      </div>
    </div>
  );
}

export default WorkingStrip;
