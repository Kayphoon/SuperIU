import { EventEmitter } from 'node:events';
import { beforeEach, describe, expect, it, vi } from 'vitest';
import {
  BROWSER_CHANNEL,
  PICKER_CHANNEL,
  PREVIEW_CAPTURE_CHANNEL,
  PREVIEW_CHANNEL,
  type PreviewCommand,
  type PreviewState
} from '../src/ipc.js';

interface FakeNativeImage {
  isEmpty(): boolean;
  getSize(): { width: number; height: number };
  resize(opts: { width: number }): FakeNativeImage;
  toDataURL(): string;
}

const { createdViews, browserActionMock, FakeWebContentsView, makeImage } = await vi.hoisted(async () => {
  const { EventEmitter: EE } = await import('node:events');

  function makeImage(
    width: number,
    height: number,
    dataUrl = 'data:image/png;base64,QUJD',
    empty = false
  ): FakeNativeImage {
    return {
      isEmpty: () => empty,
      getSize: () => ({ width, height }),
      resize: (opts) =>
        makeImage(opts.width, Math.round((height * opts.width) / width), `${dataUrl}-resized-${opts.width}`, empty),
      toDataURL: () => dataUrl
    };
  }

  const createdViews: FakeWebContentsViewType[] = [];
  const browserActionMock = vi.fn(async () => 'Snapshot OK');

  class FakeChildWebContents extends EE {
    mainFrame = { id: 'child-main' };
    ipc = new EE();
    destroyed = false;
    loading = false;
    currentUrl = 'about:blank';
    focused = false;
    reloaded = 0;
    sent: Array<{ channel: string; args: unknown[] }> = [];
    captureImpl: () => Promise<FakeNativeImage> = async () => makeImage(800, 600);
    session = {
      setPermissionCheckHandler: vi.fn(),
      setPermissionRequestHandler: vi.fn(),
      on: vi.fn(),
      webRequest: {
        onBeforeSendHeaders: vi.fn(),
        onBeforeRequest: vi.fn()
      }
    };

    setWindowOpenHandler = vi.fn();
    loadURL = vi.fn(async (url: string) => {
      this.currentUrl = url;
    });
    getURL = () => this.currentUrl;
    isDestroyed = () => this.destroyed;
    isLoadingMainFrame = () => this.loading;
    focus = () => {
      this.focused = true;
    };
    reload = () => {
      this.reloaded++;
    };
    close = () => {
      this.destroyed = true;
    };
    send = (channel: string, ...args: unknown[]) => {
      this.sent.push({ channel, args });
    };
    capturePage = () => this.captureImpl();
  }

  class FakeWebContentsView {
    webContents = new FakeChildWebContents();
    bounds: Electron.Rectangle | null = null;
    visible = false;
    setBounds = vi.fn((rect: Electron.Rectangle) => {
      this.bounds = rect;
    });
    setVisible = vi.fn((next: boolean) => {
      this.visible = next;
    });
    constructor() {
      createdViews.push(this);
    }
  }

  type FakeWebContentsViewType = FakeWebContentsView;
  return { createdViews, browserActionMock, FakeWebContentsView, makeImage };
});

vi.mock('electron', () => ({
  WebContentsView: FakeWebContentsView
}));

vi.mock('@agent/ui', () => ({
  startPreviewRelay: vi.fn()
}));

vi.mock('../src/browser_action.js', () => ({
  browserAction: (...args: unknown[]) => browserActionMock(...args)
}));

import { attachLocalPreview } from '../src/local_preview.js';

function createHostWindow() {
  const hostMainFrame = { id: 'host-main' };
  const handlers = new Map<string, (event: { senderFrame: unknown }, ...args: unknown[]) => unknown>();
  const ipcListeners = new Map<string, (event: { senderFrame: unknown }, ...args: unknown[]) => void>();
  const states: PreviewState[] = [];
  const childViews: unknown[] = [];

  const host = Object.assign(new EventEmitter(), {
    mainFrame: hostMainFrame,
    focused: false,
    destroyed: false,
    zoomFactor: 1,
    getURL: () => 'http://127.0.0.1:4000/',
    getZoomFactor: () => host.zoomFactor,
    isDestroyed: () => host.destroyed,
    focus: () => {
      host.focused = true;
    },
    send: (channel: string, payload: PreviewState) => {
      if (channel === PREVIEW_CHANNEL) states.push(payload);
    },
    ipc: {
      handle: (channel: string, fn: (event: { senderFrame: unknown }, ...args: unknown[]) => unknown) => {
        handlers.set(channel, fn);
      },
      on: (channel: string, fn: (event: { senderFrame: unknown }, ...args: unknown[]) => void) => {
        ipcListeners.set(channel, fn);
      }
    },
    session: {
      cookies: { get: vi.fn(async () => []) }
    }
  });

  const win = Object.assign(new EventEmitter(), {
    webContents: host,
    destroyed: false,
    isDestroyed: () => win.destroyed,
    contentView: {
      addChildView: (view: unknown) => {
        childViews.push(view);
      },
      removeChildView: (view: unknown) => {
        const idx = childViews.indexOf(view);
        if (idx >= 0) childViews.splice(idx, 1);
      }
    }
  });

  attachLocalPreview(win as unknown as Electron.BrowserWindow, () => 4000, () => null);

  return {
    win,
    host,
    states,
    childViews,
    sendCommand: (command: PreviewCommand, senderFrame: unknown = hostMainFrame) => {
      ipcListeners.get(PREVIEW_CHANNEL)?.({ senderFrame }, command);
    },
    invokeCapture: (senderFrame: unknown = hostMainFrame) =>
      handlers.get(PREVIEW_CAPTURE_CHANNEL)?.({ senderFrame }) as Promise<{ dataUrl: string; url: string } | null>,
    invokeBrowser: (grant: string, action: unknown, senderFrame: unknown = hostMainFrame) =>
      handlers.get(BROWSER_CHANNEL)?.({ senderFrame }, grant, action) as Promise<string>
  };
}

describe('attachLocalPreview native workbench behavior', () => {
  beforeEach(() => {
    createdViews.length = 0;
    browserActionMock.mockClear();
  });

  it('captures the live native view, resizes wide captures, and guards visibility/picking', async () => {
    const harness = createHostWindow();
    harness.sendCommand({ action: 'layout', bounds: { x: 10, y: 50, width: 640, height: 480 } });
    harness.sendCommand({ action: 'open', url: 'localhost:5173/demo' });
    await Promise.resolve();

    const view = createdViews[0];
    expect(view).toBeDefined();
    expect(harness.states[0]).toEqual({ status: 'loading' });

    // Not ready yet -> capture returns null
    expect(await harness.invokeCapture()).toBeNull();

    view.webContents.currentUrl = 'http://localhost:5173/demo';
    view.webContents.emit('did-finish-load');
    expect(harness.states.at(-1)).toEqual({ status: 'ready', url: 'http://localhost:5173/demo' });
    expect(view.visible).toBe(true);
    expect(view.bounds).toEqual({ x: 10, y: 50, width: 640, height: 480 });

    // Wide capture is resized to max 1440px
    view.webContents.captureImpl = async () => makeImage(2560, 1440, 'data:image/png;base64,V0lERQ==');
    const shot = await harness.invokeCapture();
    expect(shot).toEqual({
      dataUrl: 'data:image/png;base64,V0lERQ==-resized-1440',
      url: 'http://localhost:5173/demo'
    });

    // Rejects untrusted frame
    expect(await harness.invokeCapture({ id: 'other-frame' })).toBeNull();

    // Rejects while picking is active
    harness.sendCommand({ action: 'pick', enabled: true });
    expect(await harness.invokeCapture()).toBeNull();

    // Hiding via zero-area or null bounds hides view and cancels picking
    harness.sendCommand({ action: 'layout', bounds: { x: 0, y: 0, width: 0, height: 0 } });
    expect(view.visible).toBe(false);
    expect(view.webContents.sent.at(-1)).toEqual({ channel: PICKER_CHANNEL, args: [false] });
    expect(await harness.invokeCapture()).toBeNull();
  });

  it('discards an in-flight capture if the preview closes before capturePage resolves', async () => {
    const harness = createHostWindow();
    harness.sendCommand({ action: 'layout', bounds: { x: 0, y: 0, width: 500, height: 400 } });
    harness.sendCommand({ action: 'open', url: 'http://127.0.0.1:5173/' });
    await Promise.resolve();

    const view = createdViews[0];
    let resolveCapture!: (img: FakeNativeImage) => void;
    view.webContents.captureImpl = () =>
      new Promise((resolve) => {
        resolveCapture = resolve;
      });
    view.webContents.emit('did-finish-load');

    const pending = harness.invokeCapture();
    harness.sendCommand({ action: 'close' });
    resolveCapture(makeImage(500, 400));

    expect(await pending).toBeNull();
    expect(harness.childViews).toHaveLength(0);
    expect(view.webContents.destroyed).toBe(true);
  });

  it('preserves picking, sharing permissions, and mobile-width layout bounds', async () => {
    const harness = createHostWindow();
    harness.host.zoomFactor = 1.5;
    harness.sendCommand({ action: 'layout', bounds: { x: 100, y: 80, width: 390, height: 640 } });
    harness.sendCommand({ action: 'open', url: 'localhost:5173' });
    await Promise.resolve();

    const view = createdViews[0];
    view.webContents.currentUrl = 'http://localhost:5173/';
    view.webContents.emit('did-finish-load');
    expect(view.bounds).toEqual({ x: 150, y: 120, width: 585, height: 960 });

    // Sharing grant gating
    expect(await harness.invokeBrowser('grant-1', { action: 'snapshot' })).toContain('Preview not shared');
    harness.sendCommand({ action: 'share', grant: 'grant-1' });
    expect(await harness.invokeBrowser('grant-1', { action: 'snapshot' })).toBe('Snapshot OK');
    expect(browserActionMock).toHaveBeenCalledTimes(1);

    // Picking blocks browser action and reports picked element
    harness.sendCommand({ action: 'pick', enabled: true });
    expect(await harness.invokeBrowser('grant-1', { action: 'snapshot' })).toContain('Preview not shared');

    view.webContents.ipc.emit(
      PICKER_CHANNEL,
      { senderFrame: view.webContents.mainFrame },
      { tag: 'button', selector: 'button.book', label: '立即报名' }
    );
    expect(harness.host.focused).toBe(true);
    expect(harness.states.at(-1)).toEqual({
      status: 'picked',
      element: { tag: 'button', selector: 'button.book', label: '立即报名', path: '/' }
    });

    // Closing revokes sharing
    harness.sendCommand({ action: 'close' });
    expect(await harness.invokeBrowser('grant-1', { action: 'snapshot' })).toContain('Preview not shared');
  });
});
