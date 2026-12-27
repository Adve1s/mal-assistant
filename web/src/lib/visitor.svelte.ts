import { goto } from '$app/navigation';
import { resolve } from '$app/paths';
import {
	fetchGenres,
	fetchList,
	fetchPicks,
	validUsername,
	type Entry,
	type Filters,
	type Genre,
	type Picks,
	type Problem,
	type Wishes
} from './api';
import * as storage from './storage';

/** How soon someone who comes back gets another try at a reload that failed. */
const retryAfter = 10 * 60 * 1000;

/** The visitor's list and picks, and how loading them goes. All pages share the one instance below. */
class Visitor {
	/** What is in the username field. */
	username = $state('');
	/** Why the last try failed, and the username it was for. */
	problem = $state.raw<Problem & { username: string }>();
	/** The list or its first picks are on their way. */
	loading = $state(false);
	/** Picks for other filters or without a hidden anime are on their way. The previous ones stay. */
	updating = $state(false);
	saved = $state.raw<storage.Saved>();
	/** False until the browser's storage has been read. */
	ready = $state(false);
	/**
	 * The picks for the saved list, only kept in memory. While updating, or with a picksProblem,
	 * they are from before the last change.
	 */
	picks = $state.raw<Picks>();
	/** What the picks are for. After a change, saved is another object. */
	picksFor = $state.raw<storage.Saved>();
	/** Why there are no picks for the saved list, or why they couldn't be updated. */
	picksProblem = $state.raw<Problem>();
	/** Why the saved list couldn't be loaded again. */
	reloadProblem = $state.raw<Problem>();

	/** The genres to filter by. */
	genres = $state.raw<Genre[]>();
	genresProblem = $state.raw<Problem>();

	/** When the visitor last came back, to tell how old the list is. */
	now = $state(Date.now());

	#reloadFailedAt = 0;
	#request?: AbortController;
	/** What picks are being looked for. */
	#finding?: storage.Saved;
	/** The list didn't fit in the browser's storage, or that is blocked. */
	#onlyInMemory = false;

	/**
	 * Reads what is stored: at the start, when another tab changes it, and when someone comes back
	 * to the tab, because it can be too old by then.
	 */
	restore() {
		if (!this.#onlyInMemory) {
			const saved = storage.read();
			if (!saved || !this.saved || !sameList(saved, this.saved)) this.#use(saved);
			// Another tab can also have changed the filters or hidden an anime.
			else if (wishesOf(saved) !== wishesOf(this.saved)) this.#change(saved);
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
		// The problem comes first, so that the page's effect always depends on it and retry works.
		else if (!this.picksProblem && ![this.picksFor, this.#finding].includes(this.saved)) {
			await this.#findPicks(this.#start(this.picks !== undefined));
		}
	}

	/** Changes some of the filters, and finds the picks for them. */
	async filter(changes: Partial<Filters>) {
		if (!this.saved) return;
		await this.#save({ filters: { ...this.saved.filters, ...changes } });
	}

	/** Hides an anime, and finds picks that are less like it. */
	async hide(id: number) {
		if (!this.saved || this.saved.notInterested.includes(id)) return;
		if (this.picks) {
			// At once, so that the visitor doesn't wait for the server.
			const { level, main, new: recent } = this.picks;
			this.picks = { level, main: without(main, id), new: without(recent, id) };
		}
		await this.#save({ notInterested: [...this.saved.notInterested, id] });
	}

	/** Lets an anime be picked again, or all of them. */
	async unhide(id?: number) {
		if (!this.saved) return;
		const rest = id === undefined ? [] : this.saved.notInterested.filter((other) => other !== id);
		await this.#save({ notInterested: rest });
	}

	/** Loads the genres if they aren't there yet. */
	async loadGenres() {
		if (this.genres) return;
		this.genresProblem = undefined;
		const answer = await fetchGenres();
		if ('genres' in answer) this.genres = answer.genres;
		else this.genresProblem = answer.problem;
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
		if (this.saved && sameList(this.saved, saved)) {
			if ('entries' in answer) this.#keep(saved.username, answer.entries);
			else {
				this.reloadProblem = answer.problem;
				this.#reloadFailedAt = Date.now();
			}
		}
		await this.#findPicks(request);
	}

	/** Forgets why there are no new picks, so that show asks for them again. It never asks MAL. */
	retryPicks() {
		this.picksProblem = undefined;
	}

	/** Forgets everything that went wrong, so that show tries it again. */
	retry() {
		this.picksProblem = undefined;
		this.reloadProblem = undefined;
	}

	cancel() {
		this.#request?.abort();
		this.#finding = undefined;
		this.loading = false;
		this.updating = false;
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

	#start(update = false): AbortController {
		this.cancel();
		if (update) this.updating = true;
		else this.loading = true;
		return (this.#request = new AbortController());
	}

	#keep(username: string, entries: Entry[]) {
		this.now = Date.now();
		// Another username starts without filters and hidden anime, because it can be another person's.
		const { notInterested, filters } =
			username.toLowerCase() === this.saved?.username.toLowerCase()
				? this.saved
				: { notInterested: [], filters: { genres: [] } };
		this.#use({ username, entries, notInterested, filters, loadedAt: this.now });
		this.#onlyInMemory = !storage.write(this.saved!);
	}

	/** Replaces the list, and drops everything that was about the previous one. */
	#use(saved: storage.Saved | undefined) {
		this.saved = saved;
		this.picks = undefined;
		this.picksFor = undefined;
		this.retry();
	}

	/** Uses other filters or hidden anime for the same list, without its picks yet. */
	#change(saved: storage.Saved) {
		this.saved = saved;
		this.picksProblem = undefined;
	}

	async #save(changes: Partial<Wishes>) {
		this.#change({ ...this.saved!, ...changes });
		this.#onlyInMemory = !storage.write(this.saved!);
		await this.show();
	}

	/** Finds the picks if there are none for the last change yet, and ends the loading. */
	async #findPicks(request: AbortController) {
		const saved = this.saved;
		if (saved && this.picksFor !== saved) {
			this.#finding = saved;
			const answer = await fetchPicks(saved, request.signal);
			if (request.signal.aborted) return;
			// Otherwise something has changed in the meantime, and the page calls show again.
			if (this.saved === saved) {
				if ('picks' in answer) {
					this.picks = answer.picks;
					this.picksFor = saved;
				} else this.picksProblem = answer.problem;
			}
		}
		this.#finding = undefined;
		this.loading = false;
		this.updating = false;
	}
}

function sameList(a: storage.Saved, b: storage.Saved): boolean {
	return a.loadedAt === b.loadedAt && a.username === b.username;
}

function wishesOf({ notInterested, filters }: storage.Saved): string {
	return JSON.stringify([notInterested, filters]);
}

function without({ matching, picks }: Picks['main'], id: number): Picks['main'] {
	const rest = picks.filter((pick) => pick.id !== id);
	return { matching: matching - (picks.length - rest.length), picks: rest };
}

export const visitor = new Visitor();
