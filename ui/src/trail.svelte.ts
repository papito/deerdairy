import type { Listing } from "./listing.svelte.ts";
import { server } from "./server.svelte.ts";

export type Place =
	/** Without a day, it is today, also after midnight. */
	| { screen: "day"; day?: string }
	| List
	/** Without an identifier, it is a new entry on this date. */
	| { screen: "entry"; id?: string; date: string }
	| { screen: "deleted" }
	| { screen: "settings" };

/** Without limits, tags and text, the list has all entries. The text is as the writer typed it in the search field. */
export type List = { screen: "list"; from?: string; to?: string; tags: string[]; text: string };

export type Screen = {
	/** Keeps the place in a list for when the writer comes back. */
	remember?: () => void;
	/** Goes back one of the steps inside the screen, and returns whether there was one. */
	goBackWithin?: () => boolean;
	/** Something is unfinished inside the screen, so a shortcut must not leave it. */
	isBusy?: () => boolean;
	/** Moves the focus to the first entry, as soon as there is one. */
	enter?: () => void;
};

type Step = { number: number; place: Place };

/** How many lists look the same when the writer comes back to them. Older ones start at the top again. */
const mostListings = 10;

// The browser keeps the numbers of an earlier unlock and of an earlier load of the page, so they must differ.
let lastNumber = crypto.getRandomValues(new Uint32Array(1))[0]!;

/**
 * Trail is where the writer has been since unlocking. The browser gets only a number for each step, because its history outlives
 * the open journal.
 */
export class Trail {
	#steps = $state.raw<Step[]>([]);
	#at = $state(0);
	/** Where the browser is. This differs from #at while the writer is asked whether to leave an entry. */
	#browserAt = 0;
	/** What happens once the writer may leave. */
	#next?: (isGone: boolean) => void;
	/** The browser goes back a moment after it is told to. Until then, a new place has to wait. */
	#isGoingBack = false;
	#waiting?: Place;
	#listings = new Map<string, Listing<any, any, any>>();
	/** What is on the right side now. */
	screen = $state.raw<Screen>();
	/** The entry that the writer left last. */
	lastEntry?: string;

	constructor(first: Place) {
		history.scrollRestoration = "manual"; // the lists do it, because the browser is too early
		this.#steps = [{ number: ++lastNumber, place: first }];
		history.replaceState(lastNumber, "");
	}

	get current(): Step {
		return this.#steps[this.#at]!;
	}

	/** The last day or list before the current place, or the current place itself. */
	get list(): Extract<Place, { screen: "day" }> | List {
		for (let i = this.#at; i >= 0; i--) {
			const { place } = this.#steps[i]!;
			if (place.screen === "day" || place.screen === "list") return place;
		}
		return { screen: "day" };
	}

	get previous(): Place | undefined {
		return this.#steps[this.#at - 1]?.place;
	}

	/** Stays if the writer does not want to leave an entry that cannot be saved. */
	go(place: Place) {
		if (this.#isGoingBack) {
			this.#waiting = place;
			return;
		}
		if (place.screen !== "entry" && isSame(place, this.current.place)) return;
		void this.#leave((isGone) => {
			const step = { number: ++lastNumber, place };
			const replaces = isGone && this.#browserAt === this.#at;
			this.#steps = [...this.#steps.slice(0, this.#browserAt + (replaces ? 0 : 1)), step];
			this.#at = this.#browserAt = this.#steps.length - 1;
			if (replaces) history.replaceState(step.number, "");
			else history.pushState(step.number, "");
		});
	}

	/** Shows something else instead, for example another range. Back does not return to what was there before. */
	change(place: Place) {
		this.#steps = this.#steps.with(this.#at, { ...this.current, place });
	}

	/** Does nothing while the browser is still moving through its history, because a second step could lead out of the app, or nowhere. */
	back() {
		if (this.#isGoingBack || this.#browserAt !== this.#at) return;
		this.#isGoingBack = true;
		history.back();
	}

	/** Goes where the browser has gone. */
	follow(number: unknown) {
		this.#follow(number);
		this.#isGoingBack = false;
		const place = this.#waiting;
		this.#waiting = undefined;
		if (place) this.go(place);
	}

	#follow(number: unknown) {
		const to = this.#steps.findIndex((step) => step.number === number);
		if (to < 0) {
			// This is a step from before the last lock or reload, or an entry that is gone. There is nothing to show for it.
			this.#browserAt = this.#at;
			history.replaceState(this.current.number, "");
			return;
		}
		this.#browserAt = to;
		if (to === this.#at) return;
		if (this.screen?.goBackWithin?.()) {
			this.#returnBrowser();
			return;
		}
		void this.#leave((isGone) => {
			if (isGone) this.#steps = this.#steps.toSpliced(this.#at, 1);
			this.#at = this.#browserAt = isGone && to > this.#at ? to - 1 : to;
		});
	}

	/** Returns a list of the current place as the writer left it, or makes a new one. */
	listing<Made extends Listing<any, any, any>>(name: string, make: () => Made): Made {
		const key = `${this.current.number} ${name}`;
		const found = (this.#listings.get(key) as Made | undefined) ?? make();
		this.#listings.delete(key);
		this.#listings.set(key, found);
		if (this.#listings.size > mostListings) this.#listings.delete(this.#listings.keys().next().value!);
		return found;
	}

	async #leave(next: (isGone: boolean) => void) {
		const isAsking = !!this.#next;
		this.#next = next; // the latest choice counts
		if (isAsking) return;
		const { place } = this.current;
		const { writing } = server;
		const leaves = !writing || (await writing.mayGoOn());
		const chosen = this.#next;
		this.#next = undefined;
		if (!leaves) return this.#returnBrowser();
		const isGone = place.screen === "entry" && (!writing || writing.isGone);
		if (place.screen === "entry" && writing && !isGone) {
			this.change({ ...place, id: writing.id });
			this.lastEntry = writing.id;
		}
		this.screen?.remember?.();
		chosen(isGone);
	}

	#returnBrowser() {
		if (this.#browserAt !== this.#at) history.go(this.#at - this.#browserAt);
	}
}

const isSame = (a: Place, b: Place) => JSON.stringify(a) === JSON.stringify(b);
