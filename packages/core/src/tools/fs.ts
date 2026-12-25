import { tool } from 'ai';
import { z } from 'zod';
import { withResultLimit } from '../spillover.js';
import { executeBashCommand } from './bash.js';
import { intent, resolveContext, type FsToolOptions } from './shared.js';

const DEFAULT_READ_LINES = 300;
const MAX_READ_CHARS = 50_000;
/** Longer lines are minified or generated; one of them must not use up the whole read. */
const MAX_LINE_CHARS = 2000;

const thenRun = z
  .string()
  .optional()
  .describe(
    'Optional bash command to execute immediately after writing (e.g. build, test, run). Fuses write and verification into a single step.'
  );

async function withThenRun(
  written: string,
  command: string | undefined,
  options: FsToolOptions
): Promise<string> {
  if (!command) return written;
  return `${written}\n\n[then_run: ${command}]\n${await executeBashCommand(command, options)}`;
}

export function createReadFileTool(options: FsToolOptions = {}) {
  return withResultLimit(
    tool({
      description:
        'Read the contents of a text file within the workspace, with line numbers. When there is more, the last line says which offset to continue from.',
      parameters: z.object({
        description: intent,
        path: z.string().describe('Relative or absolute file path to read'),
        offset: z.number().optional().default(1).describe('1-based starting line number (default: 1)'),
        limit: z
          .number()
          .optional()
          .default(DEFAULT_READ_LINES)
          .describe(`Maximum number of lines to read (default: ${DEFAULT_READ_LINES})`)
      }),
      execute: async ({ path: targetPath, offset, limit }) => {
        try {
          const content = await resolveContext(options).readFile({ path: targetPath });
          if (content.includes('\0')) return `[${targetPath} is a binary file]`;

          const lines = content.split(/\r?\n/);
          // The line break that ends the file does not start another line.
          if (lines.length > 1 && lines.at(-1) === '') lines.pop();
          const start = Math.max(1, Math.floor(offset || 1));
          if (start > lines.length) {
            return `[${targetPath} has ${lines.length} lines; offset ${start} is past the end]`;
          }

          const wanted = lines.slice(start - 1, start - 1 + Math.max(1, Math.floor(limit || 1)));
          const shown: string[] = [];
          let size = 0;
          for (const line of wanted) {
            const text =
              line.length > MAX_LINE_CHARS
                ? `${line.slice(0, MAX_LINE_CHARS)}… [line cut, ${line.length} chars]`
                : line;
            const row = `${start + shown.length}: ${text}`;
            if (shown.length && size + row.length > MAX_READ_CHARS) break;
            shown.push(row);
            size += row.length + 1;
          }

          const next = start + shown.length;
          if (next <= lines.length) {
            shown.push(`[Lines ${start}-${next - 1} of ${lines.length}. Continue with offset=${next}.]`);
          }
          return shown.join('\n');
        } catch (err: unknown) {
          const message = err instanceof Error ? err.message : String(err);
          return `[Error reading file ${targetPath}: ${message}]`;
        }
      }
    }),
    MAX_READ_CHARS + 5000
  );
}

export function createWriteFileTool(options: FsToolOptions = {}) {
  return withResultLimit(
    tool({
      description:
        'Write or overwrite text content to a specified file within the workspace, optionally executing a follow-up bash command. Use edit_file to change part of an existing file.',
      parameters: z.object({
        description: intent,
        path: z.string().describe('Relative or absolute file path to write to'),
        content: z.string().describe('Text content to write to the file'),
        then_run: thenRun
      }),
      execute: async ({ path: targetPath, content, then_run }) => {
        let bytesWritten: number;
        try {
          const result = await resolveContext(options).writeFile({ path: targetPath, content });
          bytesWritten = result.bytesWritten;
        } catch (err: unknown) {
          const message = err instanceof Error ? err.message : String(err);
          return `[Error writing file ${targetPath}: ${message}]`;
        }
        return withThenRun(
          `Successfully wrote ${bytesWritten} bytes to ${targetPath}`,
          then_run,
          options
        );
      }
    }),
    32_000
  );
}

export interface TextEdit {
  old_text: string;
  new_text: string;
}

/**
 * Replace each `old_text` in `content`. Every one is matched against the original,
 * must occur exactly once and must not overlap another. Only line endings are
 * forgiven: the model never sees CRLF, so the file's own endings are kept.
 */
export function applyEdits(content: string, edits: TextEdit[]): { content: string; lines: number[] } {
  const matches = edits.map(({ old_text, new_text }, index) => {
    const label = edits.length > 1 ? `edits[${index}].old_text` : 'old_text';
    if (!old_text) throw new Error(`${label} is empty. Use write_file to create a file.`);
    const pattern = new RegExp(
      old_text
        .replace(/[.*+?^${}()|[\]\\]/g, '\\$&')
        .replace(/\r?\n/g, '\\r?\\n'),
      'g'
    );
    const found = pattern.exec(content);
    if (!found) {
      throw new Error(`${label} was not found. It must match the file exactly, including whitespace.`);
    }
    // Step one character, so an occurrence overlapping the first counts too.
    pattern.lastIndex = found.index + 1;
    if (pattern.exec(content)) {
      throw new Error(`${label} occurs more than once. Include more surrounding lines to make it unique.`);
    }
    const crlf = (found[0].includes('\n') ? found[0] : content).includes('\r\n');
    const text = new_text.replace(/\r?\n/g, crlf ? '\r\n' : '\n');
    return { index, start: found.index, end: found.index + found[0].length, text };
  });

  matches.sort((a, b) => a.start - b.start);
  let result = '';
  let position = 0;
  const lines: number[] = [];
  for (const [i, match] of matches.entries()) {
    if (match.start < position) {
      throw new Error(`edits[${matches[i - 1].index}] and edits[${match.index}] overlap. Merge them into one.`);
    }
    result += content.slice(position, match.start);
    lines.push(result.split('\n').length);
    result += match.text;
    position = match.end;
  }
  result += content.slice(position);
  if (result === content) throw new Error('The edit changes nothing.');
  return { content: result, lines };
}

export function createEditFileTool(options: FsToolOptions = {}) {
  return withResultLimit(
    tool({
      description:
        'Change parts of an existing file by replacing exact text. Each old_text must occur exactly once in the file. Put several changes to one file in a single call.',
      parameters: z.object({
        description: intent,
        path: z.string().describe('Relative or absolute path of the file to edit'),
        edits: z
          .array(
            z.object({
              old_text: z
                .string()
                .describe('Exact text to replace, without the line numbers read_file adds. As short as is still unique.'),
              new_text: z.string().describe('Text to put in its place')
            })
          )
          .min(1)
          .describe('Replacements, each matched against the original file. They must not overlap.'),
        then_run: thenRun
      }),
      execute: async ({ path: targetPath, edits, then_run }) => {
        const context = resolveContext(options);
        const original = await context.readFile({ path: targetPath });
        // Bytes that did not decode would be written back as U+FFFD, across the whole file.
        if (original.includes('\uFFFD') || original.includes('\0')) {
          throw new Error(`${targetPath} is not UTF-8 text, so editing it here would damage it.`);
        }
        const { content, lines } = applyEdits(original, edits);
        await context.writeFile({ path: targetPath, content });
        return withThenRun(
          `Edited ${targetPath}: ${lines.length} replacement(s) at line ${lines.join(', ')}`,
          then_run,
          options
        );
      }
    }),
    32_000
  );
}
