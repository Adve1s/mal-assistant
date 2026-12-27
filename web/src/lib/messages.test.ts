import { expect, test } from 'vitest';
import type { Pick } from './api';
import { day, facts, message, reason, reloadMessage } from './messages';

test.each([
	[undefined, 'in a few minutes'],
	[6, 'in about 10 seconds'],
	[20, 'in about 20 seconds'],
	[46, 'in about a minute'],
	[60, 'in about a minute'],
	[75, 'in about 2 minutes'],
	[240, 'in about 4 minutes']
])('says when to try again after %s seconds', (retryAfterSeconds, want) => {
	expect(message({ code: 'busy', retryAfterSeconds }, 'a').text).toBe(`Try again ${want}.`);
});

test('names the user that was not found', () => {
	expect(message({ code: 'user_not_found' }, 'mossy_kettle').text).toContain('mossy_kettle');
});

test('names the day a list was loaded', () => {
	const now = new Date(2026, 11, 27, 12).getTime();
	expect(day(new Date(2026, 11, 27, 0, 1).getTime(), now)).toBe('today');
	expect(day(new Date(2026, 11, 26, 23, 59).getTime(), now)).toBe('26 December');
	expect(day(new Date(2025, 11, 27, 12).getTime(), now)).toBe('27 December');
});

test('says why the saved list is still used', () => {
	const loadedAt = new Date(2026, 11, 12, 12).getTime();
	const now = new Date(2026, 11, 27, 12).getTime();
	const text = (code: Parameters<typeof reloadMessage>[0]['code']) =>
		reloadMessage({ code, retryAfterSeconds: 240 }, loadedAt, now).text;
	expect(text('mal_unavailable')).toBe(
		'MyAnimeList isn’t responding, so these picks still use your list from 12 December. Try again in about 4 minutes.'
	);
	expect(text('list_private')).toContain('private now');
	expect(text('user_not_found')).toContain('no longer');
});

const pick: Pick = { id: 1, title: 'A', type: 'tv', airing: false, planned: false };

test.each<[Partial<Pick>, string]>([
	[{ episodes: 12, year: 2019 }, 'TV, 12 episodes, 2019'],
	[{ type: 'movie', episodes: 1, year: 2016 }, 'Movie, 2016'],
	[{ type: 'tv_special', episodes: 1, year: 2012 }, 'TV special, 1 episode, 2012'],
	[{ airing: true, year: 1999 }, 'TV, still airing, 1999'],
	[{}, 'TV']
])('describes an anime with %o', (known, want) => {
	expect(facts({ ...pick, ...known })).toBe(want);
});

const [a, b] = [
	{ id: 2, title: 'Kimi no Na wa.', englishTitle: 'Your Name.' },
	{ id: 3, title: 'Monster' }
];

test.each<[Partial<Pick>, string]>([
	[{ because: [a, b], more: 14 }, 'Because you liked <Your Name.>, <Monster> and 14 more'],
	[{ because: [a, b] }, 'Because you liked <Your Name.> and <Monster>'],
	[{ because: [b], more: 1 }, 'Because you liked <Monster> and 1 more'],
	[{ because: [b] }, 'Because you liked <Monster>'],
	[{ sharedGenres: ['Drama', 'Sports'] }, 'Shares <Drama> and <Sports> with anime you liked'],
	[{ sharedGenres: ['Drama'] }, 'Shares <Drama> with anime you liked'],
	[{}, '']
])('gives the reason for %o', (known, want) => {
	const parts = reason({ ...pick, ...known });
	expect(parts.map((part, i) => (i % 2 ? `<${part}>` : part)).join('')).toBe(want);
});
