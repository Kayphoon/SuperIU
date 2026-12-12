import { t } from './i18n.js';

const reference = document.getElementById('preview-reference');
const share = document.getElementById('preview-share');
export let previewGrant = null;

function setSharing(enabled) {
  if (enabled === Boolean(previewGrant)) return;
  previewGrant = enabled ? crypto.randomUUID() : null;
  share.setAttribute('aria-pressed', String(enabled));
  share.dataset.i18n = enabled ? 'preview.stop' : 'preview.share';
  share.textContent = t(share.dataset.i18n);
  window.superiuDesktop.localPreview({ action: 'share', grant: previewGrant });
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
  if (pick.getAttribute('aria-pressed') === 'true') pick.click();
  removeReference();
}

function removeReference() {
  reference.hidden = true;
  reference.removeAttribute('title');
  document.getElementById('preview-reference-label').textContent = '';
  document.getElementById('preview-reference-detail').textContent = '';
}

export function takePreviewReference() {
  if (reference.hidden) return '';
  const context = `\n\n${t('preview.context')}\n${reference.title}`;
  removeReference();
  return context;
}

function setupPreview(desktop) {
  const toggle = document.getElementById('btn-preview');
  const panel = document.getElementById('local-preview');
  const address = document.getElementById('preview-address');
  const viewport = document.getElementById('preview-viewport');
  const hint = document.getElementById('preview-hint');
  const reload = document.getElementById('preview-reload');
  const pick = document.getElementById('preview-pick');
  const picking = document.getElementById('preview-picking');
  const prompt = document.getElementById('prompt');
  const source = document.getElementById('preview-source');
  source.hidden = !desktop.browserAction;
  source.addEventListener('change', () => {
    desktop.localPreview({ action: 'close' });
    showState({ status: 'idle' });
    address.focus();
    address.select();
  });
  share.addEventListener('click', () => setSharing(!previewGrant));

  function setPicking(enabled) {
    picking.hidden = !enabled;
    pick.setAttribute('aria-pressed', String(enabled));
    address.hidden = enabled;
    source.hidden = enabled || !desktop.browserAction;
    share.hidden = enabled || pick.hidden || !desktop.browserAction;
    reload.hidden = enabled || pick.hidden;
    document.getElementById('preview-open').hidden = enabled;
    desktop.localPreview({ action: 'pick', enabled });
  }
  pick.addEventListener('click', () => setPicking(picking.hidden));
  window.addEventListener('keydown', event => {
    if (event.key !== 'Escape' || picking.hidden) return;
    event.stopImmediatePropagation();
    event.preventDefault();
    setPicking(false);
  }, true);
  document.getElementById('preview-remove').addEventListener('click', () => {
    removeReference();
    prompt.focus();
  });

  // Native child views sit above HTML, including the settings dialog and menu.
  function layout() {
    if (panel.hidden) return;
    const covered = document.querySelector(
      '.siu-overlay[data-open="true"], #menu-panel[data-open="true"], #connect-screen:not([hidden])'
    );
    if (covered && !picking.hidden) setPicking(false);
    const { x, y, width, height } = viewport.getBoundingClientRect();
    desktop.localPreview({ action: 'layout', bounds: covered ? null : { x, y, width, height } });
  }
  new ResizeObserver(layout).observe(viewport);
  const overlays = new MutationObserver(layout);
  for (const node of document.querySelectorAll('.siu-overlay, #menu-panel, #connect-screen')) {
    overlays.observe(node, { attributeFilter: ['data-open', 'hidden'] });
  }

  function showState({ status, url, element }) {
    if (status === 'picked' && picking.hidden) return;
    if (!picking.hidden) setPicking(false);
    if (status === 'picked') {
      if (!element) return;
      const label = element.label ? `${element.tag} ${JSON.stringify(element.label)}` : element.tag;
      const detail = [element.source, element.path, element.selector].filter(Boolean).join(' · ');
      document.getElementById('preview-reference-label').textContent = label;
      document.getElementById('preview-reference-detail').textContent = detail;
      reference.title = `${label}\n${detail}`;
      reference.hidden = false;
      prompt.focus();
      return;
    }
    pick.hidden = reload.hidden = status !== 'ready';
    share.hidden = pick.hidden || !desktop.browserAction;
    if (status === 'ready') {
      address.value = url;
      hint.hidden = true;
    } else {
      setSharing(false);
      hint.hidden = false;
      if (status === 'idle' && source.value === 'remote') status = 'remoteIdle';
      hint.dataset.i18n = `preview.${status}`;
      hint.textContent = t(hint.dataset.i18n);
    }
  }
  desktop.onLocalPreview(showState);
  toggle.hidden = false;
  toggle.addEventListener('click', () => {
    panel.hidden = !panel.hidden;
    toggle.setAttribute('aria-expanded', String(!panel.hidden));
    toggle.classList.toggle('siu-btn--accent', !panel.hidden);
    if (panel.hidden) {
      setSharing(false);
      if (!picking.hidden) setPicking(false);
      desktop.localPreview({ action: 'close' });
      toggle.focus();
    } else {
      showState({ status: 'idle' });
      address.focus();
      address.select();
    }
  });
  document.getElementById('preview-close').addEventListener('click', () => toggle.click());
  reload.addEventListener('click', () => desktop.localPreview({ action: 'reload' }));
  document.getElementById('preview-form').addEventListener('submit', (event) => {
    event.preventDefault();
    layout();
    setSharing(false);
    desktop.localPreview({ action: 'open', url: address.value, remote: source.value === 'remote' });
  });
}

if (window.superiuDesktop?.localPreview) setupPreview(window.superiuDesktop);
