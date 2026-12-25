import { createInterface } from 'node:readline';
import { stdin, stdout } from 'node:process';
import { Readable } from 'node:stream';
import { stripVTControlCharacters } from 'node:util';
import { resolveLanguage } from './language.js';

/** Follow the server's active session without constructing a local AgentRunner. */
export async function startRemote() {
  const url = URL.parse(process.env.SUPERIU_CUSTOM_URL ?? '');
  let token = process.env.SUPERIU_CUSTOM_TOKEN?.trim() ?? '';
  if (!url || url.protocol !== 'https:' || url.username || url.password || url.pathname !== '/' ||
      url.search || url.hash) {
    throw new Error('Set SUPERIU_CUSTOM_URL to the HTTPS origin of the SuperIU service.');
  }
  const base = `${url.origin}/api/`;
  if (/^[A-Za-z0-9_-]{32}$/.test(token)) {
    const pair = await fetch(base + 'pair', {
      method: 'POST', redirect: 'error', headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({ code: token, label: 'Terminal' })
    });
    if (!pair.ok) throw new Error(`Pairing failed (HTTP ${pair.status}).`);
    token = /^superiu_pair=([a-f0-9]{64});/.exec(pair.headers.get('set-cookie') ?? '')?.[1] ?? '';
  }
  if (!/^[a-f0-9]{64}$/i.test(token)) throw new Error('Set SUPERIU_CUSTOM_TOKEN to a pairing code or device key.');

  async function request(path: string, body?: object) {
    const response = await fetch(base + path, {
      method: body ? 'POST' : 'GET', redirect: 'error',
      headers: { Authorization: `Bearer ${token}`, 'Content-Type': 'application/json' },
      body: body && JSON.stringify(body)
    });
    if (!response.ok) {
      const detail = await response.json().catch(() => null) as { error?: string } | null;
      throw new Error(stripVTControlCharacters(detail?.error || `SuperIU HTTP ${response.status}`));
    }
    return response;
  }
  const status = async () => await (await request('status')).json() as {
    sessionId: string; activeTurn?: { turnId: string }
  };
  let session = (await status()).sessionId;
  const input = createInterface({ input: stdin, output: stdout });
  if (stdin.isTTY) console.log(`${url.host} · ${session}  /load main  /messages  /watch  /feature  /exit`);
  if (stdin.isTTY) input.prompt();
  try {
    for await (const line of input) {
      const prompt = line.trim();
      if (prompt === '/exit') break;
      if (/^\/feature(?:\s|$)/.test(prompt)) {
        try {
          const response = await request('features', { command: prompt, language: resolveLanguage() });
          const result = await response.json() as { text: string; actions?: string[] };
          console.log(stripVTControlCharacters([result.text, ...result.actions ?? []].join('\n')));
        } catch (err) {
          if (!stdin.isTTY) throw err;
          console.error((err as Error).message);
        }
      } else if (prompt === '/messages' || prompt === '/load main') {
        type Messages = { role: string; content: string }[];
        let messages: Messages;
        if (prompt === '/load main') {
          const response = await request('sessions/load', { sessionIdOrPath: 'main' });
          const snapshot = await response.json() as { status: { sessionId: string }; messages: Messages };
          session = snapshot.status.sessionId;
          messages = snapshot.messages;
        } else {
          const current = (await status()).sessionId;
          messages = await (await request(`messages?expectedSessionId=${encodeURIComponent(current)}`)).json() as Messages;
          session = current;
        }
        for (const m of messages) console.log(stripVTControlCharacters(`${m.role} > ${m.content}`));
      } else if (prompt) {
        const current = await status();
        if (prompt === '/watch' && !current.activeTurn) {
          console.log('Idle');
        } else if (prompt !== '/watch' && (current.sessionId !== session || current.activeTurn)) {
          throw new Error('Session changed or busy. Check /messages or /watch before sending.');
        } else {
          const stream = current.activeTurn
            ? await request(`chat/stream?turnId=${encodeURIComponent(current.activeTurn.turnId)}`)
            : await request('chat', { prompt, expectedSessionId: session });
          const lines = createInterface({ input: Readable.fromWeb(stream.body!) });
          let done = false;
          for await (const row of lines) {
            if (!row.startsWith('data:')) continue;
            const frame = JSON.parse(row.slice(5));
            if (frame.type === 'chunk') stdout.write(stripVTControlCharacters(frame.text));
            if (frame.type === 'approval_request') console.log(`\n${frame.name === 'ask' ? 'Question' : 'Approval'} pending on phone or desktop.`);
            if (frame.type === 'error') throw new Error(stripVTControlCharacters(frame.message));
            if (frame.type === 'done') done = true;
          }
          if (!done) throw new Error('Stream disconnected. Check /messages before retrying.');
          stdout.write('\n');
        }
      }
      if (stdin.isTTY) input.prompt();
    }
  } finally {
    input.close();
  }
}
