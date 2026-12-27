import { expect, test } from 'vitest';
import { day, message } from './messages';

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
