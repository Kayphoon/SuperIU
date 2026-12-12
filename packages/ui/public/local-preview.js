import { t } from './i18n.js';

function setupPreview(desktop) {
  const toggle = document.getElementById('btn-preview');
  const panel = document.getElementById('local-preview');
  const address = document.getElementById('preview-address');
  const viewport = document.getElementById('preview-viewport');
  const hint = document.getElementById('preview-hint');
  const reload = document.getElementById('preview-reload');

  // Native child views sit above HTML, including the settings dialog and menu.
  function layout() {
    if (panel.hidden) return;
    const covered = document.querySelector(
      '.siu-overlay[data-open="true"], #menu-panel[data-open="true"], #connect-screen:not([hidden])'
    );
    const { x, y, width, height } = viewport.getBoundingClientRect();
    desktop.localPreview({ action: 'layout', bounds: covered ? null : { x, y, width, height } });
  }
  new ResizeObserver(layout).observe(viewport);
  const overlays = new MutationObserver(layout);
  for (const node of document.querySelectorAll('.siu-overlay, #menu-panel, #connect-screen')) {
    overlays.observe(node, { attributeFilter: ['data-open', 'hidden'] });
  }

  function showState({ status, url }) {
    reload.hidden = status !== 'ready';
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
