// Unified diff renderer for the task outputs view.
// Parses standard unified diff hunks (including the "\ No newline at end of
// file" marker) and renders either a single-column unified view or a
// side-by-side split view. Zero runtime dependencies beyond React.
import * as React from 'react';
import type { ReactNode } from 'react';
// @ts-ignore -- CSS is extracted by esbuild's CSS loader.
import './outputs.css';

export type DiffMode = 'unified' | 'split';

export interface DiffBlockProps {
  diff: string;
  mode?: DiffMode;
  wrap?: boolean;
}

export type DiffLineKind = 'hunk' | 'context' | 'add' | 'del' | 'note';

export interface DiffLine {
  kind: DiffLineKind;
  oldNo: number | null;
  newNo: number | null;
  /** Content without the leading +/-/space marker; full line for hunk/note. */
  text: string;
}

export interface SplitCell {
  kind: 'context' | 'add' | 'del' | 'empty';
  oldNo: number | null;
  newNo: number | null;
  text: string;
}

export type SplitRow =
  | { type: 'hunk'; text: string }
  | { type: 'note'; text: string }
  | { type: 'pair'; left: SplitCell; right: SplitCell };

const HUNK_HEADER_RE = /^@@ -(\d+)(?:,(\d+))? \+(\d+)(?:,(\d+))? @@(.*)$/;

/**
 * Parse a unified diff into a flat list of lines with resolved old/new line
 * numbers. Preamble metadata (`diff --git`, `---`, `+++`, `index`, ...) is
 * skipped. Lines outside a hunk are ignored, and a trailing
 * "\ No newline at end of file" note never advances either line counter.
 */
export function parseUnifiedDiff(diff: string): DiffLine[] {
  const normalized = diff.replace(/\r\n?/g, '\n');
  const rawLines = normalized.split('\n');
  if (rawLines.length > 0 && rawLines[rawLines.length - 1] === '') {
    rawLines.pop();
  }

  const out: DiffLine[] = [];
  let oldNo = 0;
  let newNo = 0;
  let remainingOld = 0;
  let remainingNew = 0;
  let inHunk = false;

  for (const line of rawLines) {
    if (line.startsWith('@@')) {
      const match = HUNK_HEADER_RE.exec(line);
      if (match) {
        oldNo = Number.parseInt(match[1], 10);
        const oldCount = match[2] === undefined ? 1 : Number.parseInt(match[2], 10);
        newNo = Number.parseInt(match[3], 10);
        const newCount = match[4] === undefined ? 1 : Number.parseInt(match[4], 10);
        remainingOld = oldCount;
        remainingNew = newCount;
        inHunk = true;
        out.push({ kind: 'hunk', oldNo: null, newNo: null, text: line });
        continue;
      }
    }

    if (inHunk) {
      // The marker can appear after the final counted line of a hunk, so
      // handle it before checking whether the hunk counters are exhausted.
      if (line.startsWith('\\')) {
        out.push({ kind: 'note', oldNo: null, newNo: null, text: line });
        continue;
      }

      if (remainingOld <= 0 && remainingNew <= 0) {
        inHunk = false;
      } else {
        const prefix = line.charAt(0);
        if (prefix === '+') {
          out.push({ kind: 'add', oldNo: null, newNo: newNo++, text: line.slice(1) });
          remainingNew -= 1;
          continue;
        }
        if (prefix === '-') {
          out.push({ kind: 'del', oldNo: oldNo++, newNo: null, text: line.slice(1) });
          remainingOld -= 1;
          continue;
        }
        if (prefix === ' ' || line === '') {
          out.push({ kind: 'context', oldNo: oldNo++, newNo: newNo++, text: line.slice(1) });
          remainingOld -= 1;
          remainingNew -= 1;
          continue;
        }
        // Unexpected content inside a hunk: stop treating lines as hunk
        // content and let the outer loop skip metadata.
        inHunk = false;
      }
    }
  }

  return out;
}

/** Build side-by-side rows by pairing consecutive deletions and additions. */
export function buildSplitRows(lines: DiffLine[]): SplitRow[] {
  const rows: SplitRow[] = [];
  let pendingDel: DiffLine[] = [];
  let pendingAdd: DiffLine[] = [];

  const flush = () => {
    const count = Math.max(pendingDel.length, pendingAdd.length);
    for (let i = 0; i < count; i += 1) {
      const del = pendingDel[i];
      const add = pendingAdd[i];
      rows.push({
        type: 'pair',
        left: del
          ? { kind: 'del', oldNo: del.oldNo, newNo: null, text: del.text }
          : { kind: 'empty', oldNo: null, newNo: null, text: '' },
        right: add
          ? { kind: 'add', oldNo: null, newNo: add.newNo, text: add.text }
          : { kind: 'empty', oldNo: null, newNo: null, text: '' },
      });
    }
    pendingDel = [];
    pendingAdd = [];
  };

  for (const line of lines) {
    if (line.kind === 'hunk') {
      flush();
      rows.push({ type: 'hunk', text: line.text });
    } else if (line.kind === 'context') {
      flush();
      rows.push({
        type: 'pair',
        left: { kind: 'context', oldNo: line.oldNo, newNo: line.newNo, text: line.text },
        right: { kind: 'context', oldNo: line.oldNo, newNo: line.newNo, text: line.text },
      });
    } else if (line.kind === 'del') {
      pendingDel.push(line);
    } else if (line.kind === 'add') {
      pendingAdd.push(line);
    } else if (line.kind === 'note') {
      flush();
      rows.push({ type: 'note', text: line.text });
    }
  }
  flush();

  return rows;
}

const KEYWORDS = new Set<string>([
  // Go
  'package', 'import', 'func', 'return', 'if', 'else', 'for', 'range', 'var',
  'const', 'type', 'struct', 'interface', 'map', 'chan', 'go', 'defer',
  'switch', 'case', 'default', 'break', 'continue', 'fallthrough', 'nil',
  'true', 'false', 'iota', 'make', 'new', 'len', 'cap', 'append', 'copy',
  'delete', 'panic', 'recover', 'select',
  // TypeScript / JavaScript
  'export', 'from', 'as', 'function', 'class', 'extends', 'implements', 'let',
  'async', 'await', 'this', 'null', 'undefined', 'void', 'typeof',
  'instanceof', 'in', 'of', 'try', 'catch', 'finally', 'throw', 'yield',
  'enum', 'namespace', 'declare', 'readonly', 'public', 'private',
  'protected', 'static', 'satisfies', 'keyof', 'any', 'unknown', 'never',
  'string', 'number', 'boolean', 'object', 'symbol', 'bigint',
  // Python
  'def', 'elif', 'lambda', 'with', 'pass', 'raise', 'except', 'None',
  'True', 'False', 'and', 'or', 'not', 'is',
  // Rust
  'fn', 'pub', 'use', 'mod', 'match', 'impl', 'trait', 'mut', 'Some', 'Ok',
  'Err', 'where',
]);

function isIdentStart(ch: string): boolean {
  return /[A-Za-z_$]/.test(ch);
}

function isIdentPart(ch: string): boolean {
  return /[A-Za-z0-9_$]/.test(ch);
}

/**
 * Lightweight per-line syntax highlighting. Returns plain strings and
 * `<span className="diff-tok-*">` nodes; token classes only set text color,
 * never a background, so diff row tints remain visible.
 */
export function highlightLine(text: string): ReactNode[] {
  const nodes: ReactNode[] = [];
  let plain = '';
  let tokenKey = 0;

  const flushPlain = () => {
    if (plain) {
      nodes.push(plain);
      plain = '';
    }
  };
  const pushToken = (kind: string, value: string) => {
    flushPlain();
    nodes.push(
      <span key={`tok-${tokenKey++}`} className={`diff-tok diff-tok-${kind}`}>
        {value}
      </span>,
    );
  };

  let i = 0;
  while (i < text.length) {
    const ch = text[i];
    const next = text[i + 1];

    if (ch === '/' && next === '/') {
      pushToken('comment', text.slice(i));
      break;
    }

    if (ch === '/' && next === '*') {
      const end = text.indexOf('*/', i + 2);
      const value = end === -1 ? text.slice(i) : text.slice(i, end + 2);
      pushToken('comment', value);
      i += value.length;
      continue;
    }

    if (ch === '#' && (i === 0 || /\s/.test(text[i - 1]))) {
      pushToken('comment', text.slice(i));
      break;
    }

    if (ch === '"' || ch === "'" || ch === '`') {
      const quote = ch;
      let j = i + 1;
      while (j < text.length) {
        if (text[j] === '\\' && quote !== '`') {
          j += 2;
          continue;
        }
        if (text[j] === quote) {
          j += 1;
          break;
        }
        j += 1;
      }
      pushToken('string', text.slice(i, j));
      i = j;
      continue;
    }

    if (/[0-9]/.test(ch) && !(i > 0 && isIdentPart(text[i - 1]))) {
      let j = i + 1;
      while (j < text.length && /[0-9a-fA-FxXoObB._]/.test(text[j])) {
        j += 1;
      }
      pushToken('number', text.slice(i, j));
      i = j;
      continue;
    }

    if (isIdentStart(ch)) {
      let j = i + 1;
      while (j < text.length && isIdentPart(text[j])) {
        j += 1;
      }
      const word = text.slice(i, j);
      if (KEYWORDS.has(word)) {
        pushToken('keyword', word);
      } else {
        plain += word;
      }
      i = j;
      continue;
    }

    plain += ch;
    i += 1;
  }

  flushPlain();
  return nodes;
}

function signFor(kind: DiffLineKind): string {
  if (kind === 'add') return '+';
  if (kind === 'del') return '-';
  return ' ';
}

function cellSign(kind: SplitCell['kind']): string {
  if (kind === 'add') return '+';
  if (kind === 'del') return '-';
  return ' ';
}

function LineNumber({ value }: { value: number | null }) {
  return <span className="diff-ln">{value === null ? '' : value}</span>;
}

export function DiffBlock({ diff, mode = 'unified', wrap = false }: DiffBlockProps) {
  const lines = React.useMemo(() => parseUnifiedDiff(diff), [diff]);
  const splitRows = React.useMemo(
    () => (mode === 'split' ? buildSplitRows(lines) : []),
    [lines, mode],
  );

  const rootClass = [
    'diff-block',
    mode === 'split' ? 'diff-split' : 'diff-unified',
    wrap ? 'diff-wrap' : '',
  ]
    .filter(Boolean)
    .join(' ');

  if (lines.length === 0) {
    return (
      <div className={rootClass}>
        <pre className="diff-raw">{diff || '（空 Diff）'}</pre>
      </div>
    );
  }

  return (
    <div className={rootClass}>
      <div className="diff-scroll">
        {mode === 'split' ? (
          <div className="diff-rows">
            {splitRows.map((row, index) => {
              if (row.type === 'hunk') {
                return (
                  <div className="diff-row diff-hunk" key={`hunk-${index}`}>
                    <span className="diff-hunk-text">{row.text}</span>
                  </div>
                );
              }
              if (row.type === 'note') {
                return (
                  <div className="diff-row diff-note" key={`note-${index}`}>
                    <span className="diff-note-text">{row.text}</span>
                  </div>
                );
              }
              const left = row.left;
              const right = row.right;
              return (
                <div className="diff-row diff-split-row" key={`pair-${index}`}>
                  <div className={`diff-side diff-side-left diff-cell-${left.kind}`}>
                    <span className="diff-ln diff-ln-old">
                      {left.oldNo === null ? '' : left.oldNo}
                    </span>
                    <span className="diff-sign">{cellSign(left.kind)}</span>
                    <code className="diff-code">
                      {left.kind === 'empty' ? '' : highlightLine(left.text)}
                    </code>
                  </div>
                  <div className={`diff-side diff-side-right diff-cell-${right.kind}`}>
                    <span className="diff-ln diff-ln-new">
                      {right.newNo === null ? '' : right.newNo}
                    </span>
                    <span className="diff-sign">{cellSign(right.kind)}</span>
                    <code className="diff-code">
                      {right.kind === 'empty' ? '' : highlightLine(right.text)}
                    </code>
                  </div>
                </div>
              );
            })}
          </div>
        ) : (
          <div className="diff-rows">
            {lines.map((line, index) => {
              if (line.kind === 'hunk') {
                return (
                  <div className="diff-row diff-hunk" key={`hunk-${index}`}>
                    <span className="diff-hunk-text">{line.text}</span>
                  </div>
                );
              }
              if (line.kind === 'note') {
                return (
                  <div className="diff-row diff-note" key={`note-${index}`}>
                    <LineNumber value={null} />
                    <LineNumber value={null} />
                    <span className="diff-sign">{signFor('note')}</span>
                    <code className="diff-code diff-note-text">{line.text}</code>
                  </div>
                );
              }
              return (
                <div
                  className={`diff-row diff-row-${line.kind}`}
                  key={`${line.kind}-${index}`}
                >
                  <span className="diff-ln diff-ln-old">
                    {line.oldNo === null ? '' : line.oldNo}
                  </span>
                  <span className="diff-ln diff-ln-new">
                    {line.newNo === null ? '' : line.newNo}
                  </span>
                  <span className="diff-sign">{signFor(line.kind)}</span>
                  <code className="diff-code">{highlightLine(line.text)}</code>
                </div>
              );
            })}
          </div>
        )}
      </div>
    </div>
  );
}

export default DiffBlock;
