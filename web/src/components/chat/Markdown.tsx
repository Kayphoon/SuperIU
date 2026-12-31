import * as React from 'react';

export interface MarkdownProps {
  text: string;
  className?: string;
}

/* ------------------------------------------------------------------ */
/* Code highlighting                                                   */
/* ------------------------------------------------------------------ */

const KEYWORDS = new Set(
  (
    'const let var function return if else for while do switch case break continue default ' +
    'import from export as class extends new this super async await try catch finally throw typeof instanceof in of delete void yield static get set ' +
    'interface type enum implements public private protected readonly declare namespace module keyof infer is asserts satisfies ' +
    'true false null undefined NaN Infinity ' +
    'func package defer go range select struct map chan make len cap append copy close panic recover ' +
    'nil fallthrough goto ' +
    'def elif lambda with pass raise except finally global nonlocal assert del yield None True False and or not ' +
    'fn let mut match impl trait pub use mod crate where loop unsafe self Self Some Ok Err Result Option Vec String ' +
    'echo then fi done esac elif until local export readonly source exit cd sudo ' +
    'SELECT FROM WHERE INSERT UPDATE DELETE CREATE TABLE DROP ALTER JOIN LEFT RIGHT INNER OUTER ON AS AND OR NOT NULL ORDER BY GROUP HAVING LIMIT OFFSET VALUES INTO SET DISTINCT UNION ALL INDEX VIEW'
  ).split(/\s+/),
);

const HASH_COMMENT_LANGS = new Set([
  'bash',
  'sh',
  'shell',
  'zsh',
  'console',
  'python',
  'py',
  'yaml',
  'yml',
  'toml',
  'ruby',
  'rb',
  'dockerfile',
  'makefile',
  'ini',
  'conf',
  'r',
  'perl',
  'pl',
]);

interface Token {
  type: 'plain' | 'comment' | 'string' | 'number' | 'keyword' | 'fn' | 'punct';
  value: string;
}

const TOKEN_RE =
  /(\/\/.*$|\/\*.*?(?:\*\/|$)|--\s.*$|'(?:\\.|[^'\\])*'|"(?:\\.|[^"\\])*"|`(?:\\.|[^`\\])*`|\b\d+(?:\.\d+)?\b|[A-Za-z_$][\w$]*)/g;

function tokenizeSegment(segment: string, lang: string): Token[] {
  const tokens: Token[] = [];
  const re = new RegExp(TOKEN_RE.source, 'g');
  let last = 0;
  let m: RegExpExecArray | null;
  while ((m = re.exec(segment)) !== null) {
    if (m.index > last) {
      tokens.push({ type: 'plain', value: segment.slice(last, m.index) });
    }
    const raw = m[0];
    if (raw.startsWith('//') || raw.startsWith('/*')) {
      tokens.push({ type: 'comment', value: raw });
    } else if (raw.startsWith('--') && (lang === 'sql' || lang === 'lua' || lang === 'haskell')) {
      tokens.push({ type: 'comment', value: raw });
    } else if (/^['"`]/.test(raw)) {
      tokens.push({ type: 'string', value: raw });
    } else if (/^\d/.test(raw)) {
      tokens.push({ type: 'number', value: raw });
    } else if (KEYWORDS.has(raw)) {
      tokens.push({ type: 'keyword', value: raw });
    } else {
      const after = segment.slice(m.index + raw.length);
      const nextChar = after.match(/^\s*(.)/);
      const isCall = nextChar && nextChar[1] === '(';
      tokens.push({ type: isCall ? 'fn' : 'plain', value: raw });
    }
    last = m.index + raw.length;
  }
  if (last < segment.length) {
    tokens.push({ type: 'plain', value: segment.slice(last) });
  }
  return tokens;
}

function tokenizeLine(line: string, lang: string): Token[] {
  const trimmed = line.trimStart();
  // Whole-line hash comment (shell / python / yaml / etc, or obvious "# " comments)
  if (trimmed.startsWith('#') && (HASH_COMMENT_LANGS.has(lang) || /^#(\s|$)/.test(trimmed))) {
    const lead = line.slice(0, line.length - trimmed.length);
    return [
      ...(lead ? [{ type: 'plain' as const, value: lead }] : []),
      { type: 'comment', value: trimmed },
    ];
  }
  // Whole-line SQL comment
  if (lang === 'sql' && trimmed.startsWith('--')) {
    const lead = line.slice(0, line.length - trimmed.length);
    return [
      ...(lead ? [{ type: 'plain' as const, value: lead }] : []),
      { type: 'comment', value: trimmed },
    ];
  }
  // Whole-line HTML comment
  if (trimmed.startsWith('<!--')) {
    return [{ type: 'comment', value: line }];
  }
  return tokenizeSegment(line, lang);
}

function highlightCode(code: string, lang: string): React.ReactNode[] {
  const lines = code.replace(/\r\n?/g, '\n').split('\n');
  const out: React.ReactNode[] = [];
  let inBlockComment = false;
  lines.forEach((line, li) => {
    if (inBlockComment) {
      const endIdx = line.indexOf('*/');
      if (endIdx === -1) {
        out.push(
          <span key={`l${li}`} className="siu-md-tok-comment">
            {line}
          </span>,
        );
        out.push('\n');
        return;
      }
      out.push(
        <span key={`l${li}`} className="siu-md-tok-comment">
          {line.slice(0, endIdx + 2)}
        </span>,
      );
      const rest = line.slice(endIdx + 2);
      inBlockComment = false;
      if (rest) {
        tokenizeLine(rest, lang).forEach((t, ti) => {
          out.push(
            <span key={`l${li}-r${ti}`} className={`siu-md-tok-${t.type}`}>
              {t.value}
            </span>,
          );
        });
      }
      out.push('\n');
      return;
    }
    const startIdx = line.indexOf('/*');
    if (startIdx !== -1 && line.indexOf('*/', startIdx + 2) === -1) {
      const before = line.slice(0, startIdx);
      if (before) {
        tokenizeLine(before, lang).forEach((t, ti) => {
          out.push(
            <span key={`l${li}-b${ti}`} className={`siu-md-tok-${t.type}`}>
              {t.value}
            </span>,
          );
        });
      }
      out.push(
        <span key={`l${li}-c`} className="siu-md-tok-comment">
          {line.slice(startIdx)}
        </span>,
      );
      inBlockComment = true;
      out.push('\n');
      return;
    }
    const tokens = tokenizeLine(line, lang);
    tokens.forEach((t, ti) => {
      out.push(
        <span key={`l${li}-${ti}`} className={`siu-md-tok-${t.type}`}>
          {t.value}
        </span>,
      );
    });
    if (li < lines.length - 1) out.push('\n');
  });
  return out;
}

/* ------------------------------------------------------------------ */
/* Clipboard helper                                                    */
/* ------------------------------------------------------------------ */

function copyText(text: string): void {
  try {
    if (typeof navigator !== 'undefined' && navigator.clipboard && navigator.clipboard.writeText) {
      void navigator.clipboard.writeText(text).catch(() => fallbackCopy(text));
      return;
    }
  } catch {
    /* fall through */
  }
  fallbackCopy(text);
}

function fallbackCopy(text: string): void {
  try {
    const ta = document.createElement('textarea');
    ta.value = text;
    ta.style.position = 'fixed';
    ta.style.opacity = '0';
    ta.style.pointerEvents = 'none';
    document.body.appendChild(ta);
    ta.select();
    document.execCommand('copy');
    document.body.removeChild(ta);
  } catch {
    /* ignore */
  }
}

export function CopyButton({ text, label = 'Copy', className }: { text: string; label?: string; className?: string }) {
  const [copied, setCopied] = React.useState(false);
  const timer = React.useRef<number | null>(null);

  React.useEffect(() => {
    return () => {
      if (timer.current !== null) window.clearTimeout(timer.current);
    };
  }, []);

  const onClick = (e: React.MouseEvent) => {
    e.stopPropagation();
    copyText(text);
    setCopied(true);
    if (timer.current !== null) window.clearTimeout(timer.current);
    timer.current = window.setTimeout(() => setCopied(false), 1400);
  };

  return (
    <button
      type="button"
      className={['siu-copy-btn', copied ? 'is-copied' : '', className ?? ''].filter(Boolean).join(' ')}
      onClick={onClick}
      aria-label={copied ? 'Copied' : label}
      title={copied ? 'Copied' : label}
    >
      {copied ? (
        <svg viewBox="0 0 24 24" width="13" height="13" fill="none" aria-hidden="true">
          <path d="M5 12.5l4.2 4.2L19 7" stroke="currentColor" strokeWidth="2" strokeLinecap="round" strokeLinejoin="round" />
        </svg>
      ) : (
        <svg viewBox="0 0 24 24" width="13" height="13" fill="none" aria-hidden="true">
          <rect x="9" y="9" width="10" height="11" rx="2" stroke="currentColor" strokeWidth="1.6" />
          <path d="M15 9V6.5A1.5 1.5 0 0013.5 5h-7A1.5 1.5 0 005 6.5v8A1.5 1.5 0 006.5 16H9" stroke="currentColor" strokeWidth="1.6" />
        </svg>
      )}
      <span>{copied ? 'Copied' : label}</span>
    </button>
  );
}

function CodeBlock({ lang, code }: { lang: string; code: string }) {
  const label = lang || 'text';
  return (
    <div className="siu-md-codeblock">
      <div className="siu-md-codeblock-header">
        <span className="siu-md-codeblock-lang">{label}</span>
        <CopyButton text={code} label="Copy" className="siu-md-codeblock-copy" />
      </div>
      <pre className="siu-md-pre siu-scroll">
        <code className="siu-md-code">{highlightCode(code, lang)}</code>
      </pre>
    </div>
  );
}

/* ------------------------------------------------------------------ */
/* Block parser                                                        */
/* ------------------------------------------------------------------ */

interface ListItemNode {
  text: string;
  checked?: boolean;
  ordered: boolean;
  number: number;
  children: ListItemNode[];
}

type Block =
  | { type: 'code'; lang: string; code: string }
  | { type: 'heading'; level: 1 | 2 | 3 | 4; text: string }
  | { type: 'hr' }
  | { type: 'blockquote'; text: string }
  | { type: 'list'; items: ListItemNode[] }
  | { type: 'table'; header: string[]; align: Array<'left' | 'center' | 'right' | null>; rows: string[][] }
  | { type: 'paragraph'; text: string };

const FENCE_RE = /^\s*(```|~~~)\s*([\w+#.-]*)\s*$/;
const HEADING_RE = /^\s{0,3}(#{1,4})\s+(.*?)\s*#*\s*$/;
const HR_RE = /^\s{0,3}(?:(-{3,})|(\*{3,})|(_{3,}))\s*$/;
const UL_RE = /^(\s*)([-*+])\s+(.*)$/;
const OL_RE = /^(\s*)(\d+)[.)]\s+(.*)$/;
const TABLE_SEP_RE = /^\s*\|?\s*:?-{3,}:?\s*(?:\|\s*:?-{3,}:?\s*)+\|?\s*$/;

function isTableStart(lines: string[], i: number): boolean {
  if (i + 1 >= lines.length) return false;
  const header = lines[i];
  const sep = lines[i + 1];
  if (!header.includes('|') || !sep.includes('-')) return false;
  return TABLE_SEP_RE.test(sep);
}

function splitTableRow(line: string): string[] {
  let s = line.trim();
  if (s.startsWith('|')) s = s.slice(1);
  if (s.endsWith('|')) s = s.slice(0, -1);
  const cells: string[] = [];
  let cur = '';
  let inCode = false;
  for (let i = 0; i < s.length; i++) {
    const ch = s[i];
    if (ch === '\\' && s[i + 1] === '|') {
      cur += '|';
      i++;
      continue;
    }
    if (ch === '`') inCode = !inCode;
    if (ch === '|' && !inCode) {
      cells.push(cur.trim());
      cur = '';
      continue;
    }
    cur += ch;
  }
  cells.push(cur.trim());
  return cells;
}

function parseTableAlign(sep: string): Array<'left' | 'center' | 'right' | null> {
  return splitTableRow(sep).map((cell) => {
    const c = cell.trim();
    const left = c.startsWith(':');
    const right = c.endsWith(':');
    if (left && right) return 'center';
    if (right) return 'right';
    if (left) return 'left';
    return null;
  });
}

function matchListItem(line: string): { indent: number; text: string; ordered: boolean; number: number } | null {
  let m = OL_RE.exec(line);
  if (m) {
    return {
      indent: m[1].replace(/\t/g, '  ').length,
      text: m[3],
      ordered: true,
      number: parseInt(m[2], 10) || 1,
    };
  }
  m = UL_RE.exec(line);
  if (m) {
    return {
      indent: m[1].replace(/\t/g, '  ').length,
      text: m[3],
      ordered: false,
      number: 1,
    };
  }
  return null;
}

function parseTaskMarker(text: string): { text: string; checked?: boolean } {
  const m = /^\[([ xX])\]\s+(.*)$/.exec(text);
  if (!m) return { text };
  return { text: m[2], checked: m[1].toLowerCase() === 'x' };
}

function parseList(lines: string[], start: number): { items: ListItemNode[]; next: number } {
  const root: ListItemNode[] = [];
  const stack: Array<{ indent: number; children: ListItemNode[] }> = [{ indent: -1, children: root }];
  let i = start;
  let lastItem: ListItemNode | null = null;

  while (i < lines.length) {
    const line = lines[i];
    if (/^\s*$/.test(line)) {
      // A blank line continues the list only if the next non-blank line is a list item.
      let j = i + 1;
      while (j < lines.length && /^\s*$/.test(lines[j])) j++;
      if (j < lines.length && matchListItem(lines[j])) {
        i = j;
        continue;
      }
      break;
    }
    const item = matchListItem(line);
    if (!item) {
      // Lazy continuation line: indented non-list line belongs to the previous item.
      if (lastItem && /^\s{2,}\S/.test(line)) {
        lastItem.text += '\n' + line.trim();
        i++;
        continue;
      }
      break;
    }
    while (stack.length > 1 && item.indent <= stack[stack.length - 1].indent) {
      stack.pop();
    }
    const parsed = parseTaskMarker(item.text);
    const node: ListItemNode = {
      text: parsed.text,
      checked: parsed.checked,
      ordered: item.ordered,
      number: item.number,
      children: [],
    };
    stack[stack.length - 1].children.push(node);
    stack.push({ indent: item.indent, children: node.children });
    lastItem = node;
    i++;
  }

  return { items: root, next: i };
}

function startsBlock(lines: string[], i: number): boolean {
  const line = lines[i];
  if (/^\s*$/.test(line)) return true;
  if (FENCE_RE.test(line)) return true;
  if (HEADING_RE.test(line)) return true;
  if (HR_RE.test(line)) return true;
  if (/^\s{0,3}>/.test(line)) return true;
  if (matchListItem(line)) return true;
  if (isTableStart(lines, i)) return true;
  return false;
}

function parseBlocks(input: string): Block[] {
  const lines = input.replace(/\r\n?/g, '\n').split('\n');
  const blocks: Block[] = [];
  let i = 0;

  while (i < lines.length) {
    const line = lines[i];

    if (/^\s*$/.test(line)) {
      i++;
      continue;
    }

    // Fenced code
    const fence = FENCE_RE.exec(line);
    if (fence) {
      const marker = fence[1];
      const lang = (fence[2] || '').toLowerCase();
      const buf: string[] = [];
      i++;
      while (i < lines.length) {
        const close = FENCE_RE.exec(lines[i]);
        if (close && close[1] === marker) {
          i++;
          break;
        }
        buf.push(lines[i]);
        i++;
      }
      blocks.push({ type: 'code', lang, code: buf.join('\n') });
      continue;
    }

    // Heading
    const heading = HEADING_RE.exec(line);
    if (heading) {
      const level = Math.min(4, heading[1].length) as 1 | 2 | 3 | 4;
      blocks.push({ type: 'heading', level, text: heading[2] });
      i++;
      continue;
    }

    // Horizontal rule
    if (HR_RE.test(line)) {
      blocks.push({ type: 'hr' });
      i++;
      continue;
    }

    // Blockquote
    if (/^\s{0,3}>/.test(line)) {
      const buf: string[] = [];
      while (i < lines.length && /^\s{0,3}>/.test(lines[i])) {
        buf.push(lines[i].replace(/^\s{0,3}>\s?/, ''));
        i++;
      }
      blocks.push({ type: 'blockquote', text: buf.join('\n') });
      continue;
    }

    // Table
    if (isTableStart(lines, i)) {
      const header = splitTableRow(lines[i]);
      const align = parseTableAlign(lines[i + 1]);
      i += 2;
      const rows: string[][] = [];
      while (i < lines.length && lines[i].includes('|') && !/^\s*$/.test(lines[i])) {
        rows.push(splitTableRow(lines[i]));
        i++;
      }
      blocks.push({ type: 'table', header, align, rows });
      continue;
    }

    // List
    if (matchListItem(line)) {
      const { items, next } = parseList(lines, i);
      blocks.push({ type: 'list', items });
      i = next;
      continue;
    }

    // Paragraph
    const buf: string[] = [line];
    i++;
    while (i < lines.length && !startsBlock(lines, i)) {
      buf.push(lines[i]);
      i++;
    }
    blocks.push({ type: 'paragraph', text: buf.join('\n') });
  }

  return blocks;
}

/* ------------------------------------------------------------------ */
/* Inline parser                                                       */
/* ------------------------------------------------------------------ */

function safeHref(url: string): string | undefined {
  const u = url.trim();
  if (/^(https?:|mailto:)/i.test(u)) return u;
  if (/^(\/|#|\.\/|\.\.\/)/.test(u)) return u;
  return undefined;
}

function findClosing(text: string, from: number, delim: string, wordBoundary: boolean): number {
  let idx = from;
  while (idx <= text.length - delim.length) {
    const found = text.indexOf(delim, idx);
    if (found === -1) return -1;
    if (found === from) {
      idx = found + delim.length;
      continue;
    }
    if (wordBoundary && /[A-Za-z0-9]/.test(text[found + delim.length] ?? '')) {
      idx = found + delim.length;
      continue;
    }
    return found;
  }
  return -1;
}

function parseInline(text: string, keyPrefix: string): React.ReactNode[] {
  const nodes: React.ReactNode[] = [];
  let buffer = '';
  let i = 0;
  let n = 0;

  const flush = () => {
    if (buffer) {
      nodes.push(buffer);
      buffer = '';
    }
  };
  const nextKey = () => `${keyPrefix}-${n++}`;

  while (i < text.length) {
    const ch = text[i];

    // Backslash escape
    if (ch === '\\' && i + 1 < text.length && /[\\`*_{}\[\]()#+\-.!~|>]/.test(text[i + 1])) {
      buffer += text[i + 1];
      i += 2;
      continue;
    }

    // Inline code
    if (ch === '`') {
      let tickEnd = i;
      while (tickEnd < text.length && text[tickEnd] === '`') tickEnd++;
      const ticks = text.slice(i, tickEnd);
      const close = text.indexOf(ticks, tickEnd);
      if (close !== -1) {
        flush();
        nodes.push(
          <code key={nextKey()} className="siu-md-inline-code">
            {text.slice(tickEnd, close).trim()}
          </code>,
        );
        i = close + ticks.length;
        continue;
      }
    }

    // Link [label](href)
    if (ch === '[') {
      const m = /^\[([^\]]*)\]\(([^)\s]+)(?:\s+"[^"]*")?\)/.exec(text.slice(i));
      if (m) {
        flush();
        const href = safeHref(m[2]);
        const label = parseInline(m[1], nextKey());
        if (href) {
          nodes.push(
            <a
              key={nextKey()}
              className="siu-md-link"
              href={href}
              target="_blank"
              rel="noreferrer noopener"
            >
              {label}
            </a>,
          );
        } else {
          nodes.push(<span key={nextKey()}>{label}</span>);
        }
        i += m[0].length;
        continue;
      }
    }

    // Bold+italic ***
    if (text.startsWith('***', i)) {
      const close = findClosing(text, i + 3, '***', false);
      if (close !== -1) {
        flush();
        nodes.push(
          <strong key={nextKey()}>
            <em>{parseInline(text.slice(i + 3, close), nextKey())}</em>
          </strong>,
        );
        i = close + 3;
        continue;
      }
    }

    // Bold **
    if (text.startsWith('**', i)) {
      const close = findClosing(text, i + 2, '**', false);
      if (close !== -1) {
        flush();
        nodes.push(<strong key={nextKey()}>{parseInline(text.slice(i + 2, close), nextKey())}</strong>);
        i = close + 2;
        continue;
      }
    }

    // Bold __ (word-boundary aware)
    if (text.startsWith('__', i) && !(i > 0 && /[A-Za-z0-9]/.test(text[i - 1]))) {
      const close = findClosing(text, i + 2, '__', true);
      if (close !== -1) {
        flush();
        nodes.push(<strong key={nextKey()}>{parseInline(text.slice(i + 2, close), nextKey())}</strong>);
        i = close + 2;
        continue;
      }
    }

    // Strikethrough ~~
    if (text.startsWith('~~', i)) {
      const close = findClosing(text, i + 2, '~~', false);
      if (close !== -1) {
        flush();
        nodes.push(<del key={nextKey()}>{parseInline(text.slice(i + 2, close), nextKey())}</del>);
        i = close + 2;
        continue;
      }
    }

    // Italic *
    if (ch === '*' && text[i + 1] !== '*') {
      const close = findClosing(text, i + 1, '*', false);
      if (close !== -1 && !/\s/.test(text[i + 1] ?? '')) {
        flush();
        nodes.push(<em key={nextKey()}>{parseInline(text.slice(i + 1, close), nextKey())}</em>);
        i = close + 1;
        continue;
      }
    }

    // Italic _ (word-boundary aware)
    if (ch === '_' && text[i + 1] !== '_' && !(i > 0 && /[A-Za-z0-9]/.test(text[i - 1]))) {
      const close = findClosing(text, i + 1, '_', true);
      if (close !== -1 && !/\s/.test(text[i + 1] ?? '')) {
        flush();
        nodes.push(<em key={nextKey()}>{parseInline(text.slice(i + 1, close), nextKey())}</em>);
        i = close + 1;
        continue;
      }
    }

    // Bare URL
    if (ch === 'h' && /^https?:\/\//.test(text.slice(i))) {
      const m = /^https?:\/\/[^\s<]+[^\s<.,;:!?)"']/.exec(text.slice(i));
      if (m) {
        flush();
        nodes.push(
          <a
            key={nextKey()}
            className="siu-md-link"
            href={m[0]}
            target="_blank"
            rel="noreferrer noopener"
          >
            {m[0]}
          </a>,
        );
        i += m[0].length;
        continue;
      }
    }

    buffer += ch;
    i++;
  }

  flush();
  return nodes;
}

function renderInlineWithBreaks(text: string, keyPrefix: string): React.ReactNode[] {
  const lines = text.split('\n');
  const out: React.ReactNode[] = [];
  lines.forEach((line, idx) => {
    if (idx > 0) out.push(<br key={`${keyPrefix}-br-${idx}`} />);
    out.push(...parseInline(line, `${keyPrefix}-l${idx}`));
  });
  return out;
}

/* ------------------------------------------------------------------ */
/* React rendering                                                     */
/* ------------------------------------------------------------------ */

function renderList(items: ListItemNode[], keyPrefix: string): React.ReactNode {
  if (items.length === 0) return null;
  const first = items[0];
  const isTaskList = items.some((it) => it.checked !== undefined);
  const ordered = first.ordered && !isTaskList;
  const Tag = ordered ? 'ol' : 'ul';
  return (
    <Tag
      className={['siu-md-list', ordered ? 'siu-md-list--ordered' : 'siu-md-list--unordered', isTaskList ? 'siu-md-list--tasks' : '']
        .filter(Boolean)
        .join(' ')}
      start={ordered && first.number !== 1 ? first.number : undefined}
    >
      {items.map((item, idx) => {
        const isTask = item.checked !== undefined;
        const key = `${keyPrefix}-${idx}`;
        return (
          <li key={key} className={isTask ? 'siu-md-task-item' : 'siu-md-list-item'}>
            {isTask && (
              <span
                className={`siu-md-task-box ${item.checked ? 'is-checked' : ''}`}
                aria-hidden="true"
              >
                {item.checked && (
                  <svg viewBox="0 0 24 24" width="11" height="11" fill="none">
                    <path d="M5 12.5l4.2 4.2L19 7" stroke="currentColor" strokeWidth="2.6" strokeLinecap="round" strokeLinejoin="round" />
                  </svg>
                )}
              </span>
            )}
            <span className="siu-md-list-text">{renderInlineWithBreaks(item.text, key)}</span>
            {item.children.length > 0 && renderList(item.children, `${key}-sub`)}
          </li>
        );
      })}
    </Tag>
  );
}

function renderBlock(block: Block, idx: number): React.ReactNode {
  const key = `b${idx}`;
  switch (block.type) {
    case 'code':
      return <CodeBlock key={key} lang={block.lang} code={block.code} />;

    case 'heading': {
      const Tag = (`h${block.level}` as unknown) as 'h1' | 'h2' | 'h3' | 'h4';
      return (
        <Tag key={key} className={`siu-md-heading siu-md-h${block.level}`}>
          {parseInline(block.text, key)}
        </Tag>
      );
    }

    case 'hr':
      return <hr key={key} className="siu-md-hr" />;

    case 'blockquote':
      return (
        <blockquote key={key} className="siu-md-blockquote">
          {renderBlocks(parseBlocks(block.text), `${key}-q`)}
        </blockquote>
      );

    case 'list':
      return <React.Fragment key={key}>{renderList(block.items, key)}</React.Fragment>;

    case 'table':
      return (
        <div key={key} className="siu-md-table-wrap siu-scroll">
          <table className="siu-md-table">
            <thead>
              <tr>
                {block.header.map((cell, ci) => (
                  <th
                    key={ci}
                    style={{ textAlign: block.align[ci] ?? undefined }}
                  >
                    {parseInline(cell, `${key}-h${ci}`)}
                  </th>
                ))}
              </tr>
            </thead>
            <tbody>
              {block.rows.map((row, ri) => (
                <tr key={ri}>
                  {block.header.map((_, ci) => (
                    <td key={ci} style={{ textAlign: block.align[ci] ?? undefined }}>
                      {parseInline(row[ci] ?? '', `${key}-r${ri}c${ci}`)}
                    </td>
                  ))}
                </tr>
              ))}
            </tbody>
          </table>
        </div>
      );

    case 'paragraph':
    default:
      return (
        <p key={key} className="siu-md-p">
          {renderInlineWithBreaks(block.text, key)}
        </p>
      );
  }
}

function renderBlocks(blocks: Block[], prefix: string): React.ReactNode[] {
  return blocks.map((b, i) => {
    const node = renderBlock(b, i);
    if (!React.isValidElement(node)) return node;
    return React.cloneElement(node as React.ReactElement, { key: `${prefix}-${i}` });
  });
}

export function Markdown({ text, className }: MarkdownProps) {
  const blocks = React.useMemo(() => parseBlocks(text ?? ''), [text]);
  return (
    <div className={['siu-md', className ?? ''].filter(Boolean).join(' ')}>
      {renderBlocks(blocks, 'md')}
    </div>
  );
}

export default Markdown;
