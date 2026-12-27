import { goto } from '$app/navigation';
import { resolve } from '$app/paths';
import { fetchList, validUsername, type Problem } from './api';
import * as storage from './storage';

/** The visitor's list and how loading it goes. All pages share the one instance below. */
class Visitor {
	/** What is in the username field. */
	username = $state('');
	/** Why the last try failed, and the username it was for. */
	problem = $state.raw<Problem & { username: string }>();
	loading = $state(false);
	saved = $state.raw<storage.Saved>();
	/** False until the browser's storage has been read. */
	ready = $state(false);

	#request?: AbortController;
	/** The list didn't fit in the browser's storage, or that is blocked. */
	#onlyInMemory = false;

	/**
	 * Reads what is stored: at the start, when another tab changes it, and when someone comes back
	 * to the tab, because it can be too old by then.
	 */
	restore() {
		if (!this.#onlyInMemory) this.saved = storage.read();
		this.ready = true;
	}

	/** Gets the list of the username in the field. It shows the picks page, and comes back when it fails. */
	async load() {
		const username = this.username.trim();
		this.problem = undefined;
		if (!validUsername(username)) {
			this.problem = { code: 'bad_request', username };
			return;
		}
		this.cancel();
		const request = (this.#request = new AbortController());
		this.loading = true;
		await goto(resolve('/picks'));
		const answer = await fetchList(username, request.signal);
		if (request.signal.aborted) return;
		if ('problem' in answer) {
			this.problem = { ...answer.problem, username };
			// loading stays true until the home page is there and the layout calls cancel.
			history.back();
			return;
		}
		this.saved = { username, entries: answer.entries, loadedAt: Date.now() };
		this.#onlyInMemory = !storage.write(this.saved);
		this.loading = false;
		this.username = '';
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
		this.saved = undefined;
		this.username = '';
		this.problem = undefined;
	}
}

export const visitor = new Visitor();
