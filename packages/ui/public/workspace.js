import { getLanguage, onChange, t } from './i18n.js';
import { getComparison } from './local-preview.js';
import { mountAgents } from './agents.js';
import { mountReview } from './review.js';

export function mountWorkspace({ postJson, toast, closeMobileSidebar, autosize }) {
  const byId = id => document.getElementById(id);
  const preview = byId('btn-preview');
  const progress = byId('workspace-progress');
  const buttons = document.querySelectorAll('#workspace-nav button');
  const approvals = new Map();
  let view = 'chat';
  let feature = null;
  let error = '';
  let busy = false;
  let loading = false;
  let timer;
  let request = 0;

  const command = command => postJson('/api/features', { command, language: getLanguage() });
  const actions = {
    go, refresh, canPreview: !preview.hidden,
    run: action => refresh(action),
    async diff(expected) {
      const result = await command(`/feature diff ${expected.id}`);
      if (result.id !== expected.id || result.head !== expected.head || result.card !== expected.card) {
        throw new Error(t('views.expired'));
      }
      return result.text;
    }
  };
  const agents = mountAgents(byId('agents-view'), actions);
  const review = mountReview(byId('review-view'), actions);

  function render() {
    const state = {
      feature, busy, loading, error, english: getLanguage() === 'en',
      approvals: [...approvals.values()], comparison: getComparison()
    };
    agents({ ...state, active: view === 'agents' });
    review({ ...state, active: view === 'review' });
    byId('agents-notice').hidden = !approvals.size && feature?.status !== 'stuck';
    byId('review-notice').hidden = !feature?.card;
    progress.hidden = !feature || ['cancelled', 'merged'].includes(feature.status);
    if (!progress.hidden) {
      const done = feature.stages.reduce((n, s) => n + s.done.length, 0);
      const total = feature.stages.reduce((n, s) => n + s.todos.length, 0);
      const label = feature.card ? t('views.review') : t('views.agents');
      progress.textContent = `${label}  ·  ${feature.label} ${total ? `${done}/${total}` : ''}  ·  ${feature.requests[0].goal}`;
    }
  }

  async function refresh(action) {
    if (busy || (!action && loading)) return false;
    clearTimeout(timer);
    const current = ++request;
    busy = Boolean(action);
    loading = !action && !feature;
    if (busy || loading) render();
    try {
      const result = await command(action || '/feature');
      if (current !== request) return false;
      feature = result.id ? result : null;
      error = '';
      return true;
    } catch (err) {
      if (current !== request) return false;
      feature = null;
      error = err.message.includes('SUPERIU_FEATURE_CHECK') ? t('views.disabled') : err.message;
      if (action) toast(error, 'error');
      return false;
    } finally {
      if (current === request) {
        busy = loading = false;
        render();
        // Another client can revise a ready candidate or start a new task.
        const running = ['planning', 'running', 'verifying', 'landing'].includes(feature?.status);
        if (action && error || running || (!error && (view === 'agents' || view === 'review' || feature?.card))) {
          timer = setTimeout(refresh, action && error ? 0 : running ? 1500 : 5000);
        }
      }
    }
  }

  function go(next) {
    if (next === view || (next === 'preview' && preview.hidden)) return;
    closeMobileSidebar();
    if ((next === 'preview') !== (preview.getAttribute('aria-expanded') === 'true')) preview.click();
    view = document.body.dataset.view = next;
    for (const button of buttons) {
      if (button.dataset.view === view) button.setAttribute('aria-current', 'page');
      else button.removeAttribute('aria-current');
    }
    byId('agents-view').hidden = view !== 'agents';
    byId('review-view').hidden = view !== 'review';
    const targetPane =
      view === 'agents' ? byId('agents-view')
        : view === 'review' ? byId('review-view')
          : document.querySelector('.siu-main');
    if (targetPane) {
      targetPane.classList.remove('siu-view-fade');
      void targetPane.offsetWidth;
      targetPane.classList.add('siu-view-fade');
    }
    render();
    if (view === 'agents' || view === 'review') void refresh();
    else autosize();
  }

  for (const button of buttons) {
    if (button !== preview) button.onclick = () => go(button.dataset.view);
  }
  // Native preview also has its own close button and Escape handling.
  new MutationObserver(() => {
    if (preview.getAttribute('aria-expanded') === 'true') go('preview');
    else if (view === 'preview') go('chat');
  }).observe(preview, { attributeFilter: ['aria-expanded'] });
  progress.onclick = () => go(feature?.card ? 'review' : 'agents');
  window.addEventListener('preview-comparison', render);
  onChange(() => {
    render();
    if (feature || view === 'agents' || view === 'review') void refresh();
  });
  return {
    go, refresh,
    addApproval(card, { name, reason }) {
      approvals.set(card, { name, reason, open() {
        go('chat');
        const details = card.closest('details');
        if (details) details.open = true;
        card.scrollIntoView({ block: 'center' });
      } });
      render();
    },
    removeApproval(card) {
      approvals.delete(card);
      render();
    }
  };
}
