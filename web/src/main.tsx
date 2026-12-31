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
  const call = <T,>(method: string, args?: unknown): Promise<T> => {
    const base = fallbackApiBase();
    return fetch(`${base}/api/${method}`, {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify(args === undefined ? {} : args),
    }).then(async (res) => {
      const text = await res.text();
      const data = text ? JSON.parse(text) : {};
      if (!res.ok) throw new Error(data.error || `HTTP ${res.status}`);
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
      const base = fallbackApiBase();
      const es = new EventSource(`${base}/api/events`);
      const listener = (ev: MessageEvent) => {
        try {
          handler(JSON.parse(ev.data) as PushEvent);
        } catch {
          /* ignore malformed events */
        }
      };
      es.addEventListener('message', listener as EventListener);
      return () => {
        es.removeEventListener('message', listener as EventListener);
        es.close();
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
