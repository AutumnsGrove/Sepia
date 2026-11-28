import { describe, expect, it } from 'vitest';
import { ApiError, createClient } from './client';

/**
 * The typed client. A fake `fetch` records the request and returns a canned response, so the three routes are:
 * the shape a route answers with (happy), a refusal envelope (bad), and a body that is not the contract at all,
 * which is what a proxy or a half-restarted service produces (sad).
 */

interface Call {
  url: string;
  init: RequestInit;
}

function fakeFetch(status: number, body: unknown, contentType = 'application/json') {
  const calls: Call[] = [];
  const fetch = (async (input: RequestInfo | URL, init: RequestInit = {}) => {
    calls.push({ url: String(input), init });
    const text = typeof body === 'string' ? body : JSON.stringify(body);
    return new Response(status === 204 ? null : text, {
      status,
      headers: body === undefined ? {} : { 'Content-Type': contentType },
    });
  }) as typeof globalThis.fetch;
  return { calls, fetch };
}

describe('the API client', () => {
  it('creates a session with a JSON body and same-origin credentials', async () => {
    const { calls, fetch } = fakeFetch(201, { id: 's1', kind: 'entry', state: 'active' });
    const client = createClient({ fetch });

    const session = await client.createSession({ kind: 'entry' });

    expect(session.id).toBe('s1');
    expect(calls).toHaveLength(1);
    expect(calls[0].url).toBe('/api/sessions');
    expect(calls[0].init.method).toBe('POST');
    expect(calls[0].init.credentials).toBe('same-origin');
    expect(calls[0].init.body).toBe('{"kind":"entry"}');
    expect((calls[0].init.headers as Record<string, string>)['Content-Type']).toBe(
      'application/json',
    );
  });

  it('builds a query string from the parts that are set and leaves the rest out', async () => {
    const { calls, fetch } = fakeFetch(200, { items: [], next_cursor: null });
    const client = createClient({ fetch, baseUrl: 'https://example.test/' });

    await client.listSessions({ state: 'active', limit: 20, cursor: undefined, kind: '' as never });

    expect(calls[0].url).toBe('https://example.test/api/sessions?state=active&limit=20');
  });

  it('encodes an id rather than pasting it into the path', async () => {
    const { calls, fetch } = fakeFetch(200, {});
    const client = createClient({ fetch });
    await client.getEntry('a b/c');
    expect(calls[0].url).toBe('/api/entries/a%20b%2Fc');
  });

  it('turns the refusal envelope into an ApiError with the code and its plain copy', async () => {
    const { fetch } = fakeFetch(409, {
      code: 'session_closed',
      message: 'This conversation is finished.',
    });
    const client = createClient({ fetch });

    const error = await client.getSession('s1').catch((e: unknown) => e);

    expect(error).toBeInstanceOf(ApiError);
    const apiError = error as ApiError;
    expect(apiError.status).toBe(409);
    expect(apiError.code).toBe('session_closed');
    // The copy comes from the generated vocabulary, not from whatever prose the server happened to send.
    expect(apiError.copy).toBe('This conversation is finished. Start a new one.');
  });

  it('still fails as one error type when the body is not the contract', async () => {
    const { fetch } = fakeFetch(502, '<html>bad gateway</html>', 'text/html');
    const client = createClient({ fetch });

    const error = await client.listEntries().catch((e: unknown) => e);

    expect(error).toBeInstanceOf(ApiError);
    expect((error as ApiError).code).toBe('internal');
  });

  it('fails as an ApiError when a success body cannot be read', async () => {
    const { fetch } = fakeFetch(200, 'not json at all');
    const client = createClient({ fetch });

    const error = await client.getWork('w1').catch((e: unknown) => e);

    expect(error).toBeInstanceOf(ApiError);
    expect((error as ApiError).code).toBe('internal');
  });

  it('deletes and restores without a body, and accepts an empty reply', async () => {
    const { calls, fetch } = fakeFetch(204, undefined);
    const client = createClient({ fetch });

    await expect(client.deleteEntry('e1')).resolves.toBeUndefined();
    expect(calls[0].init.body).toBeUndefined();
    expect(calls[0].url).toBe('/api/entries/e1/delete');

    await expect(client.restoreEntry('e1')).resolves.toBeUndefined();
    expect(calls[1].url).toBe('/api/entries/e1/restore');
  });

  it('deletes an in-progress review through its session', async () => {
    const { calls, fetch } = fakeFetch(204, undefined);
    const client = createClient({ fetch });

    await expect(client.deleteSession('s 1')).resolves.toBeUndefined();
    expect(calls[0].url).toBe('/api/sessions/s%201/delete');
  });

  it('reads the library with the filters the reading screens use', async () => {
    const { calls, fetch } = fakeFetch(200, { items: [], next_cursor: null });
    const client = createClient({ fetch });

    await client.listEntries({ sort: 'rating', work: 'w1', deleted: true, limit: 50 });

    expect(calls[0].url).toBe('/api/entries?sort=rating&work=w1&deleted=true&limit=50');
  });

  it('reads the three shelf counts from one request, with no filters on it', async () => {
    const { calls, fetch } = fakeFetch(200, { finished: 42, abandoned: 4, want_to: 9 });
    const client = createClient({ fetch });

    await expect(client.shelfCounts()).resolves.toEqual({ finished: 42, abandoned: 4, want_to: 9 });
    expect(calls[0].url).toBe('/api/entries/counts');
  });

  it('reads and writes the settings object whole', async () => {
    const { calls, fetch } = fakeFetch(200, { preread: false });
    const client = createClient({ fetch });

    await expect(client.getSettings()).resolves.toEqual({ preread: false });
    expect(calls[0].url).toBe('/api/settings');

    await client.putSettings({ preread: true });
    expect(calls[1].init.method).toBe('PUT');
    expect(calls[1].init.body).toBe('{"preread":true}');
  });
});

describe('the update client', () => {
  it('accepts the 202 body the update actions answer with', async () => {
    const { calls, fetch } = fakeFetch(202, { pending: true });
    const client = createClient({ fetch });

    const accepted = await client.startUpdate();

    expect(accepted.pending).toBe(true);
    expect(calls[0].url).toBe('/api/update/start');
    expect(calls[0].init.method).toBe('POST');
    expect(calls[0].init.credentials).toBe('same-origin');
  });

  it('turns "finish the reply first" into the code the panel checks for', async () => {
    const { fetch } = fakeFetch(409, {
      code: 'reply_in_progress',
      message: 'Finish the reply first.',
    });
    const client = createClient({ fetch });

    await expect(client.startUpdate()).rejects.toMatchObject({
      code: 'reply_in_progress',
      copy: 'Finish the reply first.',
    });
  });
});
