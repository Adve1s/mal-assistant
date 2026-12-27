import { afterEach, beforeEach, expect, test, vi } from 'vitest';
import { isOld, keepFor, read, remove, write } from './storage';

const now = 1_800_000_000_000;
const saved = {
	username: 'mossy_kettle',
	entries: [{ id: 1, status: 'completed', score: 9 }],
	notInterested: [5],
	filters: { length: 'movie' as const, genres: [{ id: 1, name: 'Action' }] },
	loadedAt: now
};

let stored: Map<string, string>;

beforeEach(() => {
	stored = new Map();
	vi.stubGlobal('localStorage', {
		getItem: (key: string) => stored.get(key) ?? null,
		setItem: (key: string, value: string) => stored.set(key, value),
		removeItem: (key: string) => stored.delete(key)
	});
});
afterEach(() => vi.unstubAllGlobals());

test('gives back what was written', () => {
	write(saved);
	expect(read(now)).toEqual(saved);
	expect(read(now - 1000)).toEqual(saved); // The clock was set back.
});

test('is empty at first and after a removal', () => {
	expect(read(now)).toBeUndefined();
	write(saved);
	remove();
	expect(read(now)).toBeUndefined();
	expect(stored.size).toBe(0);
});

test('deletes a list after 30 days', () => {
	write(saved);
	expect(read(now + keepFor - 1)).toEqual(saved);
	expect(read(now + keepFor)).toBeUndefined();
	expect(stored.size).toBe(0);
});

test.each([
	['from the future', JSON.stringify({ version: 2, ...saved, loadedAt: now + keepFor })],
	['of another version', JSON.stringify({ version: 1, ...saved })],
	['without a date', JSON.stringify({ version: 2, username: 'a', entries: [] })],
	['that is not JSON', 'mossy_kettle']
])('deletes data %s', (_, text) => {
	stored.set('tsugimi', text);
	expect(read(now)).toBeUndefined();
	expect(stored.size).toBe(0);
});

test('does not keep the previous list when the new one does not fit', () => {
	write(saved);
	localStorage.setItem = () => {
		throw new Error('full');
	};
	write({ ...saved, username: 'other' });
	expect(read(now)).toBeUndefined();
});

test('works without storage', () => {
	vi.stubGlobal('localStorage', undefined);
	write(saved);
	expect(read(now)).toBeUndefined();
	remove();
});

test('a list is old after a day', () => {
	const day = 24 * 60 * 60 * 1000;
	expect(isOld(saved, now + day - 1)).toBe(false);
	expect(isOld(saved, now + day)).toBe(true);
});
