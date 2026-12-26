// All of this follows the language and region of the browser, not the language of the UI. A calendar day such as "2026-12-24" has
// no time zone, so everything about days is calculated in UTC, where every day has 24 hours.

const language = navigator.language;

/** The months of the page are always Gregorian, like the stored days. */
const format = (options: Intl.DateTimeFormatOptions) => new Intl.DateTimeFormat(language, { calendar: "gregory", timeZone: "UTC", ...options });
const midnight = (day: string) => new Date(`${day}T00:00Z`);
const formatter = (options: Intl.DateTimeFormatOptions) => {
	const { format: write } = format(options);
	return (day: string) => write(midnight(day));
};

const local = { calendar: "gregory", dateStyle: "long" } as const;
const longFormat = format({ dateStyle: "long" });
const numberFormat = new Intl.NumberFormat(language, { useGrouping: false });

/** Made each time, because a format keeps the time zone in which it was made. */
export const dateAndTime = (date: Date) => new Intl.DateTimeFormat(language, { ...local, dateStyle: "full", timeStyle: "short" }).format(date);
export const today = () => new Intl.DateTimeFormat(language, local).format();

export const day = formatter({ dateStyle: "long" });
/** Like day, with the day of the week. */
export const fullDay = formatter({ dateStyle: "full" });
/** Like fullDay, without the year. */
export const dayInYear = formatter({ weekday: "long", month: "long", day: "numeric" });
export const monthAndYear = formatter({ month: "long", year: "numeric" });
export const weekday = formatter({ weekday: "long" });
export const weekdayLetter = formatter({ weekday: "narrow" });
export const dayOfMonth = (day: string) => numberFormat.format(Number(day.slice(8)));
export const range = (from: string, to: string) => (from > to ? `${day(from)} – ${day(to)}` : longFormat.formatRange(midnight(from), midnight(to)));

/** The calendar day of a moment where the writer is, such as "2026-12-24". */
export function localDay(moment = new Date()) {
	const [year, month, date] = [moment.getFullYear(), moment.getMonth() + 1, moment.getDate()].map((part) => String(part).padStart(2, "0"));
	return `${year}-${month}-${date}`;
}

const write = (date: Date) => date.toISOString().slice(0, 10);

export function addDays(day: string, count: number) {
	const date = midnight(day);
	date.setUTCDate(date.getUTCDate() + count);
	return write(date);
}

export const monthOf = (day: string) => day.slice(0, 7);
export const firstDay = (month: string) => `${month}-01`;
export const lastDay = (month: string) => addDays(addMonths(firstDay(month), 1), -1);

/** The months that the calendar can show. The server accepts only years with four digits, and a month also shows days of its neighbors. */
export const [earliestMonth, latestMonth] = ["1000-02", "9999-11"] as const;
export const toCalendar = (month: string) => (month < earliestMonth ? earliestMonth : month > latestMonth ? latestMonth : month);

/** Returns the same day in another month, or its last day if it is shorter. */
export function addMonths(day: string, count: number) {
	const date = midnight(firstDay(monthOf(day)));
	date.setUTCMonth(date.getUTCMonth() + count + 1, 0);
	date.setUTCDate(Math.min(Number(day.slice(8)), date.getUTCDate()));
	return write(date);
}

/** How many days have passed since the week began. weekStart is 1 for Monday, up to 7 for Sunday. */
export const dayInWeek = (day: string, weekStart: number) => (midnight(day).getUTCDay() - weekStart + 7) % 7;

/** All weeks that have a day of the month. */
export function weeksOf(month: string, weekStart: number): string[][] {
	const weeks = [];
	for (let day = addDays(firstDay(month), -dayInWeek(firstDay(month), weekStart)); day <= lastDay(month); day = addDays(day, 7)) {
		const start = day;
		weeks.push(Array.from({ length: 7 }, (_, i) => addDays(start, i)));
	}
	return weeks;
}

// From Unicode CLDR 49, for browsers without getWeekInfo, such as Firefox before version 153. Everywhere else, the
// week starts on Monday, except in the Maldives.
const sunday = "AG AS BD BR BS BT BW BZ CA CO DM DO ET GT GU HK HN ID IL IN IS JM JP KE KH KR LA MH MM MO MT MX MZ NI NP PA PE PH PK PR PT PY SA SG SV TH TT TW UM US VE VI WS YE ZA ZW";
const saturday = "AF BH DJ DZ EG IQ IR JO KW LY OM QA SD SY";

type Week = { firstDay: number };

/** The first day of the week in the region of a language such as "en-US": 1 for Monday, up to 7 for Sunday. */
export function weekStartOf(language: string): number {
	const locale = new Intl.Locale(language) as Intl.Locale & { getWeekInfo?: () => Week; weekInfo?: Week };
	const week = locale.getWeekInfo?.() ?? locale.weekInfo;
	if (week) return week.firstDay;
	const { region = "" } = locale.maximize();
	if (sunday.includes(region)) return 7;
	if (saturday.includes(region)) return 6;
	return region === "MV" ? 5 : 1;
}

/** From Monday to Sunday, as in the settings. */
export const weekdays = ["monday", "tuesday", "wednesday", "thursday", "friday", "saturday", "sunday"];

/** Takes the setting. */
export const weekStartFrom = (chosen = "automatic") => (chosen === "automatic" ? weekStartOf(language) : weekdays.indexOf(chosen) + 1);
