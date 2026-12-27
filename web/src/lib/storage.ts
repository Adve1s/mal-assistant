import type { Wishes } from './api';

/** Everything the browser keeps about a visitor. */
export interface Saved extends Wishes {
	username: string;
	loadedAt: number; // When the list came from MAL, in milliseconds since 1970.
}

const key = 'tsugimi';
const version = 3; // Raise it when Saved or the meaning of its values changes, so that older data is dropped.
export const keepFor = 30 * 24 * 60 * 60 * 1000; // The privacy policy promises it.
const freshFor = 24 * 60 * 60 * 1000;
const clockCorrection = 5 * 60 * 1000; // Clocks get set back a little now and then.

// Storage can be full or blocked. The site then works until the tab is closed.

/** Returns whether it worked. */
export function write(saved: Saved): boolean {
	try {
		localStorage.setItem(key, JSON.stringify({ version, ...saved }));
		return true;
	} catch {
		remove(); // Or the previous list would come back later.
		return false;
	}
}

/** Returns what is saved and not too old. Anything else in its place is deleted. */
export function read(now = Date.now()): Saved | undefined {
	try {
		const text = localStorage.getItem(key);
		if (text === null) return undefined;
		const { version: savedVersion, ...saved } = JSON.parse(text) as Saved & { version: number };
		const age = now - saved.loadedAt;
		// A list from the future means that the clock was wrong, so its age is unknown.
		if (savedVersion === version && age > -clockCorrection && age < keepFor) return saved;
	} catch {
		// Blocked, or not ours.
	}
	remove();
	return undefined;
}

/** Whether a list is so old that it should come from MAL again. */
export function isOld(saved: Saved, now = Date.now()): boolean {
	return now - saved.loadedAt >= freshFor;
}

/** Whether event says that another tab deleted what was saved. */
export function wasRemoved(event: StorageEvent): boolean {
	return event.newValue === null && (event.key === key || event.key === null);
}

export function remove(): void {
	try {
		localStorage.removeItem(key);
	} catch {
		// Blocked, so there is nothing to delete.
	}
}
