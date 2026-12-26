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

/** Listing is a list of any length, of which only the parts around the visible one are in memory. */
export class Listing<Item, Answer extends Page<Item> = Page<Item>> {
	parts = $state.raw<Part<Item>[]>([{}]);
	/** The newest answer, for what it says about the whole list. */
	answer = $state.raw<Answer>();
	failure = $state("");
	/** Where the writer was in the list. */
	position?: { scroll: number; id?: string; top: number };

	#load: (after?: { date: string }) => Promise<Answer>;
	#version = 0;
	#start = 0;
	#isLoading = false;

	constructor(load: (after?: { date: string }) => Promise<Answer>) {
		this.#load = load;
	}

	/** Loads everything on the page again, and shows the old state until then. */
	refresh() {
		this.#version++;
		this.failure = "";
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
		while ((i = this.parts.findIndex((part, i) => part.version !== this.#version && (part.items || this.#isNear(i)))) >= 0) {
			const version = this.#version;
			try {
				const answer = await this.#load(this.parts[i]!.after);
				if (version === this.#version) this.#put(i, answer);
			} catch (error) {
				if (version !== this.#version) continue;
				this.failure = errorText(error);
				break;
			}
		}
		this.#isLoading = false;
	}

	#put(i: number, answer: Answer) {
		const parts = this.parts.with(i, { after: this.parts[i]!.after, items: answer.entries, version: this.#version });
		if (!answer.next) parts.length = i + 1;
		else if (JSON.stringify(parts[i + 1]?.after) !== JSON.stringify(answer.next)) parts[i + 1] = { ...parts[i + 1], after: answer.next, version: undefined };
		this.parts = parts;
		this.answer = answer;
	}
}
