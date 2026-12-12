import { randomUUID } from 'node:crypto';
import { join } from 'node:path';
import { WebContentsView, type BrowserWindow } from 'electron';
import { PICKER_CHANNEL, PREVIEW_CHANNEL, type PreviewCommand, type PreviewState } from './ipc.js';
import { previewElement } from './preview_element.js';
import { allowsPreviewRequest, previewUrl } from './preview_url.js';

function createPreview(target: URL): WebContentsView {
  // A non-persistent partition keeps cookies, storage and workers out of the console session.
  const view = new WebContentsView({
    webPreferences: {
      partition: `preview-${randomUUID()}`,
      preload: join(import.meta.dirname, 'preview_picker.cjs'),
      sandbox: true,
      contextIsolation: true,
      nodeIntegration: false,
      navigateOnDragDrop: false,
      disableDialogs: true
    }
  });
  const page = view.webContents;
  const session = page.session;
  session.setPermissionCheckHandler(() => false);
  session.setPermissionRequestHandler((_page, _permission, respond) => respond(false));
  session.on('will-download', (event) => event.preventDefault());
  session.webRequest.onBeforeRequest(({ url, resourceType }, respond) => {
    const inline = resourceType !== 'mainFrame' && /^(data|blob):/.test(url);
    respond({ cancel: !inline && !allowsPreviewRequest(target, url) });
  });
  page.setWindowOpenHandler(() => ({ action: 'deny' }));
  page.on('will-frame-navigate', (event) => {
    if (!allowsPreviewRequest(target, event.url)) event.preventDefault();
  });
  page.on('will-redirect', (event) => {
    if (!allowsPreviewRequest(target, event.url)) event.preventDefault();
  });
  return view;
}

export function attachLocalPreview(win: BrowserWindow, localPort: () => number | undefined): void {
  const host = win.webContents;
  let view: WebContentsView | undefined;
  let bounds: Electron.Rectangle | null = null;
  let ready = false;
  let picking = false;

  function setPicking(enabled: boolean): void {
    if (!view || !ready || picking === enabled) return;
    picking = enabled;
    view.webContents.send(PICKER_CHANNEL, enabled);
    if (enabled) view.webContents.focus();
  }

  function layout(): void {
    if (!view) return;
    if (bounds) {
      const scale = host.getZoomFactor();
      const { x, y, width, height } = bounds;
      view.setBounds({
        x: Math.round(x * scale),
        y: Math.round(y * scale),
        width: Math.round(width * scale),
        height: Math.round(height * scale)
      });
    }
    view.setVisible(ready && !!bounds);
  }

  function close(): void {
    if (!view) return;
    const previous = view;
    view = undefined;
    ready = false;
    picking = false;
    if (!win.isDestroyed()) win.contentView.removeChildView(previous);
    if (!previous.webContents.isDestroyed()) previous.webContents.close();
  }

  function report(state: PreviewState): void {
    if (!host.isDestroyed()) host.send(PREVIEW_CHANNEL, state);
  }

  function open(raw: string): void {
    const target = previewUrl(raw, host.getURL(), localPort());
    close();
    if (!target) return report({ status: 'invalid' });
    const current = createPreview(target);
    view = current;
    const page = current.webContents;
    win.contentView.addChildView(current);
    layout();
    page.ipc.on(PICKER_CHANNEL, (event, raw: unknown) => {
      if (view !== current || !picking || event.senderFrame !== page.mainFrame) return;
      picking = false;
      host.focus();
      report({ status: 'picked', element: previewElement(raw, page.getURL()) });
    });
    page.on('did-start-navigation', event => {
      if (view !== current || !event.isMainFrame || !picking) return;
      setPicking(false);
      report({ status: 'picked', element: null });
    });
    const failed = () => {
      if (view !== current) return;
      close();
      report({ status: 'failed' });
    };
    page.on('render-process-gone', failed);
    page.on('did-fail-load', (_event, code, _description, _url, mainFrame) => {
      if (mainFrame && code !== -3) failed();
    });
    page.on('did-finish-load', () => {
      if (view !== current) return;
      ready = true;
      layout();
      report({ status: 'ready', url: page.getURL() });
    });
    page.on('did-navigate-in-page', (_event, url, mainFrame) => {
      if (mainFrame && view === current) report({ status: 'ready', url });
    });
    report({ status: 'loading' });
    void page.loadURL(target.href).catch(failed);
  }

  // Only the chat window can issue commands. The child can only answer a pending pick.
  host.ipc.on(PREVIEW_CHANNEL, (event, command: PreviewCommand) => {
    if (event.senderFrame !== host.mainFrame || !command) return;
    switch (command.action) {
      case 'open': return open(command.url);
      case 'pick': return setPicking(command.enabled === true);
      case 'reload': return view?.webContents.reload();
      case 'close': return close();
      case 'layout': {
        const rect = command.bounds;
        if (rect && ![rect.x, rect.y, rect.width, rect.height].every(
          (value) => Number.isFinite(value) && value >= 0 && value <= 65536
        )) return;
        bounds = rect;
        layout();
      }
    }
  });
  host.on('did-start-navigation', (event) => {
    if (event.isMainFrame && !event.isSameDocument) close();
  });
  host.on('render-process-gone', close);
  win.once('closed', close);
}
