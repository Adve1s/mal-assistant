import { afterEach, beforeEach, expect, test, vi } from 'vitest';
import type { ListAnswer, Picks, PicksAnswer } from './api';
import * as api from './api';
import * as storage from './storage';
import { visitor } from './visitor.svelte';

vi.mock('$app/navigation', () => ({ goto: () => Promise.resolve() }));
vi.mock('$app/paths', () => ({ resolve: (path: string) => path }));

const entries = [{ id: 1, status: 'completed', score: 9 }];
const back = vi.fn();
const picks: Picks = {
	level: 'personal',
	main: { matching: 0, picks: [] },
	new: { matching: 0, picks: [] }
};
const day = 24 * 60 * 60 * 1000;
let answer: (a: ListAnswer) => void;

/** Makes the storage hold a list, as if the visitor comes back to it. */
function comeBack(age: number, username = 'mossy_kettle') {
	const saved = { username, entries, loadedAt: Date.now() - age };
	vi.mocked(storage.read).mockImplementation(() => ({ ...saved })); // A new object each time.
	visitor.restore();
}

beforeEach(() => {
	vi.stubGlobal('history', { back });
	vi.spyOn(storage, 'write').mockReturnValue(true);
	vi.spyOn(storage, 'read').mockReturnValue(undefined);
	vi.spyOn(storage, 'remove').mockReturnValue();
	vi.spyOn(api, 'fetchList').mockReturnValue(new Promise((resolve) => (answer = resolve)));
	vi.spyOn(api, 'fetchPicks').mockResolvedValue({ picks });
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
	expect(api.fetchPicks).toHaveBeenCalledWith(entries, expect.anything());
	expect(visitor.picks).toEqual(picks);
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

test('shows a list from today without asking MAL, in any letter case', async () => {
	comeBack(day - 60_000);
	await visitor.show();
	expect(visitor.picks).toEqual(picks);

	visitor.username = 'Mossy_Kettle';
	await visitor.load();
	await visitor.show();
	expect(api.fetchList).not.toHaveBeenCalled();
	expect(api.fetchPicks).toHaveBeenCalledOnce();
	expect(visitor.saved?.username).toBe('mossy_kettle');
	expect(visitor.username).toBe('');
});

test('loads an old list again', async () => {
	comeBack(day);
	const done = visitor.show();
	answer({ entries: [] });
	await done;
	expect(api.fetchList).toHaveBeenCalledWith('mossy_kettle', expect.anything());
	expect(visitor.saved?.entries).toEqual([]);
	expect(storage.isOld(visitor.saved!)).toBe(false);
	expect(api.fetchPicks).toHaveBeenCalledOnce();
	await visitor.show();
	expect(api.fetchList).toHaveBeenCalledOnce();
});

test('loads a list again that got old while the page was open', async () => {
	vi.useFakeTimers();
	comeBack(0);
	await visitor.show();
	vi.advanceTimersByTime(day);
	visitor.restore();
	const done = visitor.show();
	answer({ entries });
	await done;
	vi.useRealTimers();
	expect(api.fetchList).toHaveBeenCalledOnce();
});

test('keeps the old list when it cannot be loaded, and tries again only when asked', async () => {
	comeBack(2 * day);
	const { saved } = visitor;
	const done = visitor.show();
	answer({ problem: { code: 'mal_unavailable' } });
	await done;
	expect(visitor.saved).toBe(saved);
	expect(visitor.reloadProblem).toEqual({ code: 'mal_unavailable' });
	expect(visitor.picks).toEqual(picks);
	expect(back).not.toHaveBeenCalled();

	visitor.restore();
	await visitor.show();
	expect(api.fetchList).toHaveBeenCalledOnce();
	visitor.username = 'mossy_kettle';
	await visitor.load();
	void visitor.show();
	expect(api.fetchList).toHaveBeenCalledTimes(2);
});

test('always asks MAL for a reload, and keeps the picks when it fails', async () => {
	comeBack(0);
	await visitor.show();
	const done = visitor.reload();
	answer({ problem: { code: 'list_private' } });
	await done;
	expect(api.fetchList).toHaveBeenCalledOnce();
	expect(visitor.reloadProblem).toEqual({ code: 'list_private' });
	expect(visitor.picks).toEqual(picks);
	expect(api.fetchPicks).toHaveBeenCalledOnce();
});

test('keeps the saved list and its picks when another username fails', async () => {
	comeBack(0);
	await visitor.show();
	visitor.username = 'other';
	const done = visitor.load();
	answer({ problem: { code: 'user_not_found' } });
	await done;
	expect(back).toHaveBeenCalledOnce();
	expect(visitor.saved?.username).toBe('mossy_kettle');
	expect(visitor.picks).toEqual(picks);
	expect(visitor.reloadProblem).toBeUndefined();
});

test('says why there are no picks, and finds them when asked again', async () => {
	comeBack(0);
	vi.mocked(api.fetchPicks).mockResolvedValueOnce({ problem: { code: 'busy' } });
	await visitor.show();
	await visitor.show();
	expect(visitor.picksProblem).toEqual({ code: 'busy' });
	expect(api.fetchPicks).toHaveBeenCalledOnce();
	visitor.retry();
	await visitor.show();
	expect(visitor.picks).toEqual(picks);
});

test('drops picks for a list that another tab has replaced', async () => {
	comeBack(0);
	let answerPicks!: (a: PicksAnswer) => void;
	vi.mocked(api.fetchPicks).mockReturnValueOnce(new Promise((r) => (answerPicks = r)));
	const done = visitor.show();
	comeBack(0, 'other');
	answerPicks({ picks });
	await done;
	expect(visitor.picks).toBeUndefined();
	await visitor.show();
	expect(visitor.picks).toEqual(picks);
});

test('does not replace a list that another tab loaded during a reload', async () => {
	comeBack(day);
	const done = visitor.show();
	comeBack(0, 'other');
	answer({ entries: [] });
	await done;
	expect(visitor.saved?.username).toBe('other');
	expect(storage.write).not.toHaveBeenCalled();
	expect(visitor.picks).toEqual(picks);
});

test('tries a failed reload again when the visitor comes back later', async () => {
	vi.useFakeTimers();
	comeBack(day);
	const done = visitor.show();
	answer({ problem: { code: 'offline' } });
	await done;
	vi.advanceTimersByTime(10 * 60 * 1000);
	visitor.restore();
	void visitor.show();
	vi.useRealTimers();
	expect(api.fetchList).toHaveBeenCalledTimes(2);
});
