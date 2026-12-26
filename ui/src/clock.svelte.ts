import { dayInYear, fullDay, localDay } from "./dates.ts";

/** Computers sleep, and people travel, so waiting for midnight is not enough. */
const longestWait = 30_000;

/** Knows the writer's current day, even if the page stays open for days. */
class Clock {
	today = $state(localDay());
	#timer?: number;

	constructor() {
		this.look();
		for (const event of ["focus", "pageshow", "visibilitychange"]) addEventListener(event, this.look, { capture: true });
	}

	look = () => {
		const now = new Date();
		this.today = localDay(now);
		clearTimeout(this.#timer);
		const nextDay = new Date(now.getFullYear(), now.getMonth(), now.getDate() + 1);
		this.#timer = window.setTimeout(this.look, Math.min(nextDay.getTime() - now.getTime(), longestWait));
	};
}

export const clock = new Clock();

/** Without the year if it is the current one. */
export const dayName = (day: string) => (day.slice(0, 4) === clock.today.slice(0, 4) ? dayInYear(day) : fullDay(day));
