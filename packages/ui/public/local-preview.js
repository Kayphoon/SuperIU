import { getLanguage, onChange, t } from './i18n.js';

const reference = document.getElementById('preview-reference');
const share = document.getElementById('preview-share');
export let previewGrant = null;

const COPY = {
  zh: {
    browse: '浏览',
    pick: '点选',
    pickElement: '点选元素',
    cancel: '取消',
    desktop: '桌面宽度',
    mobile: '窄窗预览 (390px)',
    hideChat: '收起对话',
    showChat: '展开对话',
    paneSplit: '分屏',
    panePreview: '网页',
    paneChat: '对话',
    compareTitle: '前后对比',
    shotBefore: '截改前',
    retakeBefore: '重截改前',
    shotAfter: '截改后',
    retakeAfter: '重截改后',
    viewLive: '实时',
    viewBefore: '改前',
    viewAfter: '改后',
    viewSplit: '并排',
    clear: '清除',
    backToLive: '返回实时页面',
    referenceNote: '手动截图仅作网页参考，不等于候选版',
    readyNote: '手动截取改前与改后做网页参考',
    beforeCaptured: '已截改前，修改后再截改后对比',
    afterCaptured: '已截改后，补截改前即可对比',
    bothReady: '已就绪 · 可切换查看或到审阅核对',
    capturing: '正在截取真实页面…',
    captureFailed: '当前页面未就绪，未能截取',
    captureUnavailable: '当前环境不支持原生页面截图'
  },
  en: {
    browse: 'Browse',
    pick: 'Pick',
    pickElement: 'Pick element',
    cancel: 'Cancel',
    desktop: 'Desktop width',
    mobile: 'Mobile width (390px)',
    hideChat: 'Hide chat',
    showChat: 'Show chat',
    paneSplit: 'Split',
    panePreview: 'Page',
    paneChat: 'Chat',
    compareTitle: 'Compare',
    shotBefore: 'Shot before',
    retakeBefore: 'Retake before',
    shotAfter: 'Shot after',
    retakeAfter: 'Retake after',
    viewLive: 'Live',
    viewBefore: 'Before',
    viewAfter: 'After',
    viewSplit: 'Split',
    clear: 'Clear',
    backToLive: 'Back to live',
    referenceNote: 'Manual shots are visual reference only, not a candidate build',
    readyNote: 'Capture before and after manually for visual comparison',
    beforeCaptured: 'Before captured. Capture after changes to compare',
    afterCaptured: 'After captured. Capture before to complete comparison',
    bothReady: 'Before & after ready for comparison and Review',
    capturing: 'Capturing live page…',
    captureFailed: 'Page not ready to capture',
    captureUnavailable: 'Native page capture unavailable'
  }
};

function label(key) {
  const lang = getLanguage() === 'en' ? 'en' : 'zh';
  return COPY[lang][key] ?? COPY.zh[key] ?? key;
}

const ICONS = {
  desktop: 'M4 4h16a2 2 0 0 1 2 2v9a2 2 0 0 1-2 2H4a2 2 0 0 1-2-2V6a2 2 0 0 1 2-2m8 13v4m-4 0h8',
  phone: 'M8 2h8a2 2 0 0 1 2 2v16a2 2 0 0 1-2 2H8a2 2 0 0 1-2-2V4a2 2 0 0 1 2-2m3 17h2',
  browse: 'M12 2a10 10 0 1 0 .01 0M12 2c-3.6 4.2-3.6 15.8 0 20 3.6-4.2 3.6-15.8 0-20M2 12h20',
  pick: 'M10 4H4v6m10-6h6v6M4 14v6h6M11 11l4 11 2-5 5-2z',
  panel: 'M4 4h16a1 1 0 0 1 1 1v14a1 1 0 0 1-1 1H4a1 1 0 0 1-1-1V5a1 1 0 0 1 1-1m11 0v16',
  camera: 'M4 7h3l2-2h6l2 2h3a1 1 0 0 1 1 1v10a1 1 0 0 1-1 1H4a1 1 0 0 1-1-1V8a1 1 0 0 1 1-1m8 3a3.5 3.5 0 1 0 .01 0'
};

function makeIcon(name, size = 15) {
  const ns = 'http://www.w3.org/2000/svg';
  const svg = document.createElementNS(ns, 'svg');
  svg.setAttribute('width', String(size));
  svg.setAttribute('height', String(size));
  svg.setAttribute('viewBox', '0 0 24 24');
  svg.setAttribute('fill', 'none');
  svg.setAttribute('stroke', 'currentColor');
  svg.setAttribute('stroke-width', '1.8');
  svg.setAttribute('stroke-linecap', 'round');
  svg.setAttribute('stroke-linejoin', 'round');
  svg.setAttribute('aria-hidden', 'true');
  const path = document.createElementNS(ns, 'path');
  path.setAttribute('d', ICONS[name]);
  svg.append(path);
  return svg;
}

let beforeShot = null;
let afterShot = null;
let lastEmittedComparison = null;
let comparisonEpoch = 0;
let onComparisonReset = null;

function sameComparison(a, b) {
  if (a === b) return true;
  if (!a || !b) return false;
  return a.before === b.before && a.after === b.after && a.url === b.url;
}

function emitComparisonIfChanged() {
  const next = getComparison();
  if (sameComparison(lastEmittedComparison, next)) return;
  lastEmittedComparison = next;
  window.dispatchEvent(new Event('preview-comparison'));
}

export function getComparison() {
  if (!beforeShot || !afterShot) return null;
  return {
    before: beforeShot.dataUrl,
    after: afterShot.dataUrl,
    url: afterShot.url || beforeShot.url || ''
  };
}

function clearComparisonState() {
  comparisonEpoch++;
  const hadData = Boolean(beforeShot || afterShot);
  beforeShot = null;
  afterShot = null;
  if (onComparisonReset) onComparisonReset();
  if (hadData) emitComparisonIfChanged();
}

function setSharing(enabled) {
  if (enabled === Boolean(previewGrant)) return;
  previewGrant = enabled ? crypto.randomUUID() : null;
  if (share) {
    share.setAttribute('aria-pressed', String(enabled));
    share.dataset.i18n = enabled ? 'preview.stop' : 'preview.share';
    share.textContent = t(share.dataset.i18n);
  }
  window.superiuDesktop?.localPreview?.({ action: 'share', grant: previewGrant });
}

export async function replyToBrowser({ id, action }, grant, signal) {
  // A buffered frame may arrive after the originating turn timed out or was cancelled.
  const started = performance.now();
  const claim = await fetch('/api/browser/claim', {
    method: 'POST', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify({ id }), signal
  }).then(response => response.ok ? response.json() : null).catch(() => null);
  if (!claim || signal.aborted || performance.now() - started >= claim.remainingMs) return;
  let result = 'Preview sharing stopped.';
  if (grant && grant === previewGrant) {
    result = await window.superiuDesktop.browserAction(grant, action).catch(() => 'Page changed. Take a new snapshot.');
    if (grant !== previewGrant) result = 'Preview sharing stopped.';
  }
  // A lost reply must never cause the page action to run twice.
  await fetch('/api/browser/result', {
    method: 'POST', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify({ id, result })
  }).catch(() => console.warn('Browser result delivery failed'));
}

export function clearPreviewReference() {
  setSharing(false);
  const pick = document.getElementById('preview-pick');
  if (pick?.getAttribute('aria-pressed') === 'true') pick.click();
  removeReference();
  clearComparisonState();
}

function removeReference() {
  if (!reference) return;
  reference.hidden = true;
  reference.removeAttribute('title');
  const refLabel = document.getElementById('preview-reference-label');
  const refDetail = document.getElementById('preview-reference-detail');
  if (refLabel) refLabel.textContent = '';
  if (refDetail) refDetail.textContent = '';
}

export function takePreviewReference() {
  if (!reference || reference.hidden) return '';
  const context = `\n\n${t('preview.context')}\n${reference.title}`;
  removeReference();
  return context;
}

function rectsOverlap(a, b) {
  return a.width > 0 && a.height > 0 && b.width > 0 && b.height > 0 &&
    a.left < b.right && a.right > b.left && a.top < b.bottom && a.bottom > b.top;
}

function waitPaint(ms = 120) {
  return new Promise(resolve => {
    requestAnimationFrame(() => requestAnimationFrame(() => setTimeout(resolve, ms)));
  });
}

function setupPreview(desktop) {
  const toggle = document.getElementById('btn-preview');
  const panel = document.getElementById('local-preview');
  const form = document.getElementById('preview-form');
  const address = document.getElementById('preview-address');
  const viewport = document.getElementById('preview-viewport');
  const hint = document.getElementById('preview-hint');
  const reload = document.getElementById('preview-reload');
  const pick = document.getElementById('preview-pick');
  const picking = document.getElementById('preview-picking');
  const openBtn = document.getElementById('preview-open');
  const closeBtn = document.getElementById('preview-close');
  const prompt = document.getElementById('prompt');
  const source = document.getElementById('preview-source');
  if (!toggle || !panel || !form || !address || !viewport || !hint || !reload || !pick || !picking || !openBtn || !closeBtn || !source) {
    return;
  }

  let currentStatus = 'idle';
  let currentUrl = '';
  let deviceMode = 'desktop'; // 'desktop' | 'mobile'
  let viewMode = 'live'; // 'live' | 'before' | 'after' | 'split'
  let narrowPane = 'split'; // 'split' | 'preview' | 'chat'
  let soloMode = false;
  let capturing = false;
  let captureError = '';

  // ── Mount C Workbench chrome around existing DOM nodes ───────────────────
  const shell = document.createElement('div');
  shell.className = 'siu-preview-shell';

  // Status dot + URL pill
  const statusDot = document.createElement('span');
  statusDot.className = 'siu-preview-dot';
  statusDot.dataset.status = 'idle';
  statusDot.setAttribute('aria-hidden', 'true');

  const urlPill = document.createElement('div');
  urlPill.className = 'siu-preview-url-pill';

  // Picking status bar (shown in place of URL pill while picking)
  const pickingBar = document.createElement('div');
  pickingBar.className = 'siu-preview-picking-bar';
  pickingBar.hidden = true;
  const pickCancelBtn = document.createElement('button');
  pickCancelBtn.type = 'button';
  pickCancelBtn.id = 'preview-pick-cancel';
  pickCancelBtn.className = 'siu-preview-pick-cancel';

  // Device width segmented switcher
  const devicesGroup = document.createElement('div');
  devicesGroup.className = 'siu-preview-devices';
  devicesGroup.setAttribute('role', 'group');

  const desktopBtn = document.createElement('button');
  desktopBtn.type = 'button';
  desktopBtn.id = 'preview-device-desktop';
  desktopBtn.className = 'siu-preview-seg-btn';
  desktopBtn.setAttribute('aria-pressed', 'true');
  desktopBtn.append(makeIcon('desktop', 16));

  const mobileBtn = document.createElement('button');
  mobileBtn.type = 'button';
  mobileBtn.id = 'preview-device-mobile';
  mobileBtn.className = 'siu-preview-seg-btn';
  mobileBtn.setAttribute('aria-pressed', 'false');
  mobileBtn.append(makeIcon('phone', 16));
  devicesGroup.append(desktopBtn, mobileBtn);

  // Browse / Pick segmented mode switcher (reuses #preview-pick)
  const modeGroup = document.createElement('div');
  modeGroup.className = 'siu-preview-mode';
  modeGroup.setAttribute('role', 'group');
  modeGroup.hidden = true;

  const browseBtn = document.createElement('button');
  browseBtn.type = 'button';
  browseBtn.id = 'preview-browse';
  browseBtn.className = 'siu-preview-seg-btn';
  browseBtn.setAttribute('aria-pressed', 'true');
  const browseText = document.createElement('span');
  browseBtn.append(makeIcon('browse', 15), browseText);

  const pickText = document.createElement('span');
  pickText.className = 'siu-preview-pick-text';
  pick.append(pickText);
  modeGroup.append(browseBtn, pick);

  // Narrow-window pane switcher (Split / Page / Chat)
  const narrowGroup = document.createElement('div');
  narrowGroup.className = 'siu-preview-narrow-tabs';
  narrowGroup.setAttribute('role', 'group');

  const narrowBtns = {};
  for (const key of ['split', 'preview', 'chat']) {
    const btn = document.createElement('button');
    btn.type = 'button';
    btn.id = `preview-pane-${key}`;
    btn.className = 'siu-preview-seg-btn';
    btn.setAttribute('aria-pressed', String(key === 'split'));
    narrowBtns[key] = btn;
    narrowGroup.append(btn);
  }

  // Solo chat collapse toggle (wide view)
  const soloBtn = document.createElement('button');
  soloBtn.type = 'button';
  soloBtn.id = 'preview-solo';
  soloBtn.className = 'siu-preview-tool-btn';
  soloBtn.setAttribute('aria-pressed', 'false');
  soloBtn.append(makeIcon('panel', 16));

  const actionsGroup = document.createElement('div');
  actionsGroup.className = 'siu-preview-actions';

  // Assemble toolbar preserving all original element IDs
  urlPill.append(statusDot, source, address, openBtn, reload);
  pickingBar.append(picking, pickCancelBtn);
  actionsGroup.append(share, narrowGroup, soloBtn, closeBtn);
  form.replaceChildren(urlPill, pickingBar, devicesGroup, modeGroup, actionsGroup);

  // Manual before/after comparison bar
  const compareBar = document.createElement('div');
  compareBar.id = 'preview-compare-bar';
  compareBar.className = 'siu-preview-compare';
  compareBar.hidden = true;

  const compareTitle = document.createElement('span');
  compareTitle.className = 'siu-preview-compare-title';

  const captureGroup = document.createElement('div');
  captureGroup.className = 'siu-preview-capture-group';

  const captureBeforeBtn = document.createElement('button');
  captureBeforeBtn.type = 'button';
  captureBeforeBtn.id = 'preview-capture-before';
  captureBeforeBtn.className = 'siu-preview-chip';
  const beforeCapDot = document.createElement('i');
  beforeCapDot.className = 'siu-preview-swatch';
  beforeCapDot.dataset.kind = 'before';
  const captureBeforeText = document.createElement('span');
  captureBeforeBtn.append(makeIcon('camera', 14), beforeCapDot, captureBeforeText);

  const captureAfterBtn = document.createElement('button');
  captureAfterBtn.type = 'button';
  captureAfterBtn.id = 'preview-capture-after';
  captureAfterBtn.className = 'siu-preview-chip';
  const afterCapDot = document.createElement('i');
  afterCapDot.className = 'siu-preview-swatch';
  afterCapDot.dataset.kind = 'after';
  const captureAfterText = document.createElement('span');
  captureAfterBtn.append(makeIcon('camera', 14), afterCapDot, captureAfterText);
  captureGroup.append(captureBeforeBtn, captureAfterBtn);

  const compareTabs = document.createElement('div');
  compareTabs.className = 'siu-preview-compare-tabs';
  compareTabs.setAttribute('role', 'group');
  compareTabs.hidden = true;

  const viewLiveBtn = document.createElement('button');
  viewLiveBtn.type = 'button';
  viewLiveBtn.id = 'preview-view-live';
  viewLiveBtn.className = 'siu-preview-seg-btn';
  viewLiveBtn.setAttribute('aria-pressed', 'true');

  const viewBeforeBtn = document.createElement('button');
  viewBeforeBtn.type = 'button';
  viewBeforeBtn.id = 'preview-view-before';
  viewBeforeBtn.className = 'siu-preview-seg-btn';
  viewBeforeBtn.setAttribute('aria-pressed', 'false');
  const tabBeforeDot = document.createElement('i');
  tabBeforeDot.className = 'siu-preview-swatch';
  tabBeforeDot.dataset.kind = 'before';
  const viewBeforeText = document.createElement('span');
  viewBeforeBtn.append(tabBeforeDot, viewBeforeText);

  const viewAfterBtn = document.createElement('button');
  viewAfterBtn.type = 'button';
  viewAfterBtn.id = 'preview-view-after';
  viewAfterBtn.className = 'siu-preview-seg-btn';
  viewAfterBtn.setAttribute('aria-pressed', 'false');
  const tabAfterDot = document.createElement('i');
  tabAfterDot.className = 'siu-preview-swatch';
  tabAfterDot.dataset.kind = 'after';
  const viewAfterText = document.createElement('span');
  viewAfterBtn.append(tabAfterDot, viewAfterText);

  const viewSplitBtn = document.createElement('button');
  viewSplitBtn.type = 'button';
  viewSplitBtn.id = 'preview-view-split';
  viewSplitBtn.className = 'siu-preview-seg-btn';
  viewSplitBtn.setAttribute('aria-pressed', 'false');

  compareTabs.append(viewLiveBtn, viewBeforeBtn, viewAfterBtn, viewSplitBtn);

  const compareNote = document.createElement('span');
  compareNote.className = 'siu-preview-compare-note';
  compareNote.setAttribute('role', 'status');

  const compareClearBtn = document.createElement('button');
  compareClearBtn.type = 'button';
  compareClearBtn.id = 'preview-compare-clear';
  compareClearBtn.className = 'siu-preview-clear';
  compareClearBtn.hidden = true;

  compareBar.append(compareTitle, captureGroup, compareTabs, compareNote, compareClearBtn);

  // Stage frame inside #preview-viewport (sized to 100% in desktop, 390px in mobile)
  const stageFrame = document.createElement('div');
  stageFrame.id = 'preview-stage-frame';
  const existingEmptyIcon = viewport.querySelector('svg');
  if (existingEmptyIcon) existingEmptyIcon.classList.add('siu-preview-empty-icon');
  while (viewport.firstChild) stageFrame.append(viewport.firstChild);

  const compareStage = document.createElement('div');
  compareStage.id = 'preview-compare-stage';
  compareStage.hidden = true;
  stageFrame.append(compareStage);
  viewport.append(stageFrame);
  viewport.dataset.device = deviceMode;

  shell.append(form, compareBar, viewport);
  panel.replaceChildren(shell);

  source.hidden = !desktop.browserAction;

  function renderCompareStage() {
    if (viewMode === 'live') {
      compareStage.hidden = true;
      compareStage.replaceChildren();
      return;
    }
    const items = [];
    if ((viewMode === 'before' || viewMode === 'split') && beforeShot) {
      items.push({ kind: 'before', title: label('viewBefore'), shot: beforeShot });
    }
    if ((viewMode === 'after' || viewMode === 'split') && afterShot) {
      items.push({ kind: 'after', title: label('viewAfter'), shot: afterShot });
    }
    if (items.length === 0) {
      viewMode = 'live';
      compareStage.hidden = true;
      compareStage.replaceChildren();
      return;
    }
    compareStage.hidden = false;
    const grid = document.createElement('div');
    grid.className = 'siu-preview-shots';
    grid.dataset.mode = items.length > 1 ? 'split' : 'single';

    for (const item of items) {
      const fig = document.createElement('figure');
      fig.className = 'siu-preview-shot';
      const cap = document.createElement('figcaption');
      const badge = document.createElement('span');
      badge.className = 'siu-preview-shot-badge';
      const dot = document.createElement('i');
      dot.className = 'siu-preview-swatch';
      dot.dataset.kind = item.kind;
      const name = document.createElement('span');
      name.textContent = item.title;
      badge.append(dot, name);

      const urlSpan = document.createElement('span');
      urlSpan.className = 'siu-preview-shot-url';
      urlSpan.textContent = item.shot.url || '';
      urlSpan.title = item.shot.url || '';
      cap.append(badge, urlSpan);

      const img = document.createElement('img');
      img.src = item.shot.dataUrl;
      img.alt = `${item.title}${item.shot.url ? ` · ${item.shot.url}` : ''}`;
      fig.append(cap, img);
      grid.append(fig);
    }

    const foot = document.createElement('div');
    foot.className = 'siu-preview-compare-foot';
    const disclaimer = document.createElement('span');
    disclaimer.textContent = label('referenceNote');
    const backBtn = document.createElement('button');
    backBtn.type = 'button';
    backBtn.className = 'siu-preview-chip';
    backBtn.textContent = label('backToLive');
    backBtn.addEventListener('click', () => setViewMode('live'));
    foot.append(disclaimer, backBtn);

    compareStage.replaceChildren(grid, foot);
  }

  function syncCompareUI() {
    const hasBefore = Boolean(beforeShot);
    const hasAfter = Boolean(afterShot);
    const hasAny = hasBefore || hasAfter;
    const canCapture = currentStatus === 'ready' && !capturing && typeof desktop.capturePreview === 'function';

    compareBar.hidden = currentStatus !== 'ready' && !hasAny;
    captureBeforeBtn.disabled = !canCapture;
    captureAfterBtn.disabled = !canCapture;
    captureBeforeBtn.dataset.captured = String(hasBefore);
    captureAfterBtn.dataset.captured = String(hasAfter);
    captureBeforeText.textContent = hasBefore ? label('retakeBefore') : label('shotBefore');
    captureAfterText.textContent = hasAfter ? label('retakeAfter') : label('shotAfter');

    compareTabs.hidden = !hasAny;
    viewLiveBtn.setAttribute('aria-pressed', String(viewMode === 'live'));
    viewBeforeBtn.setAttribute('aria-pressed', String(viewMode === 'before'));
    viewAfterBtn.setAttribute('aria-pressed', String(viewMode === 'after'));
    viewSplitBtn.setAttribute('aria-pressed', String(viewMode === 'split'));
    viewBeforeBtn.disabled = !hasBefore;
    viewAfterBtn.disabled = !hasAfter;
    viewSplitBtn.disabled = !(hasBefore && hasAfter);
    compareClearBtn.hidden = !hasAny;

    compareNote.dataset.error = String(Boolean(captureError));
    compareNote.dataset.busy = String(capturing);
    if (capturing) {
      compareNote.textContent = label('capturing');
    } else if (captureError) {
      compareNote.textContent = captureError;
    } else if (hasBefore && hasAfter) {
      compareNote.textContent = label('bothReady');
    } else if (hasBefore) {
      compareNote.textContent = label('beforeCaptured');
    } else if (hasAfter) {
      compareNote.textContent = label('afterCaptured');
    } else if (typeof desktop.capturePreview !== 'function') {
      compareNote.textContent = label('captureUnavailable');
    } else {
      compareNote.textContent = label('readyNote');
    }

    renderCompareStage();
  }

  function updateCopy() {
    browseText.textContent = label('browse');
    pickText.textContent = label('pick');
    pickCancelBtn.textContent = label('cancel');
    desktopBtn.title = label('desktop');
    desktopBtn.setAttribute('aria-label', label('desktop'));
    mobileBtn.title = label('mobile');
    mobileBtn.setAttribute('aria-label', label('mobile'));
    soloBtn.title = soloMode ? label('showChat') : label('hideChat');
    soloBtn.setAttribute('aria-label', soloBtn.title);
    narrowBtns.split.textContent = label('paneSplit');
    narrowBtns.preview.textContent = label('panePreview');
    narrowBtns.chat.textContent = label('paneChat');
    compareTitle.textContent = label('compareTitle');
    viewLiveBtn.textContent = label('viewLive');
    viewBeforeText.textContent = label('viewBefore');
    viewAfterText.textContent = label('viewAfter');
    viewSplitBtn.textContent = label('viewSplit');
    compareClearBtn.textContent = label('clear');
    syncCompareUI();
  }

  function setViewMode(next) {
    if (next === 'before' && !beforeShot) return;
    if (next === 'after' && !afterShot) return;
    if (next === 'split' && (!beforeShot || !afterShot)) return;
    viewMode = next;
    if (viewMode !== 'live' && !picking.hidden) setPicking(false);
    syncCompareUI();
    syncEmptyPlaceholder();
    layout();
  }

  function setDeviceMode(next) {
    deviceMode = next === 'mobile' ? 'mobile' : 'desktop';
    viewport.dataset.device = deviceMode;
    desktopBtn.setAttribute('aria-pressed', String(deviceMode === 'desktop'));
    mobileBtn.setAttribute('aria-pressed', String(deviceMode === 'mobile'));
    layout();
  }

  function setNarrowPane(next) {
    narrowPane = next === 'preview' || next === 'chat' ? next : 'split';
    panel.dataset.narrowPane = narrowPane;
    for (const [key, btn] of Object.entries(narrowBtns)) {
      btn.setAttribute('aria-pressed', String(key === narrowPane));
    }
    if (narrowPane === 'chat' && !picking.hidden) setPicking(false);
    layout();
  }

  function setSoloMode(enabled) {
    soloMode = Boolean(enabled);
    panel.dataset.solo = String(soloMode);
    soloBtn.setAttribute('aria-pressed', String(soloMode));
    soloBtn.title = soloMode ? label('showChat') : label('hideChat');
    soloBtn.setAttribute('aria-label', soloBtn.title);
    layout();
  }

  function syncEmptyPlaceholder() {
    const hideEmpty = currentStatus === 'ready' || viewMode !== 'live';
    hint.hidden = hideEmpty;
    if (existingEmptyIcon) {
      existingEmptyIcon.toggleAttribute('hidden', hideEmpty);
      existingEmptyIcon.style.display = hideEmpty ? 'none' : '';
    }
  }

  function setPicking(enabled) {
    if (enabled && currentStatus !== 'ready') return;
    if (enabled && viewMode !== 'live') {
      viewMode = 'live';
      syncCompareUI();
    }
    if (enabled && narrowPane === 'chat') {
      setNarrowPane('split');
    }
    picking.hidden = !enabled;
    pickingBar.hidden = !enabled;
    urlPill.hidden = enabled;
    pick.setAttribute('aria-pressed', String(enabled));
    browseBtn.setAttribute('aria-pressed', String(!enabled));
    address.hidden = enabled;
    source.hidden = enabled || !desktop.browserAction;
    share.hidden = enabled || currentStatus !== 'ready' || !desktop.browserAction;
    reload.hidden = enabled || currentStatus !== 'ready';
    openBtn.hidden = enabled;
    desktop.localPreview({ action: 'pick', enabled });
    if (enabled) layout();
  }

  function isViewActive() {
    if (panel.hidden) return false;
    const view = document.body?.dataset?.view;
    if (view && view !== 'preview') return false;
    return true;
  }

  // Native child views sit above HTML, including dialogs, menus, and overlapping popovers.
  function layout() {
    if (!isViewActive()) {
      const view = document.body?.dataset?.view;
      if (view && view !== 'preview') {
        if (previewGrant) setSharing(false);
        if (!picking.hidden) setPicking(false);
      }
      desktop.localPreview({ action: 'layout', bounds: null });
      return;
    }
    if (viewMode !== 'live' || narrowPane === 'chat') {
      desktop.localPreview({ action: 'layout', bounds: null });
      return;
    }
    const hardCover = document.querySelector(
      '.siu-overlay[data-open="true"], #menu-panel[data-open="true"], #connect-screen:not([hidden]), body[data-mobile-sidebar="true"]'
    );
    const frameRect = stageFrame.getBoundingClientRect();
    let covered = Boolean(hardCover);
    if (!covered) {
      for (const popover of document.querySelectorAll('.siu-popover:not([hidden]), #complete:not([hidden])')) {
        if (rectsOverlap(popover.getBoundingClientRect(), frameRect)) {
          covered = true;
          break;
        }
      }
    }
    if (covered && !picking.hidden) setPicking(false);
    const validRect = frameRect.width > 0 && frameRect.height > 0;
    desktop.localPreview({
      action: 'layout',
      bounds: covered || !validRect
        ? null
        : { x: frameRect.x, y: frameRect.y, width: frameRect.width, height: frameRect.height }
    });
  }

  async function captureSlot(slot) {
    if (typeof desktop.capturePreview !== 'function') {
      captureError = label('captureUnavailable');
      syncCompareUI();
      return;
    }
    if (currentStatus !== 'ready' || capturing) {
      captureError = label('captureFailed');
      syncCompareUI();
      return;
    }
    const epoch = comparisonEpoch;
    capturing = true;
    captureError = '';
    const neededRestore = viewMode !== 'live' || !picking.hidden || narrowPane === 'chat';
    if (narrowPane === 'chat') setNarrowPane('split');
    if (!picking.hidden) setPicking(false);
    if (viewMode !== 'live') viewMode = 'live';
    syncCompareUI();
    layout();
    if (neededRestore) await waitPaint(140);

    const shot = await desktop.capturePreview().catch(() => null);
    capturing = false;
    if (epoch !== comparisonEpoch) {
      syncCompareUI();
      return;
    }
    if (!shot || typeof shot.dataUrl !== 'string' || !shot.dataUrl.startsWith('data:image/')) {
      captureError = label('captureFailed');
      syncCompareUI();
      return;
    }
    const normalized = { dataUrl: shot.dataUrl, url: shot.url || currentUrl || address.value || '' };
    if (slot === 'before') {
      beforeShot = normalized;
    } else {
      afterShot = normalized;
    }
    captureError = '';
    syncCompareUI();
    emitComparisonIfChanged();
  }

  onComparisonReset = () => {
    captureError = '';
    if (viewMode !== 'live') viewMode = 'live';
    syncCompareUI();
    layout();
  };

  source.addEventListener('change', () => {
    desktop.localPreview({ action: 'close' });
    showState({ status: 'idle' });
    address.focus();
    address.select();
  });
  share.addEventListener('click', () => setSharing(!previewGrant));
  pick.addEventListener('click', () => setPicking(picking.hidden));
  browseBtn.addEventListener('click', () => {
    if (!picking.hidden) setPicking(false);
    if (viewMode !== 'live') setViewMode('live');
  });
  pickCancelBtn.addEventListener('click', () => setPicking(false));
  desktopBtn.addEventListener('click', () => setDeviceMode('desktop'));
  mobileBtn.addEventListener('click', () => setDeviceMode('mobile'));
  soloBtn.addEventListener('click', () => setSoloMode(!soloMode));
  for (const [key, btn] of Object.entries(narrowBtns)) {
    btn.addEventListener('click', () => setNarrowPane(key));
  }
  captureBeforeBtn.addEventListener('click', () => void captureSlot('before'));
  captureAfterBtn.addEventListener('click', () => void captureSlot('after'));
  viewLiveBtn.addEventListener('click', () => setViewMode('live'));
  viewBeforeBtn.addEventListener('click', () => setViewMode('before'));
  viewAfterBtn.addEventListener('click', () => setViewMode('after'));
  viewSplitBtn.addEventListener('click', () => setViewMode('split'));
  compareClearBtn.addEventListener('click', () => clearComparisonState());

  window.addEventListener('keydown', event => {
    if (event.key !== 'Escape' || picking.hidden) return;
    event.stopImmediatePropagation();
    event.preventDefault();
    setPicking(false);
  }, true);

  document.getElementById('preview-remove')?.addEventListener('click', () => {
    removeReference();
    prompt?.focus();
  });

  new ResizeObserver(layout).observe(stageFrame);
  window.addEventListener('resize', layout);
  const narrowMedia = window.matchMedia('(max-width: 959px)');
  narrowMedia.addEventListener('change', layout);

  const overlays = new MutationObserver(() => {
    if (panel.hidden) {
      if (previewGrant) setSharing(false);
      if (!picking.hidden) setPicking(false);
      desktop.localPreview({ action: 'layout', bounds: null });
      return;
    }
    layout();
  });
  for (const node of document.querySelectorAll('.siu-overlay, #menu-panel, #connect-screen, .siu-popover, #complete')) {
    overlays.observe(node, { attributeFilter: ['data-open', 'hidden'] });
  }
  overlays.observe(panel, { attributeFilter: ['hidden'] });
  if (document.body) {
    overlays.observe(document.body, { attributeFilter: ['data-view', 'data-mobile-sidebar'] });
  }

  function showState({ status, url, element }) {
    if (status === 'picked' && picking.hidden) return;
    if (!picking.hidden) setPicking(false);
    if (status === 'picked') {
      if (!element) return;
      const elLabel = element.label ? `${element.tag} ${JSON.stringify(element.label)}` : element.tag;
      const detail = [element.source, element.path, element.selector].filter(Boolean).join(' · ');
      const refLabel = document.getElementById('preview-reference-label');
      const refDetail = document.getElementById('preview-reference-detail');
      if (refLabel) refLabel.textContent = elLabel;
      if (refDetail) refDetail.textContent = detail;
      if (reference) {
        reference.title = `${elLabel}\n${detail}`;
        reference.hidden = false;
      }
      if (narrowPane === 'preview') setNarrowPane('split');
      if (soloMode) setSoloMode(false);
      prompt?.focus();
      return;
    }

    currentStatus = status;
    statusDot.dataset.status = status;
    const isReady = status === 'ready';
    pick.hidden = reload.hidden = !isReady;
    modeGroup.hidden = !isReady;
    share.hidden = !isReady || !desktop.browserAction;

    if (isReady) {
      currentUrl = url || '';
      address.value = currentUrl;
      browseBtn.setAttribute('aria-pressed', 'true');
      pick.setAttribute('aria-pressed', 'false');
    } else {
      setSharing(false);
      let hintStatus = status;
      if (hintStatus === 'idle' && source.value === 'remote') hintStatus = 'remoteIdle';
      hint.dataset.i18n = `preview.${hintStatus}`;
      hint.textContent = t(hint.dataset.i18n);
    }
    syncCompareUI();
    syncEmptyPlaceholder();
    layout();
  }

  desktop.onLocalPreview(showState);
  onChange(updateCopy);
  updateCopy();

  toggle.hidden = false;
  toggle.addEventListener('click', (event) => {
    panel.hidden = !panel.hidden;
    toggle.setAttribute('aria-expanded', String(!panel.hidden));
    if (toggle.classList.contains('siu-btn')) toggle.classList.toggle('siu-btn--accent', !panel.hidden);
    if (panel.hidden) {
      setSharing(false);
      if (!picking.hidden) setPicking(false);
      if (viewMode !== 'live') {
        viewMode = 'live';
        syncCompareUI();
      }
      currentStatus = 'idle';
      statusDot.dataset.status = 'idle';
      syncEmptyPlaceholder();
      desktop.localPreview({ action: 'close' });
      if (event.isTrusted) toggle.focus();
    } else {
      showState({ status: 'idle' });
      address.focus();
      address.select();
    }
  });

  closeBtn.addEventListener('click', () => toggle.click());
  reload.addEventListener('click', () => {
    if (viewMode !== 'live') setViewMode('live');
    desktop.localPreview({ action: 'reload' });
  });
  form.addEventListener('submit', (event) => {
    event.preventDefault();
    if (viewMode !== 'live') {
      viewMode = 'live';
      syncCompareUI();
    }
    if (narrowPane === 'chat') setNarrowPane('split');
    layout();
    setSharing(false);
    desktop.localPreview({ action: 'open', url: address.value, remote: source.value === 'remote' });
  });
}

if (window.superiuDesktop?.localPreview) setupPreview(window.superiuDesktop);
