// Lightweight, dependency-free syntax highlighter for the FileViewerModal.
// Produces token arrays (never HTML strings); the UI renders them as React
// text nodes so file contents can never inject markup or scripts.

export type CodeLanguage =
  | 'go'
  | 'ts'
  | 'tsx'
  | 'js'
  | 'jsx'
  | 'python'
  | 'rust'
  | 'json'
  | 'shell'
  | 'yaml'
  | 'text';

export type TokenKind =
  | 'plain'
  | 'keyword'
  | 'string'
  | 'comment'
  | 'number'
  | 'function'
  | 'type'
  | 'constant'
  | 'property'
  | 'variable'
  | 'operator'
  | 'punctuation'
  | 'tag'
  | 'attribute';

export interface CodeToken {
  kind: TokenKind;
  text: string;
}

export interface LexerState {
  blockComment?: boolean;
  stringDelim?: string | null;
}

export interface HighlightedLine {
  number: number;
  tokens: CodeToken[];
}

interface LangConfig {
  keywords: Set<string>;
  constants: Set<string>;
  types: Set<string>;
  lineComments: string[];
  blockComment: boolean;
  strings: string[];
  multiline: string[];
}

function words(list: string): Set<string> {
  return new Set(list.split(/\s+/).filter(Boolean));
}

const GO_KEYWORDS = words(
  'break default func interface select case defer go map struct chan else goto package switch const fallthrough if range type continue for import return var',
);
const GO_CONSTANTS = words('true false iota nil');
const GO_TYPES = words(
  'bool byte complex64 complex128 error float32 float64 int int8 int16 int32 int64 rune string uint uint8 uint16 uint32 uint64 uintptr any comparable',
);

const TS_KEYWORDS = words(
  'break case catch class const continue debugger default delete do else enum export extends finally for function if import in instanceof let new return super switch this throw try typeof var void while with as implements interface package private protected public static yield async await of from type namespace declare abstract readonly keyof infer is asserts satisfies override accessor get set',
);
const TS_CONSTANTS = words('true false null undefined NaN Infinity');
const TS_TYPES = words(
  'string number boolean any unknown never void object symbol bigint Array Promise Record Partial Required Pick Omit Readonly React JSX Element HTMLElement',
);

const PY_KEYWORDS = words(
  'False None True and as assert async await break class continue def del elif else except finally for from global if import in is lambda nonlocal not or pass raise return try while with yield match case',
);
const PY_CONSTANTS = words('True False None Ellipsis NotImplemented');
const PY_TYPES = words(
  'int float complex str bool list dict tuple set frozenset bytes bytearray object type range print len open',
);

const RUST_KEYWORDS = words(
  'as break const continue crate else enum extern false fn for if impl in let loop match mod move mut pub ref return self Self static struct super trait true type unsafe use where while async await dyn',
);
const RUST_CONSTANTS = words('true false');
const RUST_TYPES = words(
  'i8 i16 i32 i64 i128 isize u8 u16 u32 u64 u128 usize f32 f64 bool char str String Vec Option Result Box Rc Arc HashMap HashSet',
);

const JSON_CONSTANTS = words('true false null');

const SHELL_KEYWORDS = words(
  'if then else elif fi for while do done case esac function in select until time coproc return exit export local readonly declare typeset unset shift source alias echo cd pwd set trap eval exec test',
);
const SHELL_CONSTANTS = words('true false');

const YAML_CONSTANTS = words('true false null yes no on off ~');

const TEXT_CONFIG: LangConfig = {
  keywords: new Set(),
  constants: new Set(),
  types: new Set(),
  lineComments: [],
  blockComment: false,
  strings: [],
  multiline: [],
};

const CONFIGS: Record<CodeLanguage, LangConfig> = {
  go: {
    keywords: GO_KEYWORDS,
    constants: GO_CONSTANTS,
    types: GO_TYPES,
    lineComments: ['//'],
    blockComment: true,
    strings: ['"', "'"],
    multiline: ['`'],
  },
  ts: {
    keywords: TS_KEYWORDS,
    constants: TS_CONSTANTS,
    types: TS_TYPES,
    lineComments: ['//'],
    blockComment: true,
    strings: ['"', "'"],
    multiline: ['`'],
  },
  tsx: {
    keywords: TS_KEYWORDS,
    constants: TS_CONSTANTS,
    types: TS_TYPES,
    lineComments: ['//'],
    blockComment: true,
    strings: ['"', "'"],
    multiline: ['`'],
  },
  js: {
    keywords: TS_KEYWORDS,
    constants: TS_CONSTANTS,
    types: TS_TYPES,
    lineComments: ['//'],
    blockComment: true,
    strings: ['"', "'"],
    multiline: ['`'],
  },
  jsx: {
    keywords: TS_KEYWORDS,
    constants: TS_CONSTANTS,
    types: TS_TYPES,
    lineComments: ['//'],
    blockComment: true,
    strings: ['"', "'"],
    multiline: ['`'],
  },
  python: {
    keywords: PY_KEYWORDS,
    constants: PY_CONSTANTS,
    types: PY_TYPES,
    lineComments: ['#'],
    blockComment: false,
    strings: ['"', "'"],
    multiline: ['"""', "'''"],
  },
  rust: {
    keywords: RUST_KEYWORDS,
    constants: RUST_CONSTANTS,
    types: RUST_TYPES,
    lineComments: ['//'],
    blockComment: true,
    strings: ['"'],
    multiline: [],
  },
  json: {
    keywords: new Set(),
    constants: JSON_CONSTANTS,
    types: new Set(),
    lineComments: [],
    blockComment: false,
    strings: ['"'],
    multiline: [],
  },
  shell: {
    keywords: SHELL_KEYWORDS,
    constants: SHELL_CONSTANTS,
    types: new Set(),
    lineComments: ['#'],
    blockComment: false,
    strings: ['"', "'"],
    multiline: [],
  },
  yaml: {
    keywords: new Set(),
    constants: YAML_CONSTANTS,
    types: new Set(),
    lineComments: ['#'],
    blockComment: false,
    strings: ['"', "'"],
    multiline: [],
  },
  text: TEXT_CONFIG,
};

/** Infer a language from a file path / filename. */
export function detectLanguage(filePath: string): CodeLanguage {
  const clean = String(filePath || '').toLowerCase().split(/[?#]/)[0];
  const base = clean.split(/[\\/]/).pop() || '';
  if (base === '.bashrc' || base === '.zshrc' || base === '.profile') return 'shell';
  if (base === 'dockerfile' || base === 'makefile') return 'shell';
  const dot = base.lastIndexOf('.');
  const ext = dot >= 0 ? base.slice(dot + 1) : '';
  switch (ext) {
    case 'go':
      return 'go';
    case 'ts':
      return 'ts';
    case 'tsx':
      return 'tsx';
    case 'js':
    case 'mjs':
    case 'cjs':
      return 'js';
    case 'jsx':
      return 'jsx';
    case 'py':
    case 'pyw':
      return 'python';
    case 'rs':
      return 'rust';
    case 'json':
    case 'jsonc':
      return 'json';
    case 'sh':
    case 'bash':
    case 'zsh':
    case 'fish':
      return 'shell';
    case 'yml':
    case 'yaml':
      return 'yaml';
    default:
      return 'text';
  }
}

function isIdentStart(ch: string): boolean {
  if (!ch) return false;
  const code = ch.charCodeAt(0);
  return (
    (code >= 65 && code <= 90) ||
    (code >= 97 && code <= 122) ||
    ch === '_' ||
    ch === '$' ||
    code >= 0x00c0
  );
}

function isIdentPart(ch: string): boolean {
  if (!ch) return false;
  const code = ch.charCodeAt(0);
  return isIdentStart(ch) || (code >= 48 && code <= 57);
}

function isDigit(ch: string): boolean {
  if (!ch) return false;
  const code = ch.charCodeAt(0);
  return code >= 48 && code <= 57;
}

const OPERATOR_CHARS = '+-*/%=!<>|&^~?:';
const PUNCTUATION_CHARS = '(){}[],;.';

function findStringEnd(
  line: string,
  from: number,
  delim: string,
  allowEscape: boolean,
): number {
  let i = from;
  while (i < line.length) {
    if (allowEscape && line[i] === '\\') {
      i += 2;
      continue;
    }
    if (line.startsWith(delim, i)) return i + delim.length;
    i++;
  }
  return -1;
}

function scanNumber(line: string, start: number): number {
  const match = /^(?:0[xX][0-9a-fA-F_]+|0[bB][01_]+|0[oO][0-7_]+|(?:\d[\d_]*\.?[\d_]*|\.\d[\d_]*)(?:[eE][+-]?\d+)?[a-zA-Z]*)/.exec(
    line.slice(start),
  );
  return match ? start + match[0].length : start + 1;
}

function classifyWord(
  word: string,
  cfg: LangConfig,
  rest: string,
  line: string,
  start: number,
  lang: CodeLanguage,
): TokenKind {
  if (cfg.keywords.has(word)) return 'keyword';
  if (cfg.constants.has(word)) return 'constant';
  if (cfg.types.has(word)) return 'type';
  if (/^\s*\(/.test(rest)) return 'function';

  if (lang === 'tsx' || lang === 'jsx') {
    const before = line.slice(0, start).trimEnd();
    if (before.endsWith('<') || before.endsWith('</')) return 'tag';
    if (/^\s*=/.test(rest) && /<[A-Za-z][^>]*$/.test(before)) return 'attribute';
  }
  if (/^[A-Z]/.test(word)) return 'type';
  return 'plain';
}

/**
 * Tokenize a single line, carrying multi-line comment / string state across
 * calls. The returned tokens always reconstruct the input line exactly.
 */
export function tokenizeLine(
  line: string,
  language: CodeLanguage,
  initialState: LexerState = {},
): { tokens: CodeToken[]; state: LexerState } {
  const lang: CodeLanguage = CONFIGS[language] ? language : 'text';
  const cfg = CONFIGS[lang];
  const st: LexerState = {
    blockComment: !!initialState.blockComment,
    stringDelim: initialState.stringDelim ?? null,
  };
  const tokens: CodeToken[] = [];

  const push = (kind: TokenKind, text: string) => {
    if (!text) return;
    const last = tokens[tokens.length - 1];
    if (last && last.kind === kind) {
      last.text += text;
    } else {
      tokens.push({ kind, text });
    }
  };

  const delimiters = [...cfg.multiline, ...cfg.strings].sort(
    (a, b) => b.length - a.length,
  );

  let i = 0;
  let yamlKeyChecked = lang !== 'yaml';

  while (i < line.length) {
    // YAML mapping key at the start of a line (including "- key:" sequences).
    if (!yamlKeyChecked && i === 0) {
      yamlKeyChecked = true;
      const m = /^(\s*(?:-\s+)?)([^\s:#][^:#]*?)(\s*:)(?=\s|$)/.exec(line);
      if (m) {
        push('plain', m[1]);
        push('property', m[2]);
        push('punctuation', m[3]);
        i = m[0].length;
        continue;
      }
    }

    if (st.blockComment) {
      const end = line.indexOf('*/', i);
      if (end === -1) {
        push('comment', line.slice(i));
        i = line.length;
      } else {
        push('comment', line.slice(i, end + 2));
        i = end + 2;
        st.blockComment = false;
      }
      continue;
    }

    if (st.stringDelim) {
      const delim = st.stringDelim;
      const allowEscape = !(lang === 'go' && delim === '`');
      const end = findStringEnd(line, i, delim, allowEscape);
      if (end === -1) {
        push('string', line.slice(i));
        i = line.length;
      } else {
        push('string', line.slice(i, end));
        i = end;
        st.stringDelim = null;
      }
      continue;
    }

    const ch = line[i];
    const two = line.slice(i, i + 2);

    // Block comments
    if (cfg.blockComment && two === '/*') {
      const end = line.indexOf('*/', i + 2);
      if (end === -1) {
        push('comment', line.slice(i));
        st.blockComment = true;
        i = line.length;
      } else {
        push('comment', line.slice(i, end + 2));
        i = end + 2;
      }
      continue;
    }

    // Line comments
    if (two === '//' && cfg.lineComments.includes('//')) {
      push('comment', line.slice(i));
      i = line.length;
      continue;
    }
    if (ch === '#' && cfg.lineComments.includes('#')) {
      const prev = i > 0 ? line[i - 1] : '';
      const startsComment =
        lang === 'python' ||
        i === 0 ||
        /\s/.test(prev) ||
        (lang === 'shell' && /[;&|(]/.test(prev));
      if (startsComment) {
        push('comment', line.slice(i));
        i = line.length;
        continue;
      }
    }

    // Strings / multi-line strings
    let matchedDelim = '';
    for (const delim of delimiters) {
      if (delim && line.startsWith(delim, i)) {
        matchedDelim = delim;
        break;
      }
    }
    if (matchedDelim) {
      const allowEscape = !(lang === 'go' && matchedDelim === '`');
      const end = findStringEnd(line, i + matchedDelim.length, matchedDelim, allowEscape);
      if (end === -1) {
        const isMultiline = cfg.multiline.includes(matchedDelim);
        if (isMultiline) st.stringDelim = matchedDelim;
        push('string', line.slice(i));
        i = line.length;
      } else {
        const text = line.slice(i, end);
        const rest = line.slice(end);
        const kind: TokenKind =
          lang === 'json' && /^\s*:/.test(rest) ? 'property' : 'string';
        push(kind, text);
        i = end;
      }
      continue;
    }

    // Shell variables
    if (lang === 'shell' && ch === '$') {
      const m = /^\$(?:\{[^}]*\}|[A-Za-z_][A-Za-z0-9_]*|[0-9@#?$!*-])/.exec(line.slice(i));
      if (m) {
        push('variable', m[0]);
        i += m[0].length;
        continue;
      }
    }

    // Numbers
    if (isDigit(ch) || (ch === '.' && isDigit(line[i + 1]))) {
      const end = scanNumber(line, i);
      push('number', line.slice(i, end));
      i = end;
      continue;
    }

    // Identifiers / keywords / functions / types
    if (isIdentStart(ch)) {
      let end = i + 1;
      while (end < line.length && isIdentPart(line[end])) end++;
      const word = line.slice(i, end);
      const rest = line.slice(end);
      const kind = classifyWord(word, cfg, rest, line, i, lang);
      push(kind, word);
      i = end;
      continue;
    }

    // Operators
    if (OPERATOR_CHARS.includes(ch)) {
      push('operator', ch);
      i++;
      continue;
    }

    // Punctuation
    if (PUNCTUATION_CHARS.includes(ch)) {
      push('punctuation', ch);
      i++;
      continue;
    }

    // Whitespace and everything else (including CJK and emoji) as plain text.
    let end = i + 1;
    while (
      end < line.length &&
      !isIdentStart(line[end]) &&
      !isDigit(line[end]) &&
      !OPERATOR_CHARS.includes(line[end]) &&
      !PUNCTUATION_CHARS.includes(line[end]) &&
      line[end] !== '"' &&
      line[end] !== "'" &&
      line[end] !== '`' &&
      line[end] !== '#'
    ) {
      end++;
    }
    push('plain', line.slice(i, end));
    i = end;
  }

  return { tokens, state: st };
}

/**
 * Highlight a whole file. Always returns at least one line, and
 * `highlightCode(code, lang).length === code.split('\n').length`.
 */
export function highlightCode(code: string, language: CodeLanguage): HighlightedLine[] {
  const src = typeof code === 'string' ? code : '';
  const lang: CodeLanguage = CONFIGS[language] ? language : 'text';
  const rawLines = src.split('\n');
  let state: LexerState = {};
  const result: HighlightedLine[] = [];
  for (let i = 0; i < rawLines.length; i++) {
    const res = tokenizeLine(rawLines[i], lang, state);
    state = res.state;
    result.push({ number: i + 1, tokens: res.tokens });
  }
  return result;
}

/** Convenience wrapper: detect language from path, then highlight. */
export function highlightCodeForPath(code: string, filePath: string): HighlightedLine[] {
  return highlightCode(code, detectLanguage(filePath));
}

/** Reconstruct plain text from a token list (used by tests / copy helpers). */
export function tokensToText(tokens: CodeToken[]): string {
  return tokens.map((t) => t.text).join('');
}

/** Escape HTML special characters. The UI uses React text nodes, never innerHTML. */
export function escapeHtml(text: string): string {
  return String(text)
    .replace(/&/g, '&amp;')
    .replace(/</g, '&lt;')
    .replace(/>/g, '&gt;')
    .replace(/"/g, '&quot;')
    .replace(/'/g, '&#39;');
}
