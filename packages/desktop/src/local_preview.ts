import { randomUUID } from 'node:crypto';
import { join } from 'node:path';
import { WebContentsView, type BrowserWindow } from 'electron';
import { startPreviewRelay } from '@agent/ui';
import type { BrowserAction } from '@agent/core';
import { browserAction } from './browser_action.js';
import {
  BROWSER_CHANNEL,
  PICKER_CHANNEL,
  PREVIEW_CAPTURE_CHANNEL,
  PREVIEW_CHANNEL,
  type PreviewCaptureResult,
  type PreviewCommand,
  type PreviewState
} from './ipc.js';
import { previewElement } from './preview_element.js';
import { allowsPreviewRequest, previewUrl } from './preview_url.js';

function createPreview(target: URL, secret?: string): WebContentsView {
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
  if (secret) session.webRequest.onBeforeSendHeaders(({ url, requestHeaders }, respond) => {
    if (allowsPreviewRequest(target, url)) requestHeaders['X-SuperIU-View'] = secret;
    respond({ requestHeaders });
  });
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

const MAX_CAPTURE_WIDTH = 1440;

function hasVisibleBounds(bounds: Electron.Rectangle | null): bounds is Electron.Rectangle {
  return Boolean(bounds && bounds.width > 0 && bounds.height > 0);
}

export function attachLocalPreview(
  win: BrowserWindow,
  localPort: () => number | undefined,
  directService: () => string | null,
  directTlsFingerprint?: () => string | undefined
): void {
  const host = win.webContents;
  let view: WebContentsView | undefined;
  let bounds: Electron.Rectangle | null = null;
  let ready = false;
  let picking = false;
  let grant: string | null = null;
  let shareRevision = 0;
  let generation = 0;
  let relay: Awaited<ReturnType<typeof startPreviewRelay>> | undefined;
  let formatDisplayUrl: ((rawUrl: string) => string) | null = null;

  function setPicking(enabled: boolean): void {
    if (!view || !ready || picking === enabled) return;
    if (enabled && !hasVisibleBounds(bounds)) return;
    picking = enabled;
    view.webContents.send(PICKER_CHANNEL, enabled);
    if (enabled) view.webContents.focus();
  }

  function layout(): void {
    if (!view) return;
    const visible = ready && hasVisibleBounds(bounds);
    if (!visible && picking) setPicking(false);
    if (visible && bounds) {
      const scale = host.getZoomFactor();
      const { x, y, width, height } = bounds;
      view.setBounds({
        x: Math.round(x * scale),
        y: Math.round(y * scale),
        width: Math.max(1, Math.round(width * scale)),
        height: Math.max(1, Math.round(height * scale))
      });
    }
    view.setVisible(visible);
  }

  function close(): void {
    generation++;
    grant = null;
    formatDisplayUrl = null;
    relay?.close();
    relay = undefined;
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

  async function open(raw: string, remote: boolean): Promise<void> {
    const service = new URL(host.getURL());
    const address = previewUrl(raw, service.href, remote ? undefined : localPort());
    close();
    if (!address) return report({ status: remote ? 'remoteInvalid' : 'invalid' });
    report({ status: 'loading' });
    if (remote) {
      if (address.protocol !== 'http:' || Number(address.port) < 1024) return report({ status: 'remoteInvalid' });
      const paired = directService();
      if (!paired || new URL(paired).origin !== service.origin ||
        (service.protocol !== 'https:' && !['localhost', '127.0.0.1', '[::1]'].includes(service.hostname))) {
        return report({ status: 'pair' });
      }
      const attempt = generation;
      try {
        const cookies = await host.session.cookies.get({ url: service.origin, name: 'superiu_pair', httpOnly: true });
        if (generation !== attempt) return;
        if (!cookies[0]) return report({ status: 'pair' });
        const pending = await startPreviewRelay(service, address, cookies[0].value, directTlsFingerprint?.());
        if (generation !== attempt) return pending.close();
        relay = pending;
      } catch {
        if (generation === attempt) report({ status: 'remoteFailed' });
        return;
      }
    }
    const target = relay?.url ?? address;
    const displayUrl = (rawUrl: string) => {
      const url = new URL(rawUrl);
      url.host = address.host;
      return url.href;
    };
    formatDisplayUrl = displayUrl;
    const current = createPreview(target, relay?.secret);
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
      report({ status: remote ? 'remoteFailed' : 'failed' });
    };
    page.on('render-process-gone', failed);
    page.on('did-fail-load', (_event, code, _description, _url, mainFrame) => {
      if (mainFrame && code !== -3) failed();
    });
    page.on('did-finish-load', () => {
      if (view !== current) return;
      ready = true;
      layout();
      report({ status: 'ready', url: displayUrl(page.getURL()) });
    });
    page.on('did-navigate-in-page', (_event, url, mainFrame) => {
      if (mainFrame && view === current) report({ status: 'ready', url: displayUrl(url) });
    });
    void page.loadURL(target.href).catch(failed);
  }

  host.ipc.handle(BROWSER_CHANNEL, async (event, token: string, action: BrowserAction) => {
    if (
      event.senderFrame !== host.mainFrame ||
      !grant ||
      token !== grant ||
      !view ||
      !ready ||
      !hasVisibleBounds(bounds) ||
      picking
    ) {
      return 'Preview not shared or user is inspecting the page.';
    }
    if (view.webContents.isLoadingMainFrame()) return 'Preview is loading.';
    return browserAction(view.webContents, action, shareRevision);
  });

  host.ipc.handle(PREVIEW_CAPTURE_CHANNEL, async (event): Promise<PreviewCaptureResult | null> => {
    if (
      event.senderFrame !== host.mainFrame ||
      !view ||
      !ready ||
      !hasVisibleBounds(bounds) ||
      picking ||
      view.webContents.isLoadingMainFrame()
    ) {
      return null;
    }
    const captured = view;
    const attempt = generation;
    const formatter = formatDisplayUrl;
    const image = await captured.webContents.capturePage().catch(() => null);
    if (!image || image.isEmpty() || view !== captured || generation !== attempt || captured.webContents.isDestroyed()) {
      return null;
    }
    const { width } = image.getSize();
    const output = width > MAX_CAPTURE_WIDTH ? image.resize({ width: MAX_CAPTURE_WIDTH }) : image;
    const rawUrl = captured.webContents.getURL();
    let url = rawUrl;
    if (formatter) {
      try {
        url = formatter(rawUrl);
      } catch {
        url = rawUrl;
      }
    }
    return { dataUrl: output.toDataURL(), url };
  });

  // Only the chat window can issue commands. The child can only answer a pending pick.
  host.ipc.on(PREVIEW_CHANNEL, (event, command: PreviewCommand) => {
    if (event.senderFrame !== host.mainFrame || !command) return;
    switch (command.action) {
      case 'open': return void open(command.url, command.remote === true);
      case 'share':
        shareRevision++;
        grant = ready ? command.grant : null;
        return;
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
