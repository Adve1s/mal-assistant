import { afterEach, beforeEach, expect, test, vi } from 'vitest';
import type { ListAnswer, Pick, Picks, PicksAnswer } from './api';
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
const nothing = { notInterested: [], filters: { genres: [] } };
const movies = { length: 'movie' as const, genres: [] };
const pick = (id: number): Pick => ({ id, title: 'A', type: 'tv', airing: false, planned: false });
const day = 24 * 60 * 60 * 1000;
let answer: (a: ListAnswer) => void;

/** Makes the storage hold a list, as if the visitor comes back to it. */
function comeBack(age: number, username = 'mossy_kettle', wishes: Partial<storage.Saved> = {}) {
	const saved = { username, entries, ...nothing, loadedAt: Date.now() - age, ...wishes };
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
	expect(api.fetchPicks).toHaveBeenCalledWith(
		expect.objectContaining({ entries, ...nothing }),
		expect.anything()
	);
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

test('changes the filters without asking MAL, and keeps the picks until there are others', async () => {
	comeBack(0);
	await visitor.show();
	let answerPicks!: (a: PicksAnswer) => void;
	vi.mocked(api.fetchPicks).mockReturnValueOnce(new Promise((r) => (answerPicks = r)));
	const done = visitor.filter(movies);
	expect(visitor.loading).toBe(false);
	expect(visitor.updating).toBe(true);
	expect(visitor.picks).toBe(picks);
	const others = { ...picks, main: { matching: 1, picks: [pick(1)] } };
	answerPicks({ picks: others });
	await done;
	expect(visitor.updating).toBe(false);
	expect(visitor.picks).toBe(others);
	expect(storage.write).toHaveBeenCalledWith(expect.objectContaining({ filters: movies }));
	expect(api.fetchPicks).toHaveBeenLastCalledWith(visitor.saved, expect.anything());
	expect(api.fetchList).not.toHaveBeenCalled();
	await visitor.show();
	expect(api.fetchPicks).toHaveBeenCalledTimes(2);
});

test('only uses the picks for the last change', async () => {
	comeBack(0);
	await visitor.show();
	let answerFirst!: (a: PicksAnswer) => void;
	vi.mocked(api.fetchPicks).mockReturnValueOnce(new Promise((r) => (answerFirst = r)));
	const first = visitor.filter(movies);
	const last = { ...picks };
	vi.mocked(api.fetchPicks).mockResolvedValueOnce({ picks: last });
	await visitor.filter({ hidePlanned: true });
	answerFirst({ picks: { ...picks } });
	await first;
	expect(visitor.picks).toBe(last);
	expect(visitor.saved?.filters).toEqual({ ...movies, hidePlanned: true });
});

test('hides a pick at once, and brings it back', async () => {
	comeBack(0);
	const two = { ...picks, main: { matching: 30, picks: [pick(1), pick(2)] } };
	vi.mocked(api.fetchPicks).mockResolvedValue({ picks: two });
	await visitor.show();
	const done = visitor.hide(1);
	expect(visitor.picks?.main).toEqual({ matching: 29, picks: [pick(2)] });
	await done;
	await visitor.hide(1); // Twice would be a bad request.
	expect(visitor.saved?.notInterested).toEqual([1]);
	await visitor.hide(2);
	await visitor.unhide(1);
	expect(visitor.saved?.notInterested).toEqual([2]);
	await visitor.unhide();
	expect(visitor.saved?.notInterested).toEqual([]);
	expect(storage.write).toHaveBeenLastCalledWith(visitor.saved);
	expect(api.fetchList).not.toHaveBeenCalled();
});

test('keeps the picks when they cannot be updated, and tries again when asked', async () => {
	comeBack(0);
	await visitor.show();
	vi.mocked(api.fetchPicks).mockResolvedValueOnce({ problem: { code: 'offline' } });
	await visitor.filter(movies);
	await visitor.show();
	expect(visitor.picks).toBe(picks);
	expect(visitor.picksProblem).toEqual({ code: 'offline' });
	expect(visitor.updating).toBe(false);
	expect(api.fetchPicks).toHaveBeenCalledTimes(2);
	visitor.retry();
	await visitor.show();
	expect(api.fetchPicks).toHaveBeenCalledTimes(3);
	expect(visitor.picksProblem).toBeUndefined();
});

test('finds the picks for a change that was cut off by leaving the page', async () => {
	comeBack(0);
	await visitor.show();
	vi.mocked(api.fetchPicks).mockReturnValueOnce(new Promise(() => {}));
	void visitor.filter(movies);
	visitor.cancel();
	expect(visitor.updating).toBe(false);
	await visitor.show();
	expect(api.fetchPicks).toHaveBeenCalledTimes(3);
});

test('keeps filters and hidden anime for the same list, but not for another username', async () => {
	const wishes = { notInterested: [5], filters: movies };
	comeBack(0, 'mossy_kettle', wishes);
	const reloaded = visitor.reload();
	answer({ entries: [] });
	await reloaded;
	expect(visitor.saved).toMatchObject({ entries: [], ...wishes });

	// What is stored is now the reloaded list.
	const { loadedAt } = visitor.saved!;
	comeBack(0, 'mossy_kettle', { ...wishes, loadedAt });
	vi.mocked(api.fetchList).mockReturnValue(new Promise((resolve) => (answer = resolve)));
	visitor.username = 'other';
	const done = visitor.load();
	answer({ entries });
	await done;
	expect(visitor.saved).toMatchObject({ username: 'other', ...nothing });
});

test('takes over a change from another tab, also during a reload', async () => {
	const loadedAt = Date.now();
	comeBack(0, 'mossy_kettle', { loadedAt });
	await visitor.show();
	comeBack(0, 'mossy_kettle', { loadedAt, notInterested: [5] });
	expect(visitor.picks).toBe(picks);
	await visitor.show();
	expect(api.fetchPicks).toHaveBeenCalledTimes(2);

	const done = visitor.reload();
	comeBack(0, 'mossy_kettle', { loadedAt, notInterested: [5, 6] });
	answer({ entries: [] });
	await done;
	expect(visitor.saved).toMatchObject({ entries: [], notInterested: [5, 6] });
});

test('loads the genres once, and again after a failure', async () => {
	const genres = [{ id: 1, name: 'Action' }];
	vi.spyOn(api, 'fetchGenres')
		.mockResolvedValueOnce({ problem: { code: 'offline' } })
		.mockResolvedValue({ genres });
	await visitor.loadGenres();
	expect(visitor.genresProblem).toEqual({ code: 'offline' });
	await visitor.loadGenres();
	await visitor.loadGenres();
	expect(visitor.genres).toEqual(genres);
	expect(visitor.genresProblem).toBeUndefined();
	expect(api.fetchGenres).toHaveBeenCalledTimes(2);
});

test('does not ask MAL when only the picks are tried again', async () => {
	comeBack(day);
	const done = visitor.show();
	answer({ problem: { code: 'mal_unavailable' } });
	await done;
	vi.mocked(api.fetchPicks).mockResolvedValueOnce({ problem: { code: 'busy' } });
	await visitor.filter(movies);
	visitor.retryPicks();
	await visitor.show();
	expect(visitor.picksProblem).toBeUndefined();
	expect(api.fetchPicks).toHaveBeenCalledTimes(3);
	expect(api.fetchList).toHaveBeenCalledOnce();
});
