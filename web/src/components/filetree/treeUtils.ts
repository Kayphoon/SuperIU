export interface FileEntry {
  path: string;
  name: string;
  type: 'dir' | 'file';
  size?: number;
  children?: FileEntry[];
}

export interface TreeNode {
  path: string;
  name: string;
  type: 'dir' | 'file';
  size?: number;
  children?: TreeNode[];
}

export function normalizePath(input: string): string {
  return String(input ?? '')
    .replace(/\\/g, '/')
    .replace(/^\.\/+/, '')
    .replace(/^\/+/, '')
    .replace(/\/+$/, '')
    .replace(/\/{2,}/g, '/');
}

function compareTreeNodes(a: TreeNode, b: TreeNode): number {
  if (a.type !== b.type) return a.type === 'dir' ? -1 : 1;
  const byName = a.name.localeCompare(b.name, 'en', { numeric: true, sensitivity: 'base' });
  if (byName !== 0) return byName;
  return a.path.localeCompare(b.path, 'en');
}

function sortTree(nodes: TreeNode[]): void {
  nodes.sort(compareTreeNodes);
  for (const node of nodes) {
    if (node.children) sortTree(node.children);
  }
}

/**
 * Build a nested directory tree from flat or nested file entries.
 * Intermediate directories are synthesized for paths like "src/components/App.tsx".
 * Directories sort before files, then case-insensitive natural name order.
 */
export function buildTree(entries: FileEntry[]): TreeNode[] {
  const root: TreeNode[] = [];
  const dirIndex = new Map<string, TreeNode>();
  const fileIndex = new Map<string, TreeNode>();

  const ensureDir = (path: string, explicitName?: string): TreeNode => {
    const normalized = normalizePath(path);
    const existing = dirIndex.get(normalized);
    if (existing) {
      if (explicitName && explicitName !== existing.name && !normalized.includes('/')) {
        existing.name = explicitName;
      }
      return existing;
    }
    const segments = normalized.split('/').filter(Boolean);
    const name = explicitName || segments[segments.length - 1] || normalized;
    const node: TreeNode = { path: normalized, name, type: 'dir', children: [] };
    dirIndex.set(normalized, node);
    if (segments.length > 1) {
      const parent = ensureDir(segments.slice(0, -1).join('/'));
      parent.children = parent.children ?? [];
      parent.children.push(node);
    } else {
      root.push(node);
    }
    return node;
  };

  const visit = (entry: FileEntry, parentPath: string): void => {
    if (!entry) return;
    const rawPath = normalizePath(entry.path || entry.name);
    if (!rawPath) return;
    let fullPath = rawPath;
    if (parentPath && rawPath !== parentPath && !rawPath.startsWith(`${parentPath}/`)) {
      fullPath = `${parentPath}/${rawPath}`;
    }
    const segments = fullPath.split('/').filter(Boolean);
    const fallbackName = segments[segments.length - 1] || fullPath;

    if (entry.type === 'dir') {
      const dir = ensureDir(fullPath, entry.name || fallbackName);
      if (entry.children && entry.children.length > 0) {
        for (const child of entry.children) visit(child, fullPath);
      }
      return;
    }

    const parent =
      segments.length > 1 ? ensureDir(segments.slice(0, -1).join('/')) : null;
    const existing = fileIndex.get(fullPath);
    if (existing) {
      if (entry.name) existing.name = entry.name;
      if (entry.size !== undefined) existing.size = entry.size;
    } else {
      const file: TreeNode = {
        path: fullPath,
        name: entry.name || fallbackName,
        type: 'file',
      };
      if (entry.size !== undefined) file.size = entry.size;
      fileIndex.set(fullPath, file);
      if (parent) {
        parent.children = parent.children ?? [];
        parent.children.push(file);
      } else {
        root.push(file);
      }
    }

    if (entry.children && entry.children.length > 0) {
      for (const child of entry.children) visit(child, fullPath);
    }
  };

  for (const entry of entries ?? []) visit(entry, '');
  sortTree(root);
  return root;
}

/**
 * Filter the tree to files matching the query (name or full path),
 * keeping all ancestor directories of matched files.
 */
export function filterTree(nodes: TreeNode[], query: string): TreeNode[] {
  const needle = String(query ?? '').trim().toLowerCase();
  if (!needle) return nodes;

  const walk = (list: TreeNode[]): TreeNode[] => {
    const result: TreeNode[] = [];
    for (const node of list) {
      if (node.type === 'file') {
        const haystack = `${node.name} ${node.path}`.toLowerCase();
        if (haystack.includes(needle)) result.push(node);
        continue;
      }
      const children = walk(node.children ?? []);
      if (children.length > 0) {
        result.push({ ...node, children });
      }
    }
    return result;
  };

  return walk(nodes);
}

/**
 * Format byte counts for compact UI labels: B / KB / MB / GB.
 */
export function formatBytes(bytes: number): string {
  if (!Number.isFinite(bytes) || bytes < 0) return '—';
  if (bytes < 1024) return `${Math.round(bytes)} B`;
  const kb = bytes / 1024;
  if (kb < 1024) {
    return `${kb >= 100 ? Math.round(kb) : kb.toFixed(1).replace(/\.0$/, '')} KB`;
  }
  const mb = kb / 1024;
  if (mb < 1024) {
    return `${mb >= 100 ? Math.round(mb) : mb.toFixed(1).replace(/\.0$/, '')} MB`;
  }
  const gb = mb / 1024;
  return `${gb.toFixed(1).replace(/\.0$/, '')} GB`;
}
