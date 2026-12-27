import type { Problem } from './api';

export interface Message {
	title: string;
	text: string;
}

/** What to tell someone whose list couldn't be loaded. */
export function message(problem: Problem, username: string): Message {
	const again = `Try again ${wait(problem.retryAfterSeconds)}.`;
	switch (problem.code) {
		case 'user_not_found':
			return {
				title: 'User not found',
				text: `There’s no MyAnimeList user called ${username}. Check the spelling and try again.`
			};
		case 'list_private':
			return {
				title: 'This list is private',
				text: 'You can make it public in your MyAnimeList settings, then try again.'
			};
		case 'list_empty':
			return {
				title: 'This list is empty',
				text: 'Add the anime you’ve finished on MyAnimeList, then try again. Picks get personal once you’ve added 5 you liked.'
			};
		case 'mal_unavailable':
			return {
				title: 'MyAnimeList isn’t responding',
				text: `This isn’t about your username. ${again}`
			};
		case 'busy':
			return { title: 'Tsugimi is busy right now', text: again };
		case 'rate_limited':
			return {
				title: 'Too many requests',
				text: `This connection has sent a lot of requests. ${again}`
			};
		case 'bad_request':
			return {
				title: 'That’s not a valid username',
				text: 'Usernames can only have letters, numbers, - and _.'
			};
		case 'offline':
			return {
				title: 'Can’t reach Tsugimi',
				text: 'Check your internet connection, then try again.'
			};
		case 'unknown':
			return { title: 'Something went wrong', text: `This is a problem with Tsugimi. ${again}` };
	}
}

/** Rounds up, so that nobody comes back too early. */
function wait(seconds: number | undefined): string {
	if (!seconds) return 'in a few minutes';
	if (seconds <= 45) return `in about ${Math.ceil(seconds / 5) * 5} seconds`;
	if (seconds <= 60) return 'in about a minute';
	return `in about ${Math.ceil(seconds / 60)} minutes`;
}

/** The day that a list was loaded: "today" or "12 December". */
export function day(time: number, now = Date.now()): string {
	const date = new Date(time);
	if (date.toDateString() === new Date(now).toDateString()) return 'today';
	return date.toLocaleDateString('en-GB', { day: 'numeric', month: 'long' });
}
