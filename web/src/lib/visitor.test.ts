import { afterEach, beforeEach, expect, test, vi } from 'vitest';
import type { ListAnswer } from './api';
import * as api from './api';
import * as storage from './storage';
import { visitor } from './visitor.svelte';

vi.mock('$app/navigation', () => ({ goto: () => Promise.resolve() }));
vi.mock('$app/paths', () => ({ resolve: (path: string) => path }));

const entries = [{ id: 1, status: 'completed', score: 9 }];
const back = vi.fn();
let answer: (a: ListAnswer) => void;

beforeEach(() => {
	vi.stubGlobal('history', { back });
	vi.spyOn(storage, 'write').mockReturnValue(true);
	vi.spyOn(storage, 'read').mockReturnValue(undefined);
	vi.spyOn(storage, 'remove').mockReturnValue();
	vi.spyOn(api, 'fetchList').mockReturnValue(new Promise((resolve) => (answer = resolve)));
});
afterEach(() => {
	visitor.forget();
	vi.restoreAllMocks();
	back.mockClear();
});

test('keeps a loaded list', async () => {
	visitor.username = ' mossy_kettle ';
	const done = visitor.load();
	expect(visitor.loading).toBe(true);
	answer({ entries });
	await done;
	expect(visitor.saved).toMatchObject({ username: 'mossy_kettle', entries });
	expect(storage.write).toHaveBeenCalledWith(visitor.saved);
	expect(visitor.loading).toBe(false);
});

test('drops a list that is gone from the storage, unless it was never there', async () => {
	for (const stored of [true, false]) {
		vi.mocked(storage.write).mockReturnValue(stored);
		visitor.username = 'mossy_kettle';
		const done = visitor.load();
		answer({ entries });
		await done;
		visitor.restore();
		expect(visitor.saved === undefined).toBe(stored);
		vi.mocked(api.fetchList).mockReturnValue(new Promise((resolve) => (answer = resolve)));
	}
});

test('goes back with the reason and the username after a failure', async () => {
	visitor.username = 'mossy_kettle';
	const done = visitor.load();
	answer({ problem: { code: 'list_private' } });
	await done;
	expect(visitor.problem).toEqual({ code: 'list_private', username: 'mossy_kettle' });
	expect(visitor.username).toBe('mossy_kettle');
	expect(visitor.saved).toBeUndefined();
	expect(back).toHaveBeenCalledOnce();
});

test('does not send an invalid username', async () => {
	visitor.username = 'mossy kettle';
	await visitor.load();
	expect(visitor.problem?.code).toBe('bad_request');
	expect(api.fetchList).not.toHaveBeenCalled();
});

test('ignores the answer after the visitor has left', async () => {
	visitor.username = 'mossy_kettle';
	const done = visitor.load();
	visitor.cancel();
	answer({ entries });
	await done;
	expect(visitor.saved).toBeUndefined();
	expect(storage.write).not.toHaveBeenCalled();
	expect(back).not.toHaveBeenCalled();
});
