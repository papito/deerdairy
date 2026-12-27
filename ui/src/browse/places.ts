import { dayName } from "../clock.svelte.ts";
import { day, firstDay, monthOf, range } from "../dates.ts";
import { m } from "../paraglide/messages.js";
import type { Range, Tag } from "../server.svelte.ts";
import type { List, Place } from "../trail.svelte.ts";

export const everything: List = { screen: "list", tags: [], text: "" };

/** Search ignores all other characters, so a text without any of these finds everything. */
export const hasWords = (text: string) => /[\p{L}\p{N}\p{So}]/u.test(text);

/** What to ask the server for. */
export const rangeOf = ({ from, to, tags, text }: List): Range => ({ from, to, tags, text: hasWords(text) ? text.trim() : "" });

/** What the date range shows at first. */
export const thisMonth = (today: string) => ({ from: firstDay(monthOf(today)), to: today });

export function datesOf({ from, to }: Range): string | undefined {
	if (from && to) return range(from, to);
	if (from) return m.range_since({ date: day(from) });
	if (to) return m.range_until({ date: day(to) });
}

/** The title of a list, which the button that leads back to it also shows. Other screens do not need one. */
export function titleOf(place: Place | undefined, tags: Map<string, Tag>): string | undefined {
	switch (place?.screen) {
		case "day":
			return place.day ? dayName(place.day) : m.today();
		case "deleted":
			return m.deleted_title();
		case "list":
			if (hasWords(place.text)) return m.search_title();
			return datesOf(place) ?? (place.tags.flatMap((id) => tags.get(id)?.name ?? []).join(", ") || m.range_all());
	}
}
