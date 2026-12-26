const dayFormat = new Intl.DateTimeFormat(navigator.language, { dateStyle: "long", timeZone: "UTC" });
const fullDayFormat = new Intl.DateTimeFormat(navigator.language, { dateStyle: "full", timeZone: "UTC" });
const dateAndTimeFormat = new Intl.DateTimeFormat(navigator.language, { dateStyle: "full", timeStyle: "short" });

/** Follows the language and region of the browser, not the language of the UI. */
export const dateAndTime = (date: Date) => dateAndTimeFormat.format(date);

/** Formats a calendar day such as "2026-12-24", which has no time zone. */
export const day = (text: string) => dayFormat.format(new Date(`${text}T00:00Z`));

/** Like day, with the day of the week. */
export const fullDay = (text: string) => fullDayFormat.format(new Date(`${text}T00:00Z`));

/** The calendar day of a moment where the writer is, such as "2026-12-24". */
export function localDay(moment = new Date()) {
	const [year, month, date] = [moment.getFullYear(), moment.getMonth() + 1, moment.getDate()].map((part) => String(part).padStart(2, "0"));
	return `${year}-${month}-${date}`;
}

export const today = () => new Intl.DateTimeFormat(navigator.language, { dateStyle: "long" }).format();
