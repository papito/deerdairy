import { dayInYear, fullDay, localDay } from "./dates.ts";
import { m } from "./paraglide/messages.js";

/** Computers sleep, and people travel, so waiting for midnight is not enough. */
const longestWait = 30_000;

/** Knows the writer's current day, even if the page stays open for days. */
class Clock {
	today = $state(localDay());
	/** At most half a minute old. */
	now = $state(Date.now());
	#timer?: number;

	constructor() {
		this.look();
		for (const event of ["focus", "pageshow", "visibilitychange"]) addEventListener(event, this.look, { capture: true });
	}

	look = () => {
		const now = new Date();
		this.today = localDay(now);
		this.now = now.getTime();
		clearTimeout(this.#timer);
		const nextDay = new Date(now.getFullYear(), now.getMonth(), now.getDate() + 1);
		this.#timer = window.setTimeout(this.look, Math.min(nextDay.getTime() - now.getTime(), longestWait));
	};
}

export const clock = new Clock();

/** Without the year if it is the current one. */
export const dayName = (day: string) => (day.slice(0, 4) === clock.today.slice(0, 4) ? dayInYear(day) : fullDay(day));

/**
 * The shortest time that something is still kept. It is removed only when the journal is unlocked, so it can still be there after
 * that time.
 */
export function timeLeft(until: string) {
	const hours = Math.floor((Date.parse(until) - clock.now) / 3_600_000);
	if (hours >= 24) return m.left_days({ number: Math.floor(hours / 24) });
	return hours > 0 ? m.left_hours({ number: hours }) : m.left_none();
}
