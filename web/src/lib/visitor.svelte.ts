import { goto } from '$app/navigation';
import { resolve } from '$app/paths';
import { fetchList, fetchPicks, validUsername, type Entry, type Picks, type Problem } from './api';
import * as storage from './storage';

/** How soon someone who comes back gets another try at a reload that failed. */
const retryAfter = 10 * 60 * 1000;

/** The visitor's list and picks, and how loading them goes. All pages share the one instance below. */
class Visitor {
	/** What is in the username field. */
	username = $state('');
	/** Why the last try failed, and the username it was for. */
	problem = $state.raw<Problem & { username: string }>();
	/** The list, the picks or both are on their way. */
	loading = $state(false);
	saved = $state.raw<storage.Saved>();
	/** False until the browser's storage has been read. */
	ready = $state(false);
	/** The picks for the saved list. They are only kept in memory. */
	picks = $state.raw<Picks>();
	/** Why there are no picks for the saved list. */
	picksProblem = $state.raw<Problem>();
	/** Why the saved list couldn't be loaded again. */
	reloadProblem = $state.raw<Problem>();

	/** When the visitor last came back, to tell how old the list is. */
	now = $state(Date.now());

	#reloadFailedAt = 0;
	#request?: AbortController;
	/** The list didn't fit in the browser's storage, or that is blocked. */
	#onlyInMemory = false;

	/**
	 * Reads what is stored: at the start, when another tab changes it, and when someone comes back
	 * to the tab, because it can be too old by then.
	 */
	restore() {
		if (!this.#onlyInMemory) {
			const saved = storage.read();
			// The same list keeps its picks.
			if (saved?.loadedAt !== this.saved?.loadedAt || saved?.username !== this.saved?.username) {
				this.#use(saved);
			}
		}
		this.now = Date.now();
		// Otherwise a tab that stays open would keep its old list forever.
		if (this.now - this.#reloadFailedAt >= retryAfter) this.reloadProblem = undefined;
		this.ready = true;
	}

	/** Shows the picks page for the username in the field, and comes back when its list can't be loaded. */
	async load() {
		const username = this.username.trim();
		this.problem = undefined;
		if (!validUsername(username)) {
			this.problem = { code: 'bad_request', username };
			return;
		}
		this.restore();
		if (username.toLowerCase() === this.saved?.username.toLowerCase()) {
			// The picks page calls show, which only loads the list when it is old.
			this.retry();
			this.username = '';
			await goto(resolve('/picks'));
			return;
		}
		const request = this.#start();
		await goto(resolve('/picks'));
		const answer = await fetchList(username, request.signal);
		if (request.signal.aborted) return;
		if ('problem' in answer) {
			this.problem = { ...answer.problem, username };
			// loading stays true until the home page is there and the layout calls cancel.
			history.back();
			return;
		}
		this.#keep(username, answer.entries);
		this.username = '';
		await this.#findPicks(request);
	}

	/** Loads what the picks page still needs. The page calls it after every change. */
	async show() {
		if (this.loading || !this.saved) return;
		if (storage.isOld(this.saved, this.now) && !this.reloadProblem) await this.reload();
		else if (!this.picks && !this.picksProblem) await this.#findPicks(this.#start());
	}

	/** Gets the saved list from MAL again. When that fails, the saved one stays. */
	async reload() {
		const saved = this.saved;
		if (!saved) return;
		const request = this.#start();
		this.retry();
		const answer = await fetchList(saved.username, request.signal);
		if (request.signal.aborted) return;
		// Otherwise another tab has loaded a list in the meantime, which is what the visitor wants now.
		if (this.saved === saved) {
			if ('entries' in answer) this.#keep(saved.username, answer.entries);
			else {
				this.reloadProblem = answer.problem;
				this.#reloadFailedAt = Date.now();
			}
		}
		await this.#findPicks(request);
	}

	/** Forgets what went wrong, so that show tries it again. */
	retry() {
		this.picksProblem = undefined;
		this.reloadProblem = undefined;
	}

	cancel() {
		this.#request?.abort();
		this.loading = false;
	}

	/** Deletes everything the browser keeps. */
	forget() {
		this.cancel();
		storage.remove();
		this.#onlyInMemory = false;
		this.#use(undefined);
		this.username = '';
		this.problem = undefined;
	}

	#start(): AbortController {
		this.cancel();
		this.loading = true;
		return (this.#request = new AbortController());
	}

	#keep(username: string, entries: Entry[]) {
		this.now = Date.now();
		this.#use({ username, entries, loadedAt: this.now });
		this.#onlyInMemory = !storage.write(this.saved!);
	}

	/** Replaces the list, and drops everything that was about the previous one. */
	#use(saved: storage.Saved | undefined) {
		this.saved = saved;
		this.picks = undefined;
		this.retry();
	}

	/** Finds the picks if there are none yet, and ends the loading. */
	async #findPicks(request: AbortController) {
		const saved = this.saved;
		if (saved && !this.picks) {
			const answer = await fetchPicks(saved.entries, request.signal);
			if (request.signal.aborted) return;
			// Otherwise another tab has changed the list, and the page calls show again.
			if (this.saved === saved) {
				if ('picks' in answer) this.picks = answer.picks;
				else this.picksProblem = answer.problem;
			}
		}
		this.loading = false;
	}
}

export const visitor = new Visitor();
