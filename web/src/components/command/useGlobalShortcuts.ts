import { useEffect, useRef } from 'react';

export interface GlobalShortcutHandlers {
  onCommandPalette?: () => void;
  onToggleSidebar?: () => void;
  onToggleRightPanel?: () => void;
  onShowShortcuts?: () => void;
  onEscape?: () => void;
}

function isEditableTarget(target: EventTarget | null): boolean {
  if (!(target instanceof HTMLElement)) return false;
  const tag = target.tagName.toLowerCase();
  if (tag === 'input' || tag === 'textarea' || tag === 'select') return true;
  return target.isContentEditable;
}

/**
 * Registers the WebUI global keyboard shortcuts:
 *  - Cmd/Ctrl+K  -> command palette
 *  - Cmd/Ctrl+J  -> toggle right panel
 *  - Cmd/Ctrl+B  -> toggle sidebar
 *  - ?           -> shortcuts help (when not typing in an editable element)
 *  - Escape      -> close active overlay
 */
export function useGlobalShortcuts(handlers: GlobalShortcutHandlers): void {
  const handlersRef = useRef(handlers);
  handlersRef.current = handlers;

  useEffect(() => {
    const handleKeyDown = (event: KeyboardEvent) => {
      if (event.isComposing || event.repeat) return;

      const key = event.key.toLowerCase();
      const modifier = event.metaKey || event.ctrlKey;

      if (modifier && !event.altKey && key === 'k') {
        event.preventDefault();
        handlersRef.current.onCommandPalette?.();
        return;
      }

      if (modifier && !event.altKey && key === 'j') {
        event.preventDefault();
        handlersRef.current.onToggleRightPanel?.();
        return;
      }

      if (modifier && !event.altKey && key === 'b') {
        event.preventDefault();
        handlersRef.current.onToggleSidebar?.();
        return;
      }

      if (!modifier && !event.altKey && event.key === '?' && !isEditableTarget(event.target)) {
        event.preventDefault();
        handlersRef.current.onShowShortcuts?.();
        return;
      }

      if (event.key === 'Escape') {
        handlersRef.current.onEscape?.();
      }
    };

    window.addEventListener('keydown', handleKeyDown);
    return () => window.removeEventListener('keydown', handleKeyDown);
  }, []);
}

export default useGlobalShortcuts;
