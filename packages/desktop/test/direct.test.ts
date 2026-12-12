import { describe, expect, it, vi } from 'vitest';
import { connectDirect, directService } from '../src/direct.js';

const url = 'https://chat.example.org:7443';
const code = 'abcdEFG_12345678-abcdefghijklmno';
const link = `${url}/auth/connect/${code}?label=Desktop#fragment`;

describe('direct desktop connections', () => {
  it('accepts a pairing link in either field without navigating to it', () => {
    expect(directService({ url: link })).toEqual({ url, token: code });
    expect(directService({ url: url + '/?from=web', token: link })).toEqual({ url, token: code });
  });

  it.each([
    { url: 'file:///tmp/index.html' },
    { url: 'https://user:pass@chat.example.org' },
    { url: 'http://chat.example.org', token: code },
    { url: 'https://chat.example.org', token: link },
    { url, token: `${url}/auth/connect/` }
  ])('rejects an unsafe or mismatched input %#', input => {
    expect(() => directService(input)).toThrow();
  });

  it.each([
    [code, { code }],
    ['AB'.repeat(32), { key: 'ab'.repeat(32) }]
  ] as const)('pairs before checking access to the conversation %#', async (token, credential) => {
    const request = vi.fn()
      .mockResolvedValueOnce(Response.json({ ok: true }))
      .mockResolvedValueOnce(Response.json({ sessionId: 'main' }));
    await connectDirect({ url, token }, request);
    expect(request).toHaveBeenNthCalledWith(1, `${url}/api/pair`, expect.objectContaining({
      method: 'POST', redirect: 'error', credentials: 'include',
      body: JSON.stringify({ ...credential, label: 'SuperIU Desktop' })
    }));
    expect(request).toHaveBeenNthCalledWith(2, `${url}/api/status`, expect.objectContaining({
      credentials: 'include', cache: 'no-store', redirect: 'error'
    }));
  });

  it('rejects a revoked session without replaying a pairing request', async () => {
    const request = vi.fn().mockResolvedValue(new Response(null, { status: 401 }));
    await expect(connectDirect({ url }, request)).rejects.toThrow('重新配对');
    expect(request).toHaveBeenCalledExactlyOnceWith(`${url}/api/status`, expect.anything());
  });

  it('does not accept public health information as a usable session', async () => {
    await expect(connectDirect({ url }, async () => Response.json({ ok: true }))).rejects.toThrow('会话');
  });
});
