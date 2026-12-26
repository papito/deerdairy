import { dayName } from "../clock.svelte.ts";
import { day, firstDay, monthOf, range } from "../dates.ts";
import { m } from "../paraglide/messages.js";
import type { Tag } from "../server.svelte.ts";
import type { Place } from "../trail.svelte.ts";

/** What the date range shows at first. */
export const thisMonth = (today: string) => ({ from: firstDay(monthOf(today)), to: today });

/** The title of a list, which the button that leads back to it also shows. Other screens do not need one. */
export function titleOf(place: Place | undefined, tags: Map<string, Tag>): string | undefined {
	switch (place?.screen) {
		case "day":
			return place.day ? dayName(place.day) : m.today();
		case "deleted":
			return m.deleted_title();
		case "list": {
			const { from, to, tag } = place;
			if (from && to) return range(from, to);
			if (from) return m.range_since({ date: day(from) });
			if (to) return m.range_until({ date: day(to) });
			return tags.get(tag ?? "")?.name ?? m.range_all();
		}
	}
}
