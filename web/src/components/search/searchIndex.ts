import type { ChatMessage, ContentPart } from '../../api/types';

export interface HighlightRange {
  start: number;
  end: number;
}

export interface SearchablePart {
  field: 'text' | 'tool.summary' | 'tool.result';
  text: string;
}

export interface CombinedSearchText {
  text: string;
  parts: SearchablePart[];
  offsets: Array<{
    start: number;
    end: number;
    field: SearchablePart['field'];
  }>;
}

export interface SnippetResult {
  snippet: string;
  highlights: HighlightRange[];
  prefixEllipsis: boolean;
  suffixEllipsis: boolean;
}

export interface SearchMessagesLocalOptions {
  /** Number of characters kept before and after the first match. Default 50. */
  contextChars?: number;
  /** Maximum number of message hits returned. Default unlimited. */
  maxResults?: number;
  projectId?: string;
  threadId?: string;
  projectName?: string;
  title?: string;
}

export interface LocalSearchHit {
  messageId: string;
  role: ChatMessage['role'];
  authorLabel?: string;
  agent?: string;
  timestamp: string;
  snippet: string;
  highlights: HighlightRange[];
  prefixEllipsis: boolean;
  suffixEllipsis: boolean;
  matchCount: number;
  matchedFields: SearchablePart['field'][];
  projectId?: string;
  threadId?: string;
  projectName?: string;
  title?: string;
  message: ChatMessage;
}

function escapeRegExp(value: string): string {
  return value.replace(/[.*+?^${}()|[\]\\]/g, '\\$&');
}

/**
 * Returns non-overlapping, sorted, case-insensitive substring ranges for `query` in `text`.
 */
export function findHighlightRanges(text: string, query: string): HighlightRange[] {
  const needle = query.trim();
  if (!needle || !text) return [];

  const pattern = new RegExp(escapeRegExp(needle), 'gi');
  const ranges: HighlightRange[] = [];
  let match: RegExpExecArray | null;

  while ((match = pattern.exec(text)) !== null) {
    const start = match.index;
    const end = start + match[0].length;
    if (end > start) {
      ranges.push({ start, end });
    }
    if (pattern.lastIndex <= start) {
      pattern.lastIndex = start + 1;
    }
  }

  return ranges;
}

/**
 * Extracts only the searchable content from a message:
 * text parts, tool.summary and tool.result.
 */
export function extractSearchableParts(parts: ContentPart[]): SearchablePart[] {
  if (!Array.isArray(parts)) return [];
  const result: SearchablePart[] = [];

  for (const part of parts) {
    if (!part || typeof part !== 'object') continue;

    if (part.type === 'text') {
      if (typeof part.text === 'string' && part.text.length > 0) {
        result.push({ field: 'text', text: part.text });
      }
      continue;
    }

    if (part.type === 'tool') {
      const tool = part.tool;
      if (!tool) continue;
      if (typeof tool.summary === 'string' && tool.summary.length > 0) {
        result.push({ field: 'tool.summary', text: tool.summary });
      }
      if (typeof tool.result === 'string' && tool.result.length > 0) {
        result.push({ field: 'tool.result', text: tool.result });
      }
    }
  }

  return result;
}

/**
 * Concatenates all searchable parts of a message with a single space so a query
 * can match inside any part (or even across a text/tool boundary).
 */
export function buildCombinedSearchText(parts: ContentPart[]): CombinedSearchText {
  const searchableParts = extractSearchableParts(parts);
  let text = '';
  const offsets: CombinedSearchText['offsets'] = [];

  searchableParts.forEach((part, index) => {
    if (index > 0) text += ' ';
    const start = text.length;
    text += part.text;
    offsets.push({ start, end: text.length, field: part.field });
  });

  return { text, parts: searchableParts, offsets };
}

/** Plain searchable text of a message (used for context previews). */
export function getMessageText(message: ChatMessage): string {
  if (!message || !Array.isArray(message.parts)) return '';
  return buildCombinedSearchText(message.parts).text;
}

function normalizeRanges(ranges: HighlightRange[]): HighlightRange[] {
  const sorted = ranges
    .filter((range) => Number.isFinite(range.start) && Number.isFinite(range.end) && range.end > range.start)
    .map((range) => ({ start: Math.floor(range.start), end: Math.floor(range.end) }))
    .sort((a, b) => a.start - b.start || a.end - b.end);

  const merged: HighlightRange[] = [];
  for (const range of sorted) {
    const last = merged[merged.length - 1];
    if (last && range.start < last.end) {
      last.end = Math.max(last.end, range.end);
    } else {
      merged.push({ ...range });
    }
  }
  return merged;
}

/**
 * Builds a bounded snippet around a match and clamps highlight ranges to the
 * snippet's coordinates. Never slices outside [0, text.length].
 */
export function buildSnippet(
  text: string,
  matchStart: number,
  matchEnd: number,
  contextChars = 50,
  matches?: HighlightRange[],
): SnippetResult {
  const length = text.length;
  const context = Math.max(0, Math.floor(contextChars));
  const safeStart = Math.max(0, Math.min(length, Math.floor(matchStart)));
  const safeEnd = Math.max(safeStart, Math.min(length, Math.floor(matchEnd)));
  const start = Math.max(0, safeStart - context);
  const end = Math.min(length, safeEnd + context);
  const snippet = text.slice(start, end);

  const sourceMatches = matches && matches.length > 0 ? matches : [{ start: safeStart, end: safeEnd }];
  const highlights: HighlightRange[] = [];

  for (const match of sourceMatches) {
    if (match.end <= start || match.start >= end) continue;
    const clampedStart = Math.max(match.start, start) - start;
    const clampedEnd = Math.min(match.end, end) - start;
    if (clampedEnd > clampedStart) {
      highlights.push({ start: clampedStart, end: clampedEnd });
    }
  }

  return {
    snippet,
    highlights: normalizeRanges(highlights),
    prefixEllipsis: start > 0,
    suffixEllipsis: end < length,
  };
}

/**
 * Pure client-side message search over ChatMessage[]. Searches message.parts
 * text, tool.summary and tool.result using case-insensitive substring matching.
 */
export function searchMessagesLocal(
  messages: ChatMessage[],
  query: string,
  opts: SearchMessagesLocalOptions = {},
): LocalSearchHit[] {
  const needle = query.trim();
  if (!needle || !Array.isArray(messages)) return [];

  const contextChars = opts.contextChars ?? 50;
  const maxResults = opts.maxResults ?? Number.POSITIVE_INFINITY;
  if (maxResults <= 0) return [];

  const hits: LocalSearchHit[] = [];

  for (const message of messages) {
    if (!message || !Array.isArray(message.parts)) continue;

    const combined = buildCombinedSearchText(message.parts);
    if (!combined.text) continue;

    const matches = findHighlightRanges(combined.text, needle);
    if (matches.length === 0) continue;

    const first = matches[0];
    const snippet = buildSnippet(combined.text, first.start, first.end, contextChars, matches);

    const matchedFields: SearchablePart['field'][] = [];
    for (const match of matches) {
      for (const offset of combined.offsets) {
        if (match.start < offset.end && match.end > offset.start) {
          if (!matchedFields.includes(offset.field)) matchedFields.push(offset.field);
        }
      }
    }

    hits.push({
      messageId: message.id,
      role: message.role,
      authorLabel: message.authorLabel,
      agent: message.agent,
      timestamp: message.createdAt,
      snippet: snippet.snippet,
      highlights: snippet.highlights,
      prefixEllipsis: snippet.prefixEllipsis,
      suffixEllipsis: snippet.suffixEllipsis,
      matchCount: matches.length,
      matchedFields,
      projectId: opts.projectId,
      threadId: opts.threadId,
      projectName: opts.projectName,
      title: opts.title,
      message,
    });

    if (hits.length >= maxResults) break;
  }

  return hits;
}
