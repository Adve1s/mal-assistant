import { afterEach, expect, test, vi } from 'vitest';
import { fetchGenres, fetchList, fetchPicks, validUsername } from './api';

afterEach(() => vi.unstubAllGlobals());

const signal = new AbortController().signal;

function answer(status: number, body: string) {
	const fetch = vi.fn<typeof globalThis.fetch>(() =>
		Promise.resolve(new Response(body, { status }))
	);
	vi.stubGlobal('fetch', fetch);
	return fetch;
}

test('returns the entries and sends the username only in the body', async () => {
	const entries = [{ id: 1, status: 'completed', score: 9 }];
	const fetch = answer(200, JSON.stringify({ entries }));
	expect(await fetchList('mossy_kettle', signal)).toEqual({ entries });
	const [url, options] = fetch.mock.calls[0];
	expect(url).toBe('/api/v1/list');
	expect(options?.body).toBe('{"username":"mossy_kettle"}');
});

test('returns the problem from the server', async () => {
	const error = { code: 'busy', message: 'The server is busy.', retryAfterSeconds: 20 };
	answer(503, JSON.stringify({ error }));
	expect(await fetchList('a', signal)).toEqual({ problem: error });
});

test.each([
	['a page from the proxy', 502, '<html>Bad gateway</html>'],
	['nothing', 502, ''],
	['a code from a newer server', 400, '{"error":{"code":"new"}}'],
	['JSON that is not an object', 200, 'null'],
	['JSON that is only text', 200, '"ok"'],
	['JSON without entries', 200, '{}']
])('reports %s as unknown', async (_, status, body) => {
	answer(status, body);
	expect(await fetchList('a', signal)).toEqual({ problem: { code: 'unknown' } });
});

test('returns the picks for a list', async () => {
	const picks = {
		level: 'basic',
		main: { matching: 0, picks: [] },
		new: { matching: 0, picks: [] }
	};
	const entries = [{ id: 1, status: 'completed', score: 9 }];
	const fetch = answer(200, JSON.stringify(picks));
	const filters = { length: 'movie' as const, genres: [{ id: 4, name: 'Comedy' }] };
	expect(await fetchPicks({ entries, notInterested: [5], filters }, signal)).toEqual({ picks });
	const [url, options] = fetch.mock.calls[0];
	expect(url).toBe('/api/v1/recommendations');
	expect(options?.body).toBe(
		JSON.stringify({ entries, notInterested: [5], filters: { length: 'movie', genres: [4] } })
	);
});

test('returns the genres', async () => {
	const genres = [{ id: 1, name: 'Action' }];
	const fetch = answer(200, JSON.stringify({ genres }));
	expect(await fetchGenres()).toEqual({ genres });
	expect(fetch.mock.calls[0][0]).toBe('/api/v1/genres');
	answer(200, '{}');
	expect(await fetchGenres()).toEqual({ problem: { code: 'unknown' } });
});

test.each([
	['an answer without picks', 200, '{}', 'unknown'],
	['a refused list, which is not about the username,', 400, 'bad_request', 'unknown'],
	['a busy server', 503, 'busy', 'busy']
])('reports %s when finding picks', async (_, status, body, code) => {
	answer(status, body === '{}' ? body : JSON.stringify({ error: { code: body } }));
	expect(
		await fetchPicks({ entries: [], notInterested: [], filters: { genres: [] } }, signal)
	).toEqual({ problem: { code } });
});

test('reports no connection as offline', async () => {
	vi.stubGlobal('fetch', () => Promise.reject(new TypeError('Failed to fetch')));
	expect(await fetchList('a', signal)).toEqual({ problem: { code: 'offline' } });
});

test('stops when the visitor leaves and when there is no answer for very long', async () => {
	vi.useFakeTimers();
	vi.stubGlobal('fetch', (_: string, options: RequestInit) => {
		return new Promise((_, reject) => {
			options.signal?.addEventListener('abort', () => reject(new Error('aborted')));
		});
	});
	const visitor = new AbortController();
	const left = fetchList('a', visitor.signal);
	visitor.abort();
	expect(await left).toEqual({ problem: { code: 'offline' } });

	const silent = fetchList('a', signal);
	await vi.advanceTimersByTimeAsync(120_000);
	expect(await silent).toEqual({ problem: { code: 'unknown' } });
	vi.useRealTimers();
});

test('knows which usernames are valid', () => {
	for (const name of ['a', 'mossy_kettle', 'A-1', 'a'.repeat(50)]) {
		expect(validUsername(name), name).toBe(true);
	}
	for (const name of ['', 'mossy kettle', 'kettle!', '@me', '..', 'ķettle', 'a'.repeat(51)]) {
		expect(validUsername(name), name).toBe(false);
	}
});
