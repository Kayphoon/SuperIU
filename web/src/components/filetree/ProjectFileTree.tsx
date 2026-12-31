import React, {
  useCallback,
  useEffect,
  useMemo,
  useRef,
  useState,
} from 'react';
import type { ApiBridge } from '../../api/types';
import {
  buildTree,
  filterTree,
  formatBytes,
  normalizePath,
  type FileEntry,
  type TreeNode,
} from './treeUtils';
// @ts-ignore -- CSS is handled by the bundler (esbuild/Vite) and linked in preview HTML.
import './filetree.css';

export type { FileEntry } from './treeUtils';

export interface ProjectFileTreeProps {
  projectId: string;
  bridge?: ApiBridge;
  loadFiles?: (projectId: string, subPath?: string) => Promise<FileEntry[]>;
  onClose?: () => void;
  onPreviewFile?: (path: string) => void;
  compact?: boolean;
  open?: boolean;
}

const FALLBACK_ROOT_FILES = [
  'README.md',
  'AGENTS.md',
  'package.json',
  'go.mod',
  'CHANGELOG.md',
  'Makefile',
  '.gitignore',
];

const FALLBACK_NOTICE = '服务端未提供目录列表接口，显示已添加文件';

type NoticeTone = 'info' | 'error';

interface Notice {
  text: string;
  tone: NoticeTone;
}

interface AddResult {
  ok: number;
  failed: number;
  message: string;
}

interface FlatRow {
  node: TreeNode;
  depth: number;
}

function parseServerEntry(raw: unknown, parentPath = ''): FileEntry | null {
  if (typeof raw === 'string') {
    const path = normalizePath(raw);
    if (!path) return null;
    return {
      path,
      name: path.split('/').pop() || path,
      type: 'file',
    };
  }
  if (!raw || typeof raw !== 'object') return null;
  const item = raw as Record<string, unknown>;
  const rawPath = typeof item.path === 'string' ? item.path : '';
  const rawName = typeof item.name === 'string' ? item.name : '';
  let path = normalizePath(rawPath || rawName);
  if (!path) return null;
  if (parentPath && path !== parentPath && !path.startsWith(`${parentPath}/`)) {
    path = normalizePath(`${parentPath}/${path}`);
  }
  const name = rawName || path.split('/').pop() || path;
  const rawType = item.type;
  let type: 'dir' | 'file';
  if (rawType === 'dir' || rawType === 'directory' || rawType === 'folder') {
    type = 'dir';
  } else if (rawType === 'file') {
    type = 'file';
  } else if (Array.isArray(item.children)) {
    type = 'dir';
  } else {
    type = 'file';
  }
  const entry: FileEntry = { path, name, type };
  if (typeof item.size === 'number' && Number.isFinite(item.size)) {
    entry.size = item.size;
  }
  if (Array.isArray(item.children)) {
    entry.children = item.children
      .map((child) => parseServerEntry(child, path))
      .filter((child): child is FileEntry => child !== null);
  }
  return entry;
}

function parseApiEntries(data: unknown): FileEntry[] | null {
  if (!data || typeof data !== 'object') return null;
  const obj = data as Record<string, unknown>;
  let rawList: unknown[] | null = null;
  if (Array.isArray(obj.tree) && obj.tree.length > 0) {
    rawList = obj.tree;
  } else if (Array.isArray(obj.files)) {
    rawList = obj.files;
  } else if (Array.isArray(obj.tree)) {
    rawList = obj.tree;
  }
  if (!rawList) return null;
  return rawList
    .map((item) => parseServerEntry(item))
    .filter((entry): entry is FileEntry => entry !== null);
}

function prefixEntryTree(entry: FileEntry, base: string): FileEntry {
  const oldPath = normalizePath(entry.path || entry.name);
  if (!oldPath) return entry;
  if (oldPath === base || oldPath.startsWith(`${base}/`)) return entry;
  const newPath = normalizePath(`${base}/${oldPath}`);

  const rebase = (node: FileEntry, oldPrefix: string, newPrefix: string): FileEntry => {
    const currentPath = normalizePath(node.path || node.name);
    let nextPath = currentPath;
    if (oldPrefix && (currentPath === oldPrefix || currentPath.startsWith(`${oldPrefix}/`))) {
      nextPath =
        currentPath === oldPrefix
          ? newPrefix
          : normalizePath(`${newPrefix}/${currentPath.slice(oldPrefix.length + 1)}`);
    } else if (currentPath !== newPrefix && !currentPath.startsWith(`${newPrefix}/`)) {
      nextPath = normalizePath(`${newPrefix}/${currentPath}`);
    }
    const next: FileEntry = {
      ...node,
      path: nextPath,
      name: node.name || nextPath.split('/').pop() || nextPath,
    };
    if (node.children) {
      next.children = node.children.map((child) => rebase(child, oldPrefix, newPrefix));
    }
    return next;
  };

  const next: FileEntry = {
    ...entry,
    path: newPath,
    name: entry.name || newPath.split('/').pop() || newPath,
  };
  if (entry.children) {
    next.children = entry.children.map((child) => rebase(child, oldPath, newPath));
  }
  return next;
}

function applySubPath(entries: FileEntry[], subPath: string): FileEntry[] {
  const base = normalizePath(subPath);
  if (!base) return entries;
  const prefix = `${base}/`;
  const hasUnderBase = entries.some((entry) => {
    const path = normalizePath(entry.path || entry.name);
    return path === base || path.startsWith(prefix);
  });
  if (hasUnderBase) {
    return entries.filter((entry) => {
      const path = normalizePath(entry.path || entry.name);
      return path === base || path.startsWith(prefix);
    });
  }
  return entries.map((entry) => prefixEntryTree(entry, base));
}

async function fallbackEntries(projectId: string, bridge?: ApiBridge): Promise<FileEntry[]> {
  const paths: string[] = [];
  const seen = new Set<string>();
  const addPath = (rawPath: string) => {
    const path = normalizePath(rawPath);
    if (!path || seen.has(path)) return;
    seen.add(path);
    paths.push(path);
  };

  if (bridge) {
    try {
      const context = await bridge.getContext({ projectId });
      for (const file of context.files ?? []) addPath(file.path);
    } catch {
      // Fall through to common root suggestions below.
    }
  }
  for (const suggestion of FALLBACK_ROOT_FILES) addPath(suggestion);

  return paths.map((path) => ({
    path,
    name: path.split('/').pop() || path,
    type: 'file',
  }));
}

interface ResolvedFiles {
  entries: FileEntry[];
  source: 'api' | 'fallback';
  notice?: string;
}

async function resolveProjectFiles(
  projectId: string,
  subPath: string,
  bridge?: ApiBridge,
): Promise<ResolvedFiles> {
  const base = normalizePath(subPath);
  try {
    if (typeof fetch !== 'function') throw new Error('fetch unavailable');
    const response = await fetch('/api/listProjectFiles', {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({
        projectId,
        path: base,
        subPath: base,
      }),
    });
    if (!response.ok) throw new Error(`HTTP ${response.status}`);
    const data: unknown = await response.json();
    const entries = parseApiEntries(data);
    if (!entries) throw new Error('unsupported response shape');
    return { entries: applySubPath(entries, base), source: 'api' };
  } catch {
    const entries = await fallbackEntries(projectId, bridge);
    return {
      entries: applySubPath(entries, base),
      source: 'fallback',
      notice: FALLBACK_NOTICE,
    };
  }
}

/**
 * Load project files with the built-in three-layer adapter:
 * caller-supplied loader (handled by component) > POST /api/listProjectFiles >
 * bridge.getContext files + common root suggestions.
 */
export async function loadFiles(
  projectId: string,
  subPath = '',
  bridge?: ApiBridge,
): Promise<FileEntry[]> {
  const result = await resolveProjectFiles(projectId, subPath, bridge);
  return result.entries;
}

function findNodeByPath(nodes: TreeNode[], path: string): TreeNode | null {
  for (const node of nodes) {
    if (node.path === path) return node;
    if (
      node.type === 'dir' &&
      node.children &&
      node.children.length > 0 &&
      path.startsWith(`${node.path}/`)
    ) {
      const found = findNodeByPath(node.children, path);
      if (found) return found;
    }
  }
  return null;
}

function updateNodeChildren(
  nodes: TreeNode[],
  path: string,
  children: TreeNode[],
): TreeNode[] {
  return nodes.map((node) => {
    if (node.path === path) return { ...node, children };
    if (
      node.type === 'dir' &&
      node.children &&
      node.children.length > 0 &&
      path.startsWith(`${node.path}/`)
    ) {
      return { ...node, children: updateNodeChildren(node.children, path, children) };
    }
    return node;
  });
}

function markLoadedDirs(nodes: TreeNode[], loaded: Set<string>): void {
  for (const node of nodes) {
    if (node.type !== 'dir') continue;
    if (node.children && node.children.length > 0) {
      loaded.add(node.path);
      markLoadedDirs(node.children, loaded);
    }
  }
}

function flattenVisible(
  nodes: TreeNode[],
  expanded: Set<string>,
  forceExpand: boolean,
  depth = 0,
  out: FlatRow[] = [],
): FlatRow[] {
  for (const node of nodes) {
    out.push({ node, depth });
    if (node.type === 'dir' && (forceExpand || expanded.has(node.path))) {
      if (node.children && node.children.length > 0) {
        flattenVisible(node.children, expanded, forceExpand, depth + 1, out);
      }
    }
  }
  return out;
}

function collectSelectableFilePaths(node: TreeNode, addedPaths: Set<string>): string[] {
  const result: string[] = [];
  const visit = (current: TreeNode) => {
    if (current.type === 'file') {
      if (!addedPaths.has(current.path)) result.push(current.path);
      return;
    }
    for (const child of current.children ?? []) visit(child);
  };
  visit(node);
  return result;
}

function getExtension(name: string): string {
  const base = name.split('/').pop() || name;
  const dot = base.lastIndexOf('.');
  if (dot <= 0 || dot === base.length - 1) return '';
  return base.slice(dot + 1).toLowerCase();
}

const FILE_TYPE_META: Record<string, { label: string; tone: string }> = {
  ts: { label: 'TS', tone: 'ts' },
  tsx: { label: 'TSX', tone: 'ts' },
  js: { label: 'JS', tone: 'js' },
  jsx: { label: 'JSX', tone: 'js' },
  mjs: { label: 'JS', tone: 'js' },
  cjs: { label: 'JS', tone: 'js' },
  go: { label: 'GO', tone: 'go' },
  json: { label: 'JSON', tone: 'json' },
  md: { label: 'MD', tone: 'md' },
  mdx: { label: 'MD', tone: 'md' },
  png: { label: 'IMG', tone: 'img' },
  jpg: { label: 'IMG', tone: 'img' },
  jpeg: { label: 'IMG', tone: 'img' },
  gif: { label: 'IMG', tone: 'img' },
  webp: { label: 'IMG', tone: 'img' },
  svg: { label: 'SVG', tone: 'img' },
  css: { label: 'CSS', tone: 'css' },
  scss: { label: 'CSS', tone: 'css' },
  less: { label: 'CSS', tone: 'css' },
  html: { label: 'HTML', tone: 'html' },
  yml: { label: 'YML', tone: 'yaml' },
  yaml: { label: 'YML', tone: 'yaml' },
  sh: { label: 'SH', tone: 'shell' },
  bash: { label: 'SH', tone: 'shell' },
  py: { label: 'PY', tone: 'py' },
  rs: { label: 'RS', tone: 'rs' },
  toml: { label: 'TOML', tone: 'toml' },
  xml: { label: 'XML', tone: 'xml' },
  txt: { label: 'TXT', tone: 'txt' },
  sql: { label: 'SQL', tone: 'sql' },
};

function ChevronIcon() {
  return (
    <svg
      width="12"
      height="12"
      viewBox="0 0 24 24"
      fill="none"
      stroke="currentColor"
      strokeWidth="2.2"
      strokeLinecap="round"
      strokeLinejoin="round"
      aria-hidden="true"
    >
      <path d="M9 6l6 6-6 6" />
    </svg>
  );
}

function FolderIcon({ open }: { open?: boolean }) {
  return (
    <svg
      width="15"
      height="15"
      viewBox="0 0 24 24"
      fill="none"
      stroke="currentColor"
      strokeWidth="1.8"
      strokeLinecap="round"
      strokeLinejoin="round"
      aria-hidden="true"
    >
      {open ? (
        <path d="M3.5 7.5A2 2 0 0 1 5.5 5.5h4l2 2h6a2 2 0 0 1 2 2v1H5.2a1.5 1.5 0 0 0-1.44 1.08L3.5 17.5V7.5zM4.7 14.5h15.1l-1.7 4.2a1.5 1.5 0 0 1-1.38.93H4.2a1 1 0 0 1-.94-1.34l1.44-3.79z" />
      ) : (
        <path d="M3.5 7.5A2 2 0 0 1 5.5 5.5h4l2 2h7a2 2 0 0 1 2 2v7.5a2 2 0 0 1-2 2h-13a2 2 0 0 1-2-2v-9.5z" />
      )}
    </svg>
  );
}

function EyeIcon() {
  return (
    <svg
      width="14"
      height="14"
      viewBox="0 0 24 24"
      fill="none"
      stroke="currentColor"
      strokeWidth="1.8"
      strokeLinecap="round"
      strokeLinejoin="round"
      aria-hidden="true"
    >
      <path d="M2.5 12s3.5-6 9.5-6 9.5 6 9.5 6-3.5 6-9.5 6-9.5-6-9.5-6z" />
      <circle cx="12" cy="12" r="2.5" />
    </svg>
  );
}

function SearchIcon() {
  return (
    <svg
      width="14"
      height="14"
      viewBox="0 0 24 24"
      fill="none"
      stroke="currentColor"
      strokeWidth="1.9"
      strokeLinecap="round"
      strokeLinejoin="round"
      aria-hidden="true"
    >
      <circle cx="11" cy="11" r="6.5" />
      <path d="M16 16l4.5 4.5" />
    </svg>
  );
}

function CloseIcon() {
  return (
    <svg
      width="15"
      height="15"
      viewBox="0 0 24 24"
      fill="none"
      stroke="currentColor"
      strokeWidth="1.9"
      strokeLinecap="round"
      strokeLinejoin="round"
      aria-hidden="true"
    >
      <path d="M6 6l12 12M18 6L6 18" />
    </svg>
  );
}

function RefreshIcon() {
  return (
    <svg
      width="14"
      height="14"
      viewBox="0 0 24 24"
      fill="none"
      stroke="currentColor"
      strokeWidth="1.8"
      strokeLinecap="round"
      strokeLinejoin="round"
      aria-hidden="true"
    >
      <path d="M20 11a8 8 0 1 0-2.3 5.7" />
      <path d="M20 4v7h-7" />
    </svg>
  );
}

function InfoIcon() {
  return (
    <svg
      width="14"
      height="14"
      viewBox="0 0 24 24"
      fill="none"
      stroke="currentColor"
      strokeWidth="1.8"
      strokeLinecap="round"
      strokeLinejoin="round"
      aria-hidden="true"
    >
      <circle cx="12" cy="12" r="9" />
      <path d="M12 10.5v5" />
      <circle cx="12" cy="7.5" r="0.7" fill="currentColor" stroke="none" />
    </svg>
  );
}

function Spinner({ size = 14 }: { size?: number }) {
  return (
    <span
      className="siu-filetree-spinner"
      style={{ width: size, height: size }}
      aria-hidden="true"
    />
  );
}

function FileTypeBadge({
  name,
  type,
  expanded,
}: {
  name: string;
  type: 'dir' | 'file';
  expanded?: boolean;
}) {
  if (type === 'dir') {
    return (
      <span
        className={`siu-filetree-folder-icon${expanded ? ' is-open' : ''}`}
        aria-hidden="true"
      >
        <FolderIcon open={expanded} />
      </span>
    );
  }
  const ext = getExtension(name);
  const meta = ext ? FILE_TYPE_META[ext] : undefined;
  const label = meta?.label ?? (ext ? ext.slice(0, 3).toUpperCase() : 'FILE');
  const tone = meta?.tone ?? 'default';
  return (
    <span className={`siu-filetree-file-badge is-${tone}`} aria-hidden="true">
      {label}
    </span>
  );
}

export function ProjectFileTree({
  projectId,
  bridge,
  loadFiles: customLoadFiles,
  onClose,
  onPreviewFile,
  compact = false,
  open,
}: ProjectFileTreeProps) {
  const isVisible = compact || open !== false;

  const bridgeRef = useRef<ApiBridge | undefined>(bridge);
  bridgeRef.current = bridge;
  const customLoaderRef = useRef<ProjectFileTreeProps['loadFiles']>(customLoadFiles);
  customLoaderRef.current = customLoadFiles;

  const panelRef = useRef<HTMLDivElement>(null);
  const cacheRef = useRef<Map<string, FileEntry[]>>(new Map());
  const loadedDirsRef = useRef<Set<string>>(new Set());

  const [nodes, setNodes] = useState<TreeNode[]>([]);
  const [loading, setLoading] = useState(false);
  const [loadError, setLoadError] = useState<string | null>(null);
  const [notice, setNotice] = useState<Notice | null>(null);
  const [expanded, setExpanded] = useState<Set<string>>(() => new Set());
  const [loadingDirs, setLoadingDirs] = useState<Set<string>>(() => new Set());
  const [selected, setSelected] = useState<Set<string>>(() => new Set());
  const [addedPaths, setAddedPaths] = useState<Set<string>>(() => new Set());
  const [focusedPath, setFocusedPath] = useState<string | null>(null);
  const [query, setQuery] = useState('');
  const [previewPath, setPreviewPath] = useState<string | null>(null);
  const [addingMode, setAddingMode] = useState<'add' | 'pin' | null>(null);
  const [addResult, setAddResult] = useState<AddResult | null>(null);
  const [reloadToken, setReloadToken] = useState(0);

  const fetchEntries = useCallback(
    async (subPath: string): Promise<FileEntry[]> => {
      const cacheKey = normalizePath(subPath);
      const cached = cacheRef.current.get(cacheKey);
      if (cached) return cached;

      const custom = customLoaderRef.current;
      let entries: FileEntry[];
      if (custom) {
        const loaded = await custom(projectId, cacheKey || undefined);
        entries = Array.isArray(loaded) ? loaded : [];
      } else {
        const result = await resolveProjectFiles(projectId, cacheKey, bridgeRef.current);
        if (result.notice) {
          setNotice({ text: result.notice, tone: 'info' });
        }
        entries = result.entries;
      }
      cacheRef.current.set(cacheKey, entries);
      return entries;
    },
    [projectId],
  );

  const refreshAdded = useCallback(async () => {
    const api = bridgeRef.current;
    if (!api) {
      setAddedPaths(new Set());
      return;
    }
    try {
      const context = await api.getContext({ projectId });
      const next = new Set<string>();
      for (const file of context.files ?? []) {
        const path = normalizePath(file.path);
        if (path) next.add(path);
      }
      setAddedPaths(next);
    } catch {
      // Keep current added state if Context refresh fails.
    }
  }, [projectId]);

  useEffect(() => {
    if (!isVisible) return;
    let cancelled = false;
    cacheRef.current.clear();
    loadedDirsRef.current.clear();
    setLoading(true);
    setLoadError(null);
    setNotice(null);
    setNodes([]);
    setExpanded(new Set());
    setLoadingDirs(new Set());
    setSelected(new Set());
    setAddedPaths(new Set());
    setFocusedPath(null);
    setPreviewPath(null);
    setAddingMode(null);
    setAddResult(null);

    void refreshAdded();
    (async () => {
      try {
        const entries = await fetchEntries('');
        if (cancelled) return;
        const tree = buildTree(entries);
        loadedDirsRef.current.add('');
        markLoadedDirs(tree, loadedDirsRef.current);
        setNodes(tree);
      } catch (err: unknown) {
        if (cancelled) return;
        setLoadError(err instanceof Error ? err.message : String(err));
      } finally {
        if (!cancelled) setLoading(false);
      }
    })();

    return () => {
      cancelled = true;
    };
  }, [isVisible, projectId, reloadToken, fetchEntries, refreshAdded]);

  useEffect(() => {
    if (isVisible && !compact) {
      panelRef.current?.focus({ preventScroll: true });
    }
  }, [isVisible, compact]);

  const filtering = query.trim().length > 0;
  const filteredNodes = useMemo(() => filterTree(nodes, query), [nodes, query]);
  const visibleRows = useMemo(
    () => flattenVisible(filteredNodes, expanded, filtering),
    [filteredNodes, expanded, filtering],
  );

  useEffect(() => {
    if (focusedPath && !visibleRows.some((row) => row.node.path === focusedPath)) {
      setFocusedPath(null);
    }
  }, [visibleRows, focusedPath]);

  useEffect(() => {
    if (!focusedPath || !panelRef.current) return;
    const elements = Array.from(
      panelRef.current.querySelectorAll<HTMLElement>('[data-filetree-path]'),
    );
    const current = elements.find((el) => el.dataset.filetreePath === focusedPath);
    current?.scrollIntoView({ block: 'nearest' });
  }, [focusedPath, visibleRows.length]);

  const toggleDir = useCallback(
    async (node: TreeNode) => {
      if (node.type !== 'dir') return;
      const path = node.path;
      if (expanded.has(path)) {
        setExpanded((prev) => {
          const next = new Set(prev);
          next.delete(path);
          return next;
        });
        return;
      }

      if (!loadedDirsRef.current.has(path)) {
        if (node.children && node.children.length > 0) {
          loadedDirsRef.current.add(path);
        } else {
          setLoadingDirs((prev) => {
            const next = new Set(prev);
            next.add(path);
            return next;
          });
          try {
            const rawEntries = await fetchEntries(path);
            const entries = applySubPath(rawEntries, path);
            const subtree = buildTree(entries);
            const dirNode = findNodeByPath(subtree, path);
            const children = dirNode?.children ?? [];
            markLoadedDirs(children, loadedDirsRef.current);
            loadedDirsRef.current.add(path);
            setNodes((prev) => updateNodeChildren(prev, path, children));
          } catch (err: unknown) {
            setNotice({
              text: `加载目录失败：${err instanceof Error ? err.message : String(err)}`,
              tone: 'error',
            });
            return;
          } finally {
            setLoadingDirs((prev) => {
              const next = new Set(prev);
              next.delete(path);
              return next;
            });
          }
        }
      }

      setExpanded((prev) => {
        const next = new Set(prev);
        next.add(path);
        return next;
      });
    },
    [expanded, fetchEntries],
  );

  const toggleFileSelection = useCallback(
    (path: string) => {
      if (addedPaths.has(path)) return;
      setSelected((prev) => {
        const next = new Set(prev);
        if (next.has(path)) next.delete(path);
        else next.add(path);
        return next;
      });
    },
    [addedPaths],
  );

  const toggleDirSelection = useCallback(
    (node: TreeNode) => {
      const paths = collectSelectableFilePaths(node, addedPaths);
      if (paths.length === 0) return;
      setSelected((prev) => {
        const next = new Set(prev);
        const allSelected = paths.every((path) => next.has(path));
        if (allSelected) {
          for (const path of paths) next.delete(path);
        } else {
          for (const path of paths) next.add(path);
        }
        return next;
      });
    },
    [addedPaths],
  );

  const handlePreview = useCallback(
    (path: string) => {
      if (onPreviewFile) {
        onPreviewFile(path);
        return;
      }
      setPreviewPath((prev) => (prev === path ? null : path));
    },
    [onPreviewFile],
  );

  const handleAddPaths = useCallback(
    async (rawPaths: string[], pin: boolean) => {
      const paths = Array.from(new Set(rawPaths.filter(Boolean)));
      if (paths.length === 0 || addingMode !== null) return;
      const api = bridgeRef.current;
      if (!api) {
        setNotice({ text: '未找到 ApiBridge，无法添加到 Context。', tone: 'error' });
        return;
      }
      setAddingMode(pin ? 'pin' : 'add');
      setAddResult(null);

      const succeeded: string[] = [];
      let failed = 0;
      let lastError = '';
      for (const path of paths) {
        try {
          const addResponse = await api.addContextFile({ projectId, path });
          if (addResponse && addResponse.ok === false) {
            throw new Error('addContextFile 返回失败');
          }
          if (pin) {
            const pinResponse = await api.setPinnedFile({ projectId, path, pinned: true });
            if (pinResponse && pinResponse.ok === false) {
              throw new Error('setPinnedFile 返回失败');
            }
          }
          succeeded.push(path);
        } catch (err: unknown) {
          failed += 1;
          lastError = err instanceof Error ? err.message : String(err);
        }
      }

      let refreshed: Set<string> | null = null;
      try {
        const context = await api.getContext({ projectId });
        refreshed = new Set(
          (context.files ?? [])
            .map((file) => normalizePath(file.path))
            .filter((path) => Boolean(path)),
        );
      } catch {
        refreshed = null;
      }
      setAddedPaths((prev) => {
        const next = new Set(refreshed ?? prev);
        for (const path of succeeded) next.add(normalizePath(path));
        return next;
      });
      setSelected((prev) => {
        const next = new Set(prev);
        for (const path of paths) next.delete(path);
        return next;
      });
      setAddingMode(null);

      const ok = succeeded.length;
      if (failed === 0) {
        setAddResult({
          ok,
          failed: 0,
          message: pin ? `已添加并置顶 ${ok} 个文件` : `已添加 ${ok} 个文件到 Context`,
        });
      } else if (ok === 0) {
        setAddResult({
          ok: 0,
          failed,
          message: `添加失败 ${failed} 个${lastError ? `：${lastError}` : ''}`,
        });
      } else {
        setAddResult({
          ok,
          failed,
          message: `已添加 ${ok} 个，失败 ${failed} 个${lastError ? `：${lastError}` : ''}`,
        });
      }
    },
    [addingMode, projectId],
  );

  useEffect(() => {
    if (!isVisible) return;
    const onKeyDown = (event: KeyboardEvent) => {
      if (event.key === 'Escape') {
        if (!compact) {
          event.preventDefault();
          onClose?.();
        }
        return;
      }
      const target = event.target as HTMLElement | null;
      if (
        target &&
        (target.tagName === 'INPUT' ||
          target.tagName === 'TEXTAREA' ||
          target.isContentEditable)
      ) {
        return;
      }
      if (visibleRows.length === 0) return;
      const currentIndex = focusedPath
        ? visibleRows.findIndex((row) => row.node.path === focusedPath)
        : -1;
      const currentRow = currentIndex >= 0 ? visibleRows[currentIndex] : null;

      if (event.key === 'ArrowDown') {
        event.preventDefault();
        const nextIndex =
          currentIndex < 0 ? 0 : Math.min(visibleRows.length - 1, currentIndex + 1);
        setFocusedPath(visibleRows[nextIndex].node.path);
        return;
      }
      if (event.key === 'ArrowUp') {
        event.preventDefault();
        const nextIndex = currentIndex < 0 ? 0 : Math.max(0, currentIndex - 1);
        setFocusedPath(visibleRows[nextIndex].node.path);
        return;
      }
      if (event.key === 'ArrowRight') {
        if (currentRow && currentRow.node.type === 'dir' && !filtering) {
          event.preventDefault();
          if (!expanded.has(currentRow.node.path)) {
            void toggleDir(currentRow.node);
          }
        }
        return;
      }
      if (event.key === 'ArrowLeft') {
        if (currentRow && currentRow.node.type === 'dir' && !filtering && expanded.has(currentRow.node.path)) {
          event.preventDefault();
          setExpanded((prev) => {
            const next = new Set(prev);
            next.delete(currentRow.node.path);
            return next;
          });
        } else if (currentRow && currentRow.depth > 0) {
          event.preventDefault();
          const parentPath = currentRow.node.path.split('/').slice(0, -1).join('/');
          if (parentPath && visibleRows.some((row) => row.node.path === parentPath)) {
            setFocusedPath(parentPath);
          }
        }
        return;
      }
      if (event.key === ' ' || event.key === 'Spacebar') {
        if (!currentRow) return;
        event.preventDefault();
        if (currentRow.node.type === 'file') {
          toggleFileSelection(currentRow.node.path);
        } else {
          toggleDirSelection(currentRow.node);
        }
      }
    };
    window.addEventListener('keydown', onKeyDown);
    return () => window.removeEventListener('keydown', onKeyDown);
  }, [
    isVisible,
    compact,
    onClose,
    visibleRows,
    focusedPath,
    filtering,
    expanded,
    toggleDir,
    toggleFileSelection,
    toggleDirSelection,
  ]);

  const previewNode = useMemo(
    () => (previewPath ? findNodeByPath(nodes, previewPath) : null),
    [nodes, previewPath],
  );

  if (!isVisible) return null;

  const content = (
    <>
      <header className="siu-filetree-header">
        <div className="siu-filetree-heading">
          <span className="siu-filetree-heading-icon" aria-hidden="true">
            <FolderIcon open />
          </span>
          <div className="siu-filetree-heading-copy">
            <h2 className="siu-filetree-title">添加项目文件</h2>
            <div className="siu-filetree-subtitle">项目：{projectId}</div>
          </div>
        </div>
        {!compact ? (
          <button
            type="button"
            className="siu-filetree-close"
            onClick={onClose}
            aria-label="关闭文件选择器"
          >
            <CloseIcon />
          </button>
        ) : null}
      </header>

      <div className="siu-filetree-toolbar">
        <div className="siu-filetree-search">
          <span className="siu-filetree-search-icon" aria-hidden="true">
            <SearchIcon />
          </span>
          <input
            type="text"
            role="searchbox"
            className="siu-filetree-search-input"
            value={query}
            onChange={(event) => setQuery(event.target.value)}
            placeholder="按文件名搜索…"
            aria-label="按文件名搜索"
            spellCheck={false}
            autoComplete="off"
          />
          {query ? (
            <button
              type="button"
              className="siu-filetree-search-clear"
              onClick={() => setQuery('')}
              aria-label="清空搜索"
            >
              <CloseIcon />
            </button>
          ) : null}
        </div>
        <button
          type="button"
          className="siu-filetree-refresh-btn"
          title="刷新文件列表"
          aria-label="刷新文件列表"
          onClick={() => {
            cacheRef.current.clear();
            loadedDirsRef.current.clear();
            setReloadToken((token) => token + 1);
          }}
          disabled={loading}
        >
          {loading ? <Spinner size={13} /> : <RefreshIcon />}
        </button>
      </div>

      {notice ? (
        <div className={`siu-filetree-notice is-${notice.tone}`} role="status">
          <InfoIcon />
          <span>{notice.text}</span>
        </div>
      ) : null}

      <div className="siu-filetree-body">
        {loading && nodes.length === 0 ? (
          <div className="siu-filetree-state">
            <Spinner />
            <span>正在读取项目文件…</span>
          </div>
        ) : null}

        {!loading && loadError ? (
          <div className="siu-filetree-state is-error">
            <span>读取文件列表失败：{loadError}</span>
            <button
              type="button"
              className="siu-filetree-btn is-small"
              onClick={() => {
                cacheRef.current.clear();
                setReloadToken((token) => token + 1);
              }}
            >
              重试
            </button>
          </div>
        ) : null}

        {!loading && !loadError && visibleRows.length === 0 ? (
          <div className="siu-filetree-state">
            {filtering ? `没有匹配「${query.trim()}」的文件` : '当前项目没有可显示的文件'}
          </div>
        ) : null}

        {visibleRows.length > 0 ? (
          <div
            className="siu-filetree-list"
            role="tree"
            aria-label="项目文件树"
            aria-multiselectable="true"
          >
            {visibleRows.map(({ node, depth }) => {
              const isDir = node.type === 'dir';
              const expandedNow = isDir && (filtering || expanded.has(node.path));
              const dirLoading = loadingDirs.has(node.path);
              const dirPaths = isDir ? collectSelectableFilePaths(node, addedPaths) : [];
              const dirSelectedCount = isDir
                ? dirPaths.reduce((count, path) => count + (selected.has(path) ? 1 : 0), 0)
                : 0;
              const dirTotal = dirPaths.length;
              const dirChecked = isDir && dirTotal > 0 && dirSelectedCount === dirTotal;
              const dirIndeterminate =
                isDir && dirSelectedCount > 0 && dirSelectedCount < dirTotal;
              const fileAdded = !isDir && addedPaths.has(node.path);
              const fileChecked = !isDir && (fileAdded || selected.has(node.path));
              const checkboxChecked = isDir ? dirChecked : fileChecked;
              const checkboxIndeterminate = isDir ? dirIndeterminate : false;
              const checkboxDisabled = isDir ? dirTotal === 0 : fileAdded;
              const focused = focusedPath === node.path;
              const previewing = !isDir && previewPath === node.path;
              const meta =
                !isDir
                  ? node.size !== undefined
                    ? formatBytes(node.size)
                    : node.path
                  : '';

              return (
                <div
                  key={node.path}
                  className={`siu-filetree-row${isDir ? ' is-dir' : ' is-file'}${
                    focused ? ' is-focused' : ''
                  }${previewing ? ' is-previewing' : ''}${fileAdded ? ' is-added' : ''}`}
                  style={{ paddingLeft: 10 + depth * 16 }}
                  role="treeitem"
                  aria-expanded={isDir ? expandedNow : undefined}
                  aria-selected={focused}
                  data-filetree-path={node.path}
                  title={node.path}
                  onClick={(event) => {
                    if (event.detail > 1) return;
                    setFocusedPath(node.path);
                    if (isDir && !filtering) void toggleDir(node);
                  }}
                  onDoubleClick={(event) => {
                    if (!isDir) {
                      event.stopPropagation();
                      handlePreview(node.path);
                    }
                  }}
                >
                  <span className="siu-filetree-chevron" aria-hidden="true">
                    {isDir ? (
                      dirLoading ? (
                        <Spinner size={12} />
                      ) : (
                        <span
                          className={`siu-filetree-chevron-icon${
                            expandedNow ? ' is-open' : ''
                          }`}
                        >
                          <ChevronIcon />
                        </span>
                      )
                    ) : null}
                  </span>

                  <button
                    type="button"
                    role="checkbox"
                    aria-checked={checkboxIndeterminate ? 'mixed' : checkboxChecked}
                    aria-label={`选择 ${node.name}`}
                    className={`siu-filetree-check${checkboxChecked ? ' is-checked' : ''}${
                      checkboxIndeterminate ? ' is-indeterminate' : ''
                    }${checkboxDisabled ? ' is-disabled' : ''}`}
                    disabled={checkboxDisabled}
                    onClick={(event) => {
                      event.stopPropagation();
                      setFocusedPath(node.path);
                      if (isDir) toggleDirSelection(node);
                      else toggleFileSelection(node.path);
                    }}
                  >
                    {checkboxChecked ? (
                      <svg
                        width="10"
                        height="10"
                        viewBox="0 0 24 24"
                        fill="none"
                        stroke="currentColor"
                        strokeWidth="3.2"
                        strokeLinecap="round"
                        strokeLinejoin="round"
                        aria-hidden="true"
                      >
                        <path d="M5 12.5l4.2 4.2L19 7" />
                      </svg>
                    ) : checkboxIndeterminate ? (
                      <svg
                        width="10"
                        height="10"
                        viewBox="0 0 24 24"
                        fill="none"
                        stroke="currentColor"
                        strokeWidth="3.2"
                        strokeLinecap="round"
                        aria-hidden="true"
                      >
                        <path d="M5 12h14" />
                      </svg>
                    ) : null}
                  </button>

                  <FileTypeBadge name={node.name} type={node.type} expanded={expandedNow} />

                  <span className="siu-filetree-name">{node.name}</span>

                  {meta ? <span className="siu-filetree-meta">{meta}</span> : null}

                  {fileAdded ? (
                    <span className="siu-filetree-added-badge">已添加</span>
                  ) : null}

                  {!isDir ? (
                    <span className="siu-filetree-row-actions">
                      {!fileAdded ? (
                        <button
                          type="button"
                          className="siu-filetree-quick-add"
                          disabled={addingMode !== null || !bridgeRef.current}
                          title={`添加 ${node.path} 到 Context`}
                          onClick={(event) => {
                            event.stopPropagation();
                            void handleAddPaths([node.path], false);
                          }}
                        >
                          ＋ 添加
                        </button>
                      ) : null}
                      <button
                        type="button"
                        className="siu-filetree-preview-btn"
                        title="预览"
                        aria-label={`预览 ${node.name}`}
                        onClick={(event) => {
                          event.stopPropagation();
                          handlePreview(node.path);
                        }}
                      >
                        <EyeIcon />
                      </button>
                    </span>
                  ) : null}
                </div>
              );
            })}
          </div>
        ) : null}
      </div>

      {previewPath && !onPreviewFile ? (
        <div className="siu-filetree-preview" aria-label="文件只读预览">
          <div className="siu-filetree-preview-head">
            <span className="siu-filetree-preview-title">只读预览</span>
            <code className="siu-filetree-preview-path">{previewPath}</code>
            <button
              type="button"
              className="siu-filetree-preview-close"
              onClick={() => setPreviewPath(null)}
              aria-label="关闭预览"
            >
              <CloseIcon />
            </button>
          </div>
          <div className="siu-filetree-preview-body">
            {previewNode ? (
              <>
                <FileTypeBadge name={previewNode.name} type="file" />
                <div className="siu-filetree-preview-info">
                  <div className="siu-filetree-preview-name">{previewNode.name}</div>
                  <div className="siu-filetree-preview-meta">
                    {previewNode.size !== undefined
                      ? formatBytes(previewNode.size)
                      : '大小未知'}{' '}
                    · 未提供 onPreviewFile 回调，展示文件元信息
                  </div>
                </div>
              </>
            ) : (
              <span className="siu-filetree-preview-meta">文件信息不可用</span>
            )}
          </div>
        </div>
      ) : null}

      <footer className="siu-filetree-footer">
        <div className="siu-filetree-footer-info">
          <span className="siu-filetree-selected">
            已选 <strong>{selected.size}</strong> 个新文件
          </span>
          {addResult ? (
            <span
              className={`siu-filetree-result ${
                addResult.failed > 0
                  ? addResult.ok === 0
                    ? 'is-error'
                    : 'is-warn'
                  : 'is-ok'
              }`}
              role="status"
            >
              {addResult.message}
            </span>
          ) : null}
        </div>
        <div className="siu-filetree-footer-actions">
          <button
            type="button"
            className="siu-filetree-btn"
            disabled={addingMode !== null || selected.size === 0 || !bridgeRef.current}
            onClick={() => void handleAddPaths(Array.from(selected), false)}
          >
            {addingMode === 'add' ? <Spinner size={13} /> : null}
            <span>{addingMode === 'add' ? '正在添加…' : '添加到 Context'}</span>
          </button>
          <button
            type="button"
            className="siu-filetree-btn is-primary"
            disabled={addingMode !== null || selected.size === 0 || !bridgeRef.current}
            onClick={() => void handleAddPaths(Array.from(selected), true)}
          >
            {addingMode === 'pin' ? <Spinner size={13} /> : null}
            <span>{addingMode === 'pin' ? '正在置顶…' : '添加并置顶'}</span>
          </button>
        </div>
      </footer>
    </>
  );

  if (compact) {
    return (
      <div
        ref={panelRef}
        className="siu-filetree is-compact"
        role="region"
        aria-label="添加项目文件"
      >
        {content}
      </div>
    );
  }

  return (
    <div
      className="siu-filetree-overlay"
      role="presentation"
      onClick={(event) => {
        if (event.target === event.currentTarget) onClose?.();
      }}
    >
      <div
        ref={panelRef}
        className="siu-filetree is-modal"
        role="dialog"
        aria-modal="true"
        aria-label="添加项目文件"
        tabIndex={-1}
      >
        {content}
      </div>
    </div>
  );
}

export default ProjectFileTree;
