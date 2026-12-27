// Calls to the Go server. docs/SPEC.md describes the API.

export interface Entry {
	id: number;
	status: string;
	score: number; // 0 when not scored.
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
	// Not AbortSignal.any, which Safari only has since 17.4.
	const request = new AbortController();
	const abort = () => request.abort();
	let timedOut = false;
	const timer = setTimeout(() => {
		timedOut = true;
		abort();
	}, timeout);
	signal.addEventListener('abort', abort);
	if (signal.aborted) abort();

	let response: Response;
	let body: string;
	try {
		response = await fetch('/api/v1/list', {
			method: 'POST', // Usernames must not be in a URL, because URLs get logged.
			headers: { 'Content-Type': 'application/json' },
			body: JSON.stringify({ username }),
			signal: request.signal
		});
		body = await response.text();
	} catch {
		return { problem: { code: timedOut ? 'unknown' : 'offline' } };
	} finally {
		clearTimeout(timer);
		signal.removeEventListener('abort', abort);
	}
	try {
		const answer = JSON.parse(body) as { entries?: Entry[]; error?: Problem };
		if (response.ok && answer.entries) return { entries: answer.entries };
		if (answer.error && apiCodes.includes(answer.error.code)) return { problem: answer.error };
	} catch {
		// Not from our server, but for example from the proxy in front of it.
	}
	return { problem: { code: 'unknown' } };
}
