import type { Filters, Pick, Problem, Titles } from './api';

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

/** What to tell someone who still sees the picks from before a change of the filters or a hidden anime. */
export function updateMessage(problem: Problem): Message {
	const { title, text } = message(problem, '');
	return {
		title: 'Couldn’t update your picks',
		text: `They don’t have your last change yet. ${title}. ${text}`
	};
}

/** What to tell someone whose picks still use the saved list, because loading it again failed. */
export function reloadMessage(problem: Problem, loadedAt: number, now = Date.now()): Message {
	const still = `so these picks still use your list from ${day(loadedAt, now)}.`;
	const again = `Try again ${wait(problem.retryAfterSeconds)}.`;
	return { title: 'Couldn’t reload your list', text: text() };

	function text(): string {
		switch (problem.code) {
			case 'user_not_found':
				return `MyAnimeList no longer has a user with this name, ${still}`;
			case 'list_private':
				return `It’s private now, ${still} You can make it public in your MyAnimeList settings, then try again.`;
			case 'list_empty':
				return `It’s empty now, ${still}`;
			case 'mal_unavailable':
				return `MyAnimeList isn’t responding, ${still} ${again}`;
			case 'busy':
				return `Tsugimi is busy right now, ${still} ${again}`;
			case 'rate_limited':
				return `This connection has sent a lot of requests, ${still} ${again}`;
			case 'offline':
				return `Tsugimi can’t be reached, ${still} Check your internet connection, then try again.`;
			case 'bad_request':
			case 'unknown':
				return `Something went wrong, ${still} ${again}`;
		}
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

/** The title that most visitors know. */
export function name(anime: Titles): string {
	return anime.englishTitle ?? anime.title;
}

const types: Record<string, string> = {
	tv: 'TV',
	ona: 'ONA',
	ova: 'OVA',
	movie: 'Movie',
	special: 'Special',
	tv_special: 'TV special'
};

/** "TV, 12 episodes, 2019", without what is unknown. */
export function facts(pick: Pick): string {
	const episodes = pick.type === 'movie' ? undefined : pick.episodes;
	return [
		types[pick.type],
		episodes && `${episodes} ${episodes === 1 ? 'episode' : 'episodes'}`,
		pick.airing && 'still airing',
		pick.year
	]
		.filter(Boolean)
		.join(', ');
}

/** "+ 3 sequels, 49 episodes in total", so that nobody is surprised by them later. */
export function sequels({ sequels, sequelMovies, totalEpisodes, totalIsMinimum }: Pick): string {
	if (!sequels) return '';
	const s = sequels === 1 ? '' : 's';
	if (sequels === sequelMovies) return `+ ${sequels} sequel movie${s}`;
	const total = totalEpisodes
		? `, ${totalEpisodes}${totalIsMinimum ? '+' : ''} episodes in total`
		: '';
	return `+ ${sequels} sequel${s}${total}`;
}

/** Why it was picked, in parts of which every second one is a name: "Because you liked ", "A", ... */
export function reason(pick: Pick): string[] {
	const { because, more, sharedGenres } = pick;
	if (because) {
		const [first, second] = because.map(name);
		const names = second ? [first, more ? ', ' : ' and ', second] : [first];
		return ['Because you liked ', ...names, more ? ` and ${more} more` : ''];
	}
	if (sharedGenres) {
		const [first, second] = sharedGenres;
		return ['Shares ', ...(second ? [first, ' and ', second] : [first]), ' with anime you liked'];
	}
	return [];
}

export const lengths = {
	movie: 'Movie',
	short: 'Up to 14 episodes',
	medium: '15 to 30 episodes',
	long: '31 to 60 episodes',
	very_long: '61 or more episodes'
} satisfies Record<NonNullable<Filters['length']>, string>;

export const popularities = {
	well_known: 'Well-known',
	lesser_known: 'Lesser-known',
	hidden_gems: 'Hidden gems'
} satisfies Record<NonNullable<Filters['popularity']>, string>;

export interface ActiveFilter {
	label: string;
	without: Partial<Filters>; // The change that removes it.
}

/** The filters that are on, each with how to remove it. */
export function activeFilters({
	length,
	popularity,
	hidePlanned,
	genres
}: Filters): ActiveFilter[] {
	return [
		...(length ? [{ label: lengths[length], without: { length: undefined } }] : []),
		...(popularity
			? [{ label: popularities[popularity], without: { popularity: undefined } }]
			: []),
		...(hidePlanned ? [{ label: 'Planned hidden', without: { hidePlanned: false } }] : []),
		...genres.map((genre) => ({
			label: genre.name,
			without: { genres: genres.filter((other) => other !== genre) }
		}))
	];
}

/** What to say above a tab's picks when filters leave fewer than fit there. */
export function narrow(count: number): string {
	if (!count) return 'Nothing in this tab fits your filters. Try removing one.';
	return `Only ${count} ${count === 1 ? 'pick fits' : 'picks fit'} your filters. Remove one to see more.`;
}
