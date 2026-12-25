import { spawn, type ChildProcess } from 'node:child_process';
import * as fs from 'node:fs/promises';
import * as path from 'node:path';
import { tool } from 'ai';
import { z } from 'zod';
import { killProcessTree } from '../execution/local.js';
import { ensureSpilloverDir, withResultLimit } from '../spillover.js';
import { intent } from './shared.js';

const TAIL_BYTES = 20_000;
const DEFAULT_WAIT_SECONDS = 60;
const MAX_WAIT_SECONDS = 3600;

export interface Job {
  id: string;
  command: string;
  logPath: string;
  startedAt: number;
  endedAt?: number;
  /** How it ended: an exit code, a signal or a spawn error. Absent while running. */
  outcome?: string;
  finished: Promise<void>;
  child: ChildProcess;
}

export function describeJob(job: Job): string {
  const seconds = Math.round(((job.endedAt ?? Date.now()) - job.startedAt) / 1000);
  const state = job.outcome ? `finished (${job.outcome}) after ${seconds}s` : `running for ${seconds}s`;
  return `[${job.id} ${state}] ${job.command}\nLog: ${job.logPath}`;
}

/** Commands that outlive the tool call that started them. Output goes to a log file. */
export class BackgroundJobs {
  private readonly jobs = new Map<string, Job>();
  private readonly onExit = () => this.killAll('SIGKILL');

  constructor(private readonly options: { workspaceDir: string; spilloverDir?: string }) {}

  async start(command: string): Promise<Job> {
    const id = `job-${this.jobs.size + 1}`;
    const dir = await ensureSpilloverDir(this.options.spilloverDir);
    const logPath = path.join(dir, `${id}-${Date.now()}.log`);
    const log = await fs.open(logPath, 'a');
    let child: ChildProcess;
    try {
      child = spawn(command, {
        shell: true,
        cwd: this.options.workspaceDir,
        detached: process.platform !== 'win32',
        stdio: ['ignore', log.fd, log.fd]
      });
    } finally {
      await log.close();
    }
    if (!this.jobs.size) process.on('exit', this.onExit);

    const job: Job = { id, command, logPath, startedAt: Date.now(), child, finished: Promise.resolve() };
    job.finished = new Promise((resolve) => {
      const end = (outcome: string) => {
        if (job.outcome) return;
        job.outcome = outcome;
        job.endedAt = Date.now();
        resolve();
      };
      child.once('exit', (code, signal) => end(signal ? `signal ${signal}` : `exit code ${code}`));
      child.once('error', (err) => end(err.message));
    });
    // A job must not keep the process alive on its own.
    child.unref();
    this.jobs.set(id, job);
    return job;
  }

  /** The named job, or the ones still running when no id is given. */
  select(id?: string): Job[] {
    if (!id) return [...this.jobs.values()].filter((job) => !job.outcome);
    const job = this.jobs.get(id);
    if (!job) {
      throw new Error(`Unknown job '${id}'. Known: ${[...this.jobs.keys()].join(', ') || 'none'}`);
    }
    return [job];
  }

  /** Resolve when one of `jobs` ends, the time is up, or the turn is stopped. */
  async wait(jobs: Job[], ms: number, signal?: AbortSignal): Promise<void> {
    if (signal?.aborted) return;
    let stop!: () => void;
    const stopped = new Promise<void>((resolve) => (stop = resolve));
    const timer = setTimeout(stop, ms);
    signal?.addEventListener('abort', stop, { once: true });
    try {
      await Promise.race([stopped, ...jobs.map((job) => job.finished)]);
    } finally {
      clearTimeout(timer);
      signal?.removeEventListener('abort', stop);
    }
  }

  async stop(job: Job): Promise<void> {
    if (job.outcome) return;
    killProcessTree(job.child, 'SIGTERM');
    await this.wait([job], 2000);
    if (!job.outcome) {
      killProcessTree(job.child, 'SIGKILL');
      await this.wait([job], 2000);
    }
  }

  close(): void {
    this.killAll('SIGTERM');
    process.off('exit', this.onExit);
  }

  private killAll(signal: NodeJS.Signals): void {
    for (const job of this.jobs.values()) {
      if (!job.outcome) killProcessTree(job.child, signal);
    }
  }
}

async function tail(file: string): Promise<string> {
  const handle = await fs.open(file, 'r');
  try {
    const { size } = await handle.stat();
    const start = Math.max(0, size - TAIL_BYTES);
    const { buffer, bytesRead } = await handle.read(Buffer.alloc(size - start), 0, size - start, start);
    const text = buffer.toString('utf-8', 0, bytesRead).trim();
    if (!text) return '(no output yet)';
    return start ? `[Last ${TAIL_BYTES} of ${size} bytes. Use read_file or grep on the log for the rest.]\n${text}` : text;
  } finally {
    await handle.close();
  }
}

export function createWaitTool(options: {
  jobs: BackgroundJobs;
  getSignal?: () => AbortSignal | undefined;
}) {
  const { jobs } = options;
  return withResultLimit(
    tool({
      description:
        'Wait for a background command to finish and return its latest output. Returns early when the time is up, with the command still running. ' +
        'Use a short timeout to look at a server that never finishes, or stop to end it.',
      parameters: z.object({
        description: intent,
        job_id: z
          .string()
          .optional()
          .describe('Job to wait for. Omit to wait for whichever running job ends first.'),
        timeout: z
          .number()
          .min(0)
          .max(MAX_WAIT_SECONDS)
          .optional()
          .describe(`Seconds to wait (default ${DEFAULT_WAIT_SECONDS}, max ${MAX_WAIT_SECONDS})`),
        stop: z.boolean().optional().describe('Stop the job named by job_id instead of waiting')
      }),
      execute: async ({ job_id, timeout = DEFAULT_WAIT_SECONDS, stop }) => {
        if (stop && !job_id) throw new Error('stop needs a job_id.');
        const selected = jobs.select(job_id);
        if (!selected.length) return 'No background job is running.';
        if (stop) await jobs.stop(selected[0]);
        else await jobs.wait(selected, timeout * 1000, options.getSignal?.());

        const ended = selected.filter((job) => job.outcome);
        const shown = ended.length ? ended : selected;
        const single = shown.length === 1;
        const parts = await Promise.all(
          shown.map(async (job) => describeJob(job) + (single ? `\n${await tail(job.logPath)}` : ''))
        );
        return parts.join('\n\n');
      }
    }),
    TAIL_BYTES + 2000
  );
}
