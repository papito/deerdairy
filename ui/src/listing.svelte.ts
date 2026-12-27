import { errorText } from "./errors.ts";

/** One answer of the server with a part of a list. */
export type Page<Item> = { entries: Item[]; total: number; next?: { date: string } };

type Part<Item> = {
	/** What the page before had in next. */
	after?: { date: string };
	/** Missing if the part is too far away from what the writer looks at. */
	items?: Item[];
	/** Which refresh the items are from. */
	version?: number;
	/** The height in pixels before the items were dropped. */
	height?: number;
};

/** How many parts are on the page at a time: up to 500 entries. The browser's own search finds only these. */
const shownParts = 5;

type Load<Answer, Query> = (after: { date: string } | undefined, query: Query, signal: AbortSignal) => Promise<Answer>;

/** Listing is a list of any length, of which only the parts around the visible one are in memory. */
export class Listing<Item, Answer extends Page<Item> = Page<Item>, Query = undefined> {
	parts = $state.raw<Part<Item>[]>([{}]);
	/** The newest answer, for what it says about the whole list. */
	answer = $state.raw<Answer>();
	failure = $state("");
	/** The list is still the one from before the last change of the query. */
	isChanging = $state(false);
	/** Where the writer was in the list. */
	position?: { scroll: number; id?: string; top: number };

	#load: Load<Answer, Query>;
	#query: Query;
	#request?: AbortController;
	#version = 0;
	#start = 0;
	#isLoading = false;

	constructor(load: Load<Answer, Query>, ...[query]: Query extends undefined ? [] : [Query]) {
		this.#load = load;
		this.#query = query as Query;
	}

	/** Shows the old list until the first answer to the new query is there. */
	change(query: Query) {
		if (JSON.stringify(query) === JSON.stringify(this.#query)) return;
		this.#query = query;
		this.isChanging = true;
		this.refresh();
	}

	/** Shows nothing until the list is loaded again. */
	restart() {
		this.#clear();
		this.refresh();
	}

	stop() {
		this.#request?.abort();
	}

	#clear() {
		this.parts = [{}];
		this.answer = undefined;
		this.position = undefined;
		this.#start = 0;
	}

	/** Loads everything on the page again, and shows the old state until then. */
	refresh() {
		this.#version++;
		this.failure = "";
		this.stop();
		void this.#fill();
	}

	/** Loads the parts around the visible one, and drops those far away from it. heightOf returns nothing for a part that must stay. */
	look(visible: number, heightOf: (part: number) => number | undefined) {
		const start = Math.max(0, visible - Math.floor(shownParts / 2));
		if (start === this.#start) return;
		this.#start = start;
		this.parts = this.parts.map((part, i) => {
			const height = part.items && !this.#isNear(i) ? heightOf(i) : undefined;
			return height === undefined ? part : { after: part.after, height };
		});
		void this.#fill();
	}

	#isNear = (i: number) => i >= this.#start && i < this.#start + shownParts;

	/** One part after the other, because each says where the next one begins. */
	async #fill() {
		if (this.#isLoading) return; // it goes on until nothing is missing
		this.#isLoading = true;
		let i;
		while ((i = this.isChanging ? 0 : this.parts.findIndex((part, i) => part.version !== this.#version && (part.items || this.#isNear(i)))) >= 0) {
			const version = this.#version;
			const { signal } = (this.#request = new AbortController());
			try {
				const answer = await this.#load(this.parts[i]!.after, this.#query, signal);
				if (version !== this.#version) continue;
				this.#finishChange();
				this.#put(i, answer);
			} catch (error) {
				if (version !== this.#version) continue;
				if (signal.aborted) break;
				this.#finishChange();
				this.failure = errorText(error);
				break;
			}
		}
		this.#isLoading = false;
	}

	#finishChange() {
		if (this.isChanging) this.#clear();
		this.isChanging = false;
	}

	#put(i: number, answer: Answer) {
		const parts = this.parts.with(i, { after: this.parts[i]!.after, items: answer.entries, version: this.#version });
		if (!answer.next) parts.length = i + 1;
		else if (JSON.stringify(parts[i + 1]?.after) !== JSON.stringify(answer.next)) parts[i + 1] = { ...parts[i + 1], after: answer.next, version: undefined };
		this.parts = parts;
		this.answer = answer;
	}
}
