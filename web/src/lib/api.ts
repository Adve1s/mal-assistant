// Calls to the Go server. docs/SPEC.md describes the API.

export interface Entry {
	id: number;
	status: string;
	score: number; // 0 when not scored.
}

/** An anime's names. The English one is left out when it is the same. */
export interface Titles {
	id: number;
	title: string;
	englishTitle?: string;
}

export interface Pick extends Titles {
	picture?: string;
	type: string; // MAL's name for it, such as tv_special.
	episodes?: number;
	year?: number;
	airing: boolean;
	planned: boolean;
	sequels?: number; // Also those that haven't aired yet.
	sequelMovies?: number; // How many of them are movies.
	totalEpisodes?: number; // With the sequels, unless all of those are movies.
	totalIsMinimum?: boolean; // Some sequel's number of episodes is unknown.
	because?: Titles[]; // One or two liked anime that did most for the pick.
	more?: number; // How many other liked anime are behind it.
	sharedGenres?: string[];
}

export interface Picks {
	level: 'popular' | 'basic' | 'personal';
	main: { matching: number; picks: Pick[] };
	new: { matching: number; picks: Pick[] };
}

export interface Genre {
	id: number;
	name: string;
}

export interface Filters {
	length?: 'movie' | 'short' | 'medium' | 'long' | 'very_long';
	popularity?: 'well_known' | 'lesser_known' | 'hidden_gems';
	hidePlanned?: boolean;
	genres: Genre[]; // Any of these, or all when empty.
}

/** What picks depend on. */
export interface Wishes {
	entries: Entry[];
	notInterested: number[]; // IDs, none of them twice.
	filters: Filters;
}

/** Why there is no answer: the API's codes that a visitor can cause, and two of our own. */
export type ProblemCode =
	| 'user_not_found'
	| 'list_private'
	| 'list_empty'
	| 'mal_unavailable'
	| 'busy'
	| 'rate_limited'
	| 'bad_request'
	| 'offline' // The server can't be reached.
	| 'unknown'; // The server is broken, or answers with a code that this version doesn't know.

export interface Problem {
	code: ProblemCode;
	retryAfterSeconds?: number;
}

export type ListAnswer = { entries: Entry[] } | { problem: Problem };
export type PicksAnswer = { picks: Picks } | { problem: Problem };
export type GenresAnswer = { genres: Genre[] } | { problem: Problem };

const apiCodes: readonly string[] = [
	'user_not_found',
	'list_private',
	'list_empty',
	'mal_unavailable',
	'busy',
	'rate_limited',
	'bad_request'
] satisfies ProblemCode[];

// Far above the 20 seconds that the server lets a visitor wait, because a very long list takes
// many requests to MAL.
const timeout = 120_000;

/** The same rule as the server's. */
export function validUsername(username: string): boolean {
	return /^[A-Za-z0-9_-]{1,50}$/.test(username);
}

/** Asks the server for a list. It never throws, also when signal aborts it. */
export async function fetchList(username: string, signal: AbortSignal): Promise<ListAnswer> {
	// Usernames must not be in a URL, because URLs get logged.
	const answer = await post<{ entries: Entry[] }>('/api/v1/list', { username }, signal);
	if ('problem' in answer || answer.entries) return answer;
	return { problem: { code: 'unknown' } };
}

/** Asks the server for picks. It never throws, also when signal aborts it. */
export async function fetchPicks(wishes: Wishes, signal: AbortSignal): Promise<PicksAnswer> {
	const { entries, notInterested, filters } = wishes;
	const content = {
		entries,
		notInterested,
		filters: { ...filters, genres: filters.genres.map((genre) => genre.id) }
	};
	const answer = await post<Picks>('/api/v1/recommendations', content, signal);
	if ('problem' in answer) {
		// The visitor typed nothing here, so it isn't about the username.
		return answer.problem.code === 'bad_request' ? { problem: { code: 'unknown' } } : answer;
	}
	return answer.main && answer.new ? { picks: answer } : { problem: { code: 'unknown' } };
}

/** Asks the server which genres picks can have. It never throws. */
export async function fetchGenres(): Promise<GenresAnswer> {
	const answer = await ask<{ genres: Genre[] }>('/api/v1/genres', {});
	if ('problem' in answer || answer.genres) return answer;
	return { problem: { code: 'unknown' } };
}

function post<Answer extends object>(url: string, content: object, signal: AbortSignal) {
	const options = {
		method: 'POST',
		headers: { 'Content-Type': 'application/json' },
		body: JSON.stringify(content)
	};
	return ask<Answer>(url, options, signal);
}

async function ask<Answer extends object>(
	url: string,
	options: RequestInit,
	signal?: AbortSignal
): Promise<Answer | { problem: Problem }> {
	// Not AbortSignal.any, which Safari only has since 17.4.
	const request = new AbortController();
	const abort = () => request.abort();
	let timedOut = false;
	const timer = setTimeout(() => {
		timedOut = true;
		abort();
	}, timeout);
	signal?.addEventListener('abort', abort);
	if (signal?.aborted) abort();

	let response: Response;
	let body: string;
	try {
		response = await fetch(url, { ...options, signal: request.signal });
		body = await response.text();
	} catch {
		return { problem: { code: timedOut ? 'unknown' : 'offline' } };
	} finally {
		clearTimeout(timer);
		signal?.removeEventListener('abort', abort);
	}
	try {
		const answer = JSON.parse(body) as (Answer & { error?: Problem }) | null;
		if (response.ok && answer && typeof answer === 'object') return answer;
		if (answer?.error && apiCodes.includes(answer.error.code)) return { problem: answer.error };
	} catch {
		// Not from our server, but for example from the proxy in front of it.
	}
	return { problem: { code: 'unknown' } };
}
