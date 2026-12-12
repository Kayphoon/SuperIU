import { t } from './i18n.js';

const reference = document.getElementById('preview-reference');

export function clearPreviewReference() {
  reference.hidden = true;
  reference.removeAttribute('title');
  document.getElementById('preview-reference-label').textContent = '';
  document.getElementById('preview-reference-detail').textContent = '';
}

export function takePreviewReference() {
  if (reference.hidden) return '';
  const context = `\n\n${t('preview.context')}\n${reference.title}`;
  clearPreviewReference();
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

  function setPicking(enabled) {
    picking.hidden = !enabled;
    pick.setAttribute('aria-pressed', String(enabled));
    address.hidden = enabled;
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
    clearPreviewReference();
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
    if (status === 'ready') {
      address.value = url;
      hint.hidden = true;
    } else {
      hint.hidden = false;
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
    desktop.localPreview({ action: 'open', url: address.value });
  });
}

if (window.superiuDesktop?.localPreview) setupPreview(window.superiuDesktop);
