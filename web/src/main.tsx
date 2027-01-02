// SuperIU WebUI entry point (skeleton).
//
// INTEGRATION NOTE: when the real UI lands, replace this file with the
// entry that mounts ./App (for example:
//   import App from './App';
//   createRoot(document.getElementById('root')!).render(<App />);
// ). Keep the fallback client below or include /bridge.js so local dev pages
// can reach the Go loopback bridge too.
import { StrictMode } from 'react';
import { createRoot } from 'react-dom/client';
import type { ApiBridge, PushEvent } from './api/types';
import App from './App';
// Imported after App so the integration token overrides land last in app.css.
import './styles/shell-override.css';

function fallbackApiBase(): string {
  const w = window as Window & { __SUPERIU_API_BASE__?: string };
  if (w.__SUPERIU_API_BASE__) return w.__SUPERIU_API_BASE__;
  const params = new URLSearchParams(window.location.search);
  return params.get('api') || params.get('superiuApi') || '';
}

function makeFallbackBridge(): ApiBridge {
  // Multiplex every onEvent subscriber onto ONE shared EventSource. Each
  // subscriber used to open its own SSE connection, which exhausts the
  // browser's per-host HTTP/1.1 connection pool once the UI mounts more than
  // a handful of listeners (App + Sidebar + RightPanel + ChatView + notifier).
  let sharedEvents: EventSource | null = null;
  const eventListeners = new Set<(ev: PushEvent) => void>();
  const ensureEventSource = () => {
    if (sharedEvents) return;
    const base = fallbackApiBase();
    const es = new EventSource(`${base}/api/events`);
    es.addEventListener('message', (ev: MessageEvent) => {
      let parsed: PushEvent;
      try {
        parsed = JSON.parse(ev.data) as PushEvent;
      } catch {
        return;
      }
      for (const handler of Array.from(eventListeners)) {
        try {
          handler(parsed);
        } catch {
          /* ignore handler errors */
        }
      }
    });
    sharedEvents = es;
  };

  const call = <T,>(method: string, args?: unknown): Promise<T> => {
    const base = fallbackApiBase();
    return fetch(`${base}/api/${method}`, {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify(args === undefined ? {} : args),
    }).then(async (res) => {
      const text = await res.text();
      let data: Record<string, unknown> = {};
      let parseFailed = false;
      if (text) {
        try { data = JSON.parse(text) as Record<string, unknown>; } catch { parseFailed = true; }
      } else {
        parseFailed = true;
      }
      const strictQueue = method.includes('Queue') || method === 'enqueueMessage' || method === 'steerMessage';
      if (res.ok && parseFailed && (text || strictQueue)) {
        throw Object.assign(new Error('incomplete or invalid response body'), { uncertain: true });
      }
      if (!res.ok) {
        const err = new Error((data.error as string) || `HTTP ${res.status}`) as Error & {
          businessRejected?: boolean;
          uncertain?: boolean;
        };
        if (data.businessError) err.businessRejected = true;
        if (data.uncertain) err.uncertain = true;
        throw err;
      }
      return data as T;
    });
  };
  return {
    getBootstrap: () => call('getBootstrap'),
    getMessages: (params) => call('getMessages', params),
    getWorkerDetail: (params) => call('getWorkerDetail', params),
    getTaskDetail: (params) => call('getTaskDetail', params),
    getContext: (params) => call('getContext', params),
    getProjectDiff: (params) => call('getProjectDiff', params),
    sendMessage: (params) => call('sendMessage', params),
    enqueueMessage: (params) => call('enqueueMessage', params),
    editQueuedMessage: (params) => call('editQueuedMessage', params),
    discardQueuedMessage: (params) => call('discardQueuedMessage', params),
    resendQueuedMessage: (params) => call('resendQueuedMessage', params),
    steerMessage: (params) => call('steerMessage', params),
    resumeQueue: (params) => call('resumeQueue', params),
    verifyQueuedMessage: (params) => call('verifyQueuedMessage', params),
    interrupt: (params) => call('interrupt', params),
    answerInbox: (params) => call('answerInbox', params),
    createTask: (params) => call('createTask', params),
    updateTaskStatus: (params) => call('updateTaskStatus', params),
    remember: (params) => call('remember', params),
    editMemory: (params) => call('editMemory', params),
    setPinnedFile: (params) => call('setPinnedFile', params),
    addContextFile: (params) => call('addContextFile', params),
    removeContextFile: (params) => call('removeContextFile', params),
    createProject: (params) => call('createProject', params),
    setLead: (params) => call('setLead', params),
    setRightPanel: (params) => call('setRightPanel', params),
    onEvent: (handler: (ev: PushEvent) => void) => {
      eventListeners.add(handler);
      ensureEventSource();
      return () => {
        eventListeners.delete(handler);
        if (eventListeners.size === 0 && sharedEvents) {
          sharedEvents.close();
          sharedEvents = null;
        }
      };
    },
  };
}

if (!window.superiu) {
  window.superiu = makeFallbackBridge();
}

createRoot(document.getElementById('root')!).render(
  <StrictMode>
    <App />
  </StrictMode>,
);

if (typeof document !== 'undefined') {
  document.documentElement.lang = 'zh-CN';
}
