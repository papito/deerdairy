import type { Page } from "@playwright/test";
import { m } from "../src/paraglide/messages.js";
import {
	addEntry, alert, allTags, answerOf, ask, checkScreen, click, createJournal, editor, entries, expect, expectLocked, expectOpen, expectSaved, goBack, lock, looks,
	newId, openEntry, setVisibility, showAll, sidebar, startEntry, staysInHistory, type Tags, tabTo, tagField, test, unlock,
} from "./app.ts";

const colors = ["red", "orange", "yellow", "lime", "green", "teal", "sky", "blue", "indigo", "purple", "pink", "brown"];
const title = (page: Page) => page.getByRole("main").getByRole("heading", { level: 1 }).first();
const about = (page: Page) => page.getByRole("main").getByRole("status").first();
const grid = (page: Page) => page.getByRole("grid");
/** A day on the calendar, for example "December 24". */
const day = (page: Page, name: string) => grid(page).getByRole("gridcell", { name: new RegExp(`\\b${name},`) });
const tagRow = (page: Page, name: string) => sidebar(page).getByRole("button", { name: new RegExp(`^${name} \\d`) });

/** Opens a journal at a moment that stays the same for the page, except that its clock goes on. */
async function openAt(openTab: () => Promise<Page>, time: string) {
	const page = await openTab();
	await page.clock.install({ time: new Date(time) });
	await page.reload();
	await createJournal(page);
	return page;
}

const openInDecember = (openTab: () => Promise<Page>) => openAt(openTab, "2026-12-24T12:00:00Z");

for (const look of looks) {
	test.describe(`${look.language}, ${look.theme}`, () => {
		test.use({ settings: look });

		test("the main screen is easy to see, read and click in every state", async ({ openTab }) => {
			test.slow();
			const page = await openInDecember(openTab);
			await expect(page.getByText(m.journal_empty())).toBeVisible();
			await checkScreen(page);
			const long = "A tag with a name of fifty characters, as they say";
			await addEntry(page, "# A walk\n\nto the *river*", { date: "2026-12-24", newTags: [...colors, "Plain", long] });
			await addEntry(page, "", { date: "2026-12-24", newTags: ["Plain"] });
			const { tags } = await allTags(page);
			for (const color of colors) await ask(page, "/api/tags/change", { id: tags.find(({ name }) => name === color)!.id, color, emoji: color === "red" ? "🦌" : "" });
			await page.reload();
			await expect(entries(page)).toHaveCount(2);
			await checkScreen(page);

			// These states end when the window gets narrow, so each one begins again.
			const reach = async (key: string) => {
				await grid(page).locator("[tabindex='0']").focus();
				for (const key of ["ArrowLeft", "ArrowRight"]) await page.keyboard.press(key);
				await page.keyboard.press(key);
			};
			await reach("ArrowRight");
			await page.keyboard.press("ArrowLeft");
			await expect(page.locator("[popover]")).toBeVisible();
			await checkScreen(page);
			await reach("Shift+ArrowUp");
			await expect(grid(page).locator("[aria-selected='true']")).toHaveCount(8);
			await checkScreen(page);
			await click(page, m.range());
			await expect(entries(page)).toHaveCount(2);
			await checkScreen(page);

			await tagRow(page, "red").or(sidebar(page).getByRole("button", { name: /^red / })).first().click();
			await expect(entries(page)).toHaveCount(1);
			await checkScreen(page);
			await click(page, m.tag_edit());
			const dialog = page.getByRole("dialog");
			await dialog.getByRole("radio").nth(3).click();
			await checkScreen(page);
			await dialog.getByRole("textbox").first().fill("PLAIN");
			await click(page, m.save());
			await expect(dialog).toHaveAccessibleName(m.tag_merge_title({ name: "Plain" }));
			await checkScreen(page);
			await click(page, m.cancel());
			await click(page, m.tag_delete());
			await expect(dialog).toHaveAccessibleName(m.tag_delete_title({ name: "red" }));
			await checkScreen(page);
			await page.keyboard.press("Escape");
			await expect(page.locator("dialog")).toHaveCount(0);

			await click(page, m.range_last_month());
			await expect(page.getByText(m.list_tags_empty({ number: 1 }))).toBeVisible();
			await checkScreen(page);
			await page.getByRole("main").getByRole("button", { name: m.tag_remove({ name: "red" }) }).click();
			await expect(page.getByText(m.list_empty())).toBeVisible();
			await expect(title(page)).toBeFocused();

			await page.setViewportSize({ width: 700, height: 600 });
			await click(page, m.sidebar_show());
			await expect(dialog).toBeVisible();
			await checkScreen(page);
		});
	});
}

test("the calendar can be used with the keyboard alone, and names each day's entries and tags", async ({ openTab }) => {
	const page = await openInDecember(openTab);
	await addEntry(page, "One", { date: "2026-12-22", newTags: ["Work", "Home"] });
	await addEntry(page, "Two", { date: "2026-12-22" });
	await addEntry(page, "January", { date: "2027-01-31" });
	await page.reload();

	const now = () => page.evaluate(() => document.activeElement!.getAttribute("aria-label"));
	await tabTo(page, grid(page).locator("[tabindex='0']"));
	expect(await now()).toBe("Thursday, December 24, 2026: 0 entries. Today.");
	for (const [key, label] of [
		["ArrowLeft", /^Wednesday, December 23/], ["ArrowLeft", /^Tuesday, December 22, 2026: 2 entries\. Tags: Work, Home\.$/], ["ArrowUp", /December 15/],
		["ArrowRight", /December 16/], ["Home", /^Sunday, December 13/], ["End", /^Saturday, December 19/], ["ArrowDown", /December 26/],
		["PageDown", /January 26, 2027/], ["ArrowDown", /February 2, 2027/], ["ArrowUp", /January 26/], ["End", /January 30/], ["ArrowRight", /^Sunday, January 31, 2027: 1 entry\.$/],
		["PageDown", /February 28, 2027/], ["PageUp", /January 28/], ["PageUp", /December 28, 2026/], ["PageUp", /November 28/], ["PageDown", /December 28/],
	] as const) {
		await page.keyboard.press(key);
		await expect.poll(now, key).toMatch(label);
		await expect(grid(page).locator("[tabindex='0']")).toHaveCount(1);
	}
	await page.keyboard.press("Enter");
	await expect(title(page)).toHaveText("Monday, December 28, 2026");
	expect(await now()).toMatch(/December 28/);
	await expect(day(page, "December 28")).toHaveAttribute("aria-selected", "true");

	// Shift selects a range, which Enter opens. Without Shift, there is no range anymore.
	await page.keyboard.press("Shift+ArrowLeft");
	await expect(page.getByText(m.calendar_choosing({ range: "December 27 – 28, 2026" }))).toBeVisible();
	await page.keyboard.press("ArrowLeft");
	await expect(grid(page).locator("[aria-selected='true']")).toHaveCount(1);
	for (const key of ["Shift+ArrowUp", "Shift+ArrowRight"]) await page.keyboard.press(key);
	await expect(grid(page).locator("[aria-selected='true']")).toHaveCount(7);
	await expect(title(page)).toHaveText("Monday, December 28, 2026");
	await page.keyboard.press("Enter");
	await expect(title(page)).toHaveText("December 20 – 26, 2026");
	await expect(about(page)).toHaveText(m.entries_on_days({ entries: 2, days: 1 }));

	await expect(grid(page).locator("[tabindex='0']")).toBeFocused();
	await tabTo(page, sidebar(page).getByRole("button", { name: m.today(), exact: true }));
	await tabTo(page, day(page, "December 20"), "Shift+Tab");
});

test("a range can be chosen with the mouse, by typing and with one click", async ({ openTab }) => {
	const page = await openInDecember(openTab);
	for (const date of ["2026-10-02", "2026-11-30", "2026-12-01", "2026-12-24", "2027-01-05"]) await addEntry(page, `On ${date}`, { date });
	await page.reload();
	await day(page, "December 1").click();
	await expect(entries(page)).toHaveText([/On 2026-12-01/]);
	await day(page, "December 24").click({ modifiers: ["Shift"] });
	await expect(title(page)).toHaveText("December 1 – 24, 2026");
	await expect(entries(page)).toHaveText(["On 2026-12-24", "On 2026-12-01"]);
	await day(page, "November 30").click({ modifiers: ["Shift"] });
	await expect(entries(page)).toHaveText(["On 2026-12-01", "On 2026-11-30"]);

	const [from, to] = [page.getByLabel(m.range_from(), { exact: true }), page.getByLabel(m.range_to(), { exact: true })];
	await from.fill("2026-10-01");
	await expect(from).toBeFocused();
	await expect(entries(page)).toHaveCount(3);
	await to.fill("2026-09-01");
	await expect(page.getByText(m.range_reversed())).toBeVisible();
	await to.fill("");
	await expect(title(page)).toHaveText(m.range_since({ date: "October 1, 2026" }));
	await expect(entries(page)).toHaveCount(5);
	for (const [name, count] of [[m.range_week(), 1], [m.range_month(), 2], [m.range_last_month(), 1], [m.range_quarter(), 4], [m.range_all(), 5]] as const) {
		await click(page, name);
		await expect(entries(page)).toHaveCount(count);
		await expect(page.getByRole("button", { name, exact: true })).toHaveAttribute("aria-pressed", "true");
	}
	await click(page, "November 2026");
	await expect(title(page)).toHaveText("November 1 – 30, 2026");
	await click(page, m.list_close());
	await expect(title(page)).toHaveText("Thursday, December 24, 2026");
	await page.getByRole("button", { name: m.day_previous({ date: "Tuesday, December 1" }) }).click();
	await expect(title(page)).toHaveText("Tuesday, December 1, 2026");
	await expect(page.getByRole("button", { name: m.day_next({ date: "Thursday, December 24" }) })).toBeVisible();
});

test("the calendar ends where the possible days do", async ({ openTab }) => {
	const page = await openTab();
	await createJournal(page);
	for (const date of ["1000-01-01", "9999-12-31"]) await addEntry(page, date, { date });
	await page.reload();
	for (const [way, label, edge] of [[m.day_next, "Friday, December 31, 9999", m.calendar_next()], [m.day_previous, "Wednesday, January 1, 1000", m.calendar_previous()]] as const) {
		await page.getByRole("button", { name: way({ date: label }) }).click();
		await expect(title(page)).toHaveText(label);
		await expect(sidebar(page).getByRole("button", { name: edge })).toHaveAttribute("aria-disabled", "true");
		await expect(grid(page).getByRole("gridcell").first()).toBeVisible();
		await click(page, m.today());
	}
});

test("a tag narrows the list, until it is chosen again or gone", async ({ openTab }) => {
	const page = await openInDecember(openTab);
	await addEntry(page, "Old", { date: "2025-05-05", newTags: ["Work"] });
	await addEntry(page, "New", { date: "2026-12-02", newTags: ["Work", "home"] });
	await addEntry(page, "Other", { date: "2026-12-03", newTags: ["Zoo"] });
	await page.reload();
	await expect(sidebar(page).getByRole("listitem")).toHaveText([/home/, /Work/, /Zoo/]);
	await tagRow(page, "Work").click();
	await expect(title(page)).toHaveText("Work");
	await expect(entries(page)).toHaveText([/New/, /Old/]);
	await click(page, m.range_month());
	await expect(entries(page)).toHaveText([/New/]);
	await tagRow(page, "Zoo").click();
	await expect(entries(page)).toHaveText([/Other/]);
	await tagRow(page, "Zoo").click();
	await expect(entries(page)).toHaveCount(2);

	await tagRow(page, "home").click();
	await expect(entries(page)).toHaveCount(1);
	const { tags } = await allTags(page);
	await ask(page, "/api/tags/delete", { id: tags.find(({ name }) => name === "home")!.id });
	await setVisibility(page, "hidden");
	await setVisibility(page, "visible");
	await expect(entries(page)).toHaveText([/Other/, /New/]);
	await expect(tagRow(page, "home")).toHaveCount(0);
});

for (const [name, timezoneId, before, first, second] of [
	["the clock goes forward", "America/New_York", "2026-03-08T04:59:40Z", "Saturday, March 7, 2026", "Sunday, March 8, 2026"],
	["the clock goes back", "America/New_York", "2026-11-02T04:59:40Z", "Sunday, November 1, 2026", "Monday, November 2, 2026"],
	["the clock goes forward at midnight", "America/Santiago", "2026-09-06T03:59:40Z", "Saturday, September 5, 2026", "Sunday, September 6, 2026"],
	["the day has already begun in UTC", "Asia/Tokyo", "2026-12-31T14:59:40Z", "Thursday, December 31, 2026", "Friday, January 1, 2027"],
] as const) {
	test.describe(() => {
		test.use({ timezoneId });

		test(`today changes at midnight, also when ${name}`, async ({ openTab }) => {
			const page = await openAt(openTab, before);
			// Making the journal has taken some seconds.
			await page.clock.setFixedTime(new Date(before));
			await page.reload();
			await page.clock.install({ time: new Date(before) });
			await page.reload();
			await expect(title(page)).toHaveText(first);
			const today = grid(page).locator("[aria-current='date']");
			await expect(today).toHaveAccessibleName(new RegExp(`^${first}`));

			// The month has all of its days, once each.
			const [start, count] = await grid(page).evaluate((table) => {
				const cells = [...table.querySelectorAll("td")].map((cell) => cell.getAttribute("aria-label")!.replace(/:.*/, ""));
				const days = cells.map((label) => Date.parse(`${label} UTC`));
				return [days.every((day, i) => i === 0 || day - days[i - 1]! === 86_400_000), days.length % 7];
			});
			expect([start, count]).toEqual([true, 0]);

			await page.clock.runFor(30_000);
			await expect(title(page)).toHaveText(second);
			await expect(today).toHaveAccessibleName(new RegExp(`^${second}`));
			await startEntry(page);
			await expect(title(page)).toContainText(second);
		});
	});
}

test("today follows the time zone of a computer that travels", async ({ openTab }) => {
	const page = await openAt(openTab, "2026-12-24T20:00:00Z");
	await expect(title(page)).toHaveText("Thursday, December 24, 2026");
	// Only Chromium could change the time zone of an open page, and only without the one from the configuration.
	await page.evaluate(() => {
		const dates = Date.prototype as unknown as Record<string, () => number>;
		for (const part of ["FullYear", "Month", "Date"]) {
			dates[`get${part}`] = function (this: Date) {
				return dates[`getUTC${part}`]!.call(new Date(this.getTime() + 9 * 3_600_000));
			};
		}
	});
	await page.clock.runFor(30_000);
	await expect(title(page)).toHaveText("Friday, December 25, 2026");
	await expect(grid(page).locator("[aria-current='date']")).toHaveAccessibleName(/^Friday, December 25/);
});

for (const [locale, first] of [["en-US", "Sunday"], ["de-DE", "Montag"], ["ar-EG", "السبت"]] as const) {
	test.describe(() => {
		test.use({ locale });

		test(`the week starts on ${first} with the language ${locale}`, async ({ openTab }) => {
			const page = await openInDecember(openTab);
			await expect(grid(page).getByRole("columnheader").first()).toHaveAttribute("abbr", first);
			await expect(grid(page).locator("[aria-current='date']")).toHaveCount(1);
		});
	});
}

test("browsers that do not know the first day of the week get the same answer", async () => {
	const { weekStartOf } = await import("../src/dates.ts");
	const letters = Array.from({ length: 26 }, (_, i) => String.fromCharCode(65 + i));
	const names = new Intl.DisplayNames("en", { type: "region", fallback: "none" });
	const languages = [...letters.flatMap((a) => letters.map((b) => a + b)).filter((region) => names.of(region) && region !== "ZZ").map((region) => `en-${region}`), "de", "en", "pt", "fa"];
	const known = languages.map(weekStartOf);
	const { getWeekInfo } = Intl.Locale.prototype as any;
	try {
		(Intl.Locale.prototype as any).getWeekInfo = undefined;
		expect(languages.map((language) => [language, weekStartOf(language)])).toEqual(languages.map((language, i) => [language, known[i]]));
	} finally {
		(Intl.Locale.prototype as any).getWeekInfo = getWeekInfo;
	}
});

test("a day shows as many tags as fit, and all names beside the calendar", async ({ openTab }) => {
	const page = await openInDecember(openTab);
	await addEntry(page, "Few", { date: "2026-12-08", newTags: ["Plain"] });
	await addEntry(page, "Many", { date: "2026-12-09", newTags: ["Plain", "One", "Two", "Three", "Four", "Five", "Six"] });
	await page.reload();
	const marks = (name: string) => day(page, name).locator(".marks > *");
	await expect(marks("December 8")).toHaveCount(1);
	expect(await marks("December 8").evaluate((mark) => mark.getBoundingClientRect().width)).toBeGreaterThan(4);
	await expect(marks("December 9").last()).toHaveText("+");
	const [cell, last] = [await day(page, "December 9").boundingBox(), await marks("December 9").last().boundingBox()];
	expect(last!.x + last!.width).toBeLessThanOrEqual(cell!.x + cell!.width);
	expect(await marks("December 9").count()).toBeGreaterThan(3);

	const tip = page.locator("[popover]");
	await day(page, "December 9").hover();
	await expect(tip).toContainText("Six");
	const [box, calendar] = [await tip.boundingBox(), await grid(page).boundingBox()];
	expect(box!.x).toBeGreaterThanOrEqual(calendar!.x + calendar!.width);
	// The pointer can move onto it, and Escape closes it.
	await page.clock.pauseAt(await page.evaluate(() => Date.now() + 10_000)); // a slow computer may take longer than the tip waits
	await page.mouse.move(box!.x + 5, box!.y + 5, { steps: 3 });
	await page.clock.runFor(1000);
	await expect(tip).toBeVisible();
	await page.clock.resume();
	await page.keyboard.press("Escape");
	await expect(tip).toHaveCount(0);
	await day(page, "December 9").hover();
	await expect(tip).toContainText("Six");
	await day(page, "December 8").hover();
	await expect(tip).not.toContainText("Six");
	await expect(tip).toContainText("Plain");
	await title(page).hover();
	await expect(tip).toHaveCount(0);
	await day(page, "December 10").hover(); // without tags
	await page.clock.runFor(1000);
	await expect(tip).toHaveCount(0);
});

test("Back in the browser does the same as Back in the app, and the browser learns only a number", async ({ openTab }) => {
	const page = await openInDecember(openTab);
	await addEntry(page, "Secretword", { date: "2026-12-03", newTags: ["Secrettag"] });
	await page.reload();
	await day(page, "December 3").click();
	await expect(entries(page)).toHaveCount(1);
	await tagRow(page, "Secrettag").click();
	await expect(title(page)).toHaveText("Secrettag");
	await openEntry(page, "Secretword");
	await expect(page.getByRole("button", { name: m.back_to({ place: "Secrettag" }) })).toBeVisible();
	await page.goBack();
	await expect(title(page)).toHaveText("Secrettag");
	await expect(entries(page).getByRole("button")).toBeFocused();
	await page.goForward();
	await expect(editor(page)).toHaveText("Secretword");
	await goBack(page);
	await page.goBack();
	await expect(title(page)).toHaveText("Thursday, December 3, 2026");
	await expect(day(page, "December 3")).toHaveAttribute("aria-selected", "true");
	await click(page, m.settings());
	await click(page, m.passphrase_change());
	await staysInHistory(page, async () => {
		await page.goBack();
		await expect(title(page)).toHaveText(m.settings());
	});
	await page.goBack();
	await expect(title(page)).toHaveText("Thursday, December 3, 2026");

	const kept = await page.evaluate(() => [location.href, document.title, typeof history.state, history.state]);
	expect(kept).toEqual([expect.not.stringMatching(/#|\?|2026-/), "Deer Dairy", "number", expect.any(Number)]);
	await lock(page);
	await expectLocked(page);
	for (const go of [() => page.goBack(), () => page.goForward(), () => page.goForward()]) {
		await go();
		await expectLocked(page);
		expect(await page.content()).not.toMatch(/secret(word|tag)/i);
	}
	await unlock(page);
	await expect(title(page)).toHaveText("Thursday, December 24, 2026");
	await page.goBack();
	await expect(title(page)).toHaveText("Thursday, December 24, 2026");
	await day(page, "December 3").click();
	await page.goBack();
	await expect(title(page)).toHaveText("Thursday, December 24, 2026");
});

test("a second click on Back does not break navigation when the app is the first page of its tab", async ({ openTab, context }) => {
	const first = await openTab();
	await createJournal(first);
	await first.getByRole("main").waitFor();
	const opened = context.waitForEvent("page");
	await first.evaluate(() => void open("/", "_blank")); // the copy is unlocked too
	const page = await opened;
	await expectOpen(page);
	expect(await page.evaluate(() => history.length)).toBe(1);
	await startEntry(page);
	await page.route("**/api/entries/save", async (route) => {
		await page.waitForTimeout(500);
		await route.continue();
	});
	await page.keyboard.type("Words");
	await goBack(page);
	await goBack(page);
	await expectOpen(page);
	await startEntry(page);
	await expect(editor(page)).toHaveText("");
});

test("Back in the browser asks before it gives up a new recovery key", async ({ openTab }) => {
	const page = await openTab();
	await createJournal(page);
	await click(page, m.settings());
	await click(page, m.settings_key_make());
	await click(page, m.continue());
	await expect(title(page)).toHaveText(m.key_type_title());
	await staysInHistory(page, async () => {
		await page.goBack();
		await expect(title(page)).toHaveText(m.key_title());
	});
	await page.goBack();
	await expect(title(page)).toHaveText(m.key_leave_title());
	await click(page, m.key_leave_confirm());
	await expect(title(page)).toHaveText(m.settings());
});

const ways: Record<string, (page: Page) => Promise<unknown>> = {
	"Back in the app": goBack,
	"Back in the browser": (page) => page.goBack(),
	"a day": (page) => day(page, "December 3").click(),
	"a tag": (page) => tagRow(page, "Work").click(),
	"the date range": (page) => click(page, m.range()),
	"another new entry": (page) => click(page, m.entry_new()),
	"the settings": (page) => click(page, m.settings()),
	"a search": (page) => page.getByRole("combobox", { name: m.search(), exact: true }).fill("older"),
	"the drawer": async (page) => {
		await page.setViewportSize({ width: 600, height: 700 });
		await click(page, m.sidebar_show());
		await day(page, "December 3").click();
	},
};

for (const [name, leave] of Object.entries(ways)) {
	test(`a text that cannot be saved is not lost by going to ${name}`, async ({ openTab }) => {
		const page = await openInDecember(openTab);
		await addEntry(page, "Older", { date: "2026-12-03", newTags: ["Work"] });
		await page.reload();
		await startEntry(page);
		await page.route("**/api/entries/save", (route) => route.fulfill({ status: 507, json: { error: "disk_full" } }));
		await page.keyboard.type("Precious");
		const question = page.getByRole("dialog", { name: m.leave_title() });
		for (let i = 0; i < 2; i++) {
			await staysInHistory(page, async () => {
				await leave(page);
				await question.getByRole("button", { name: m.leave_stay() }).click();
			});
			await expect(page.locator("dialog[aria-labelledby]")).toHaveCount(0);
			await expect(editor(page)).toHaveText("Precious");
		}
		await page.unroute("**/api/entries/save");
		await leave(page);
		await expect(editor(page).filter({ hasText: "Precious" })).toHaveCount(0);
		await expect.poll(async () => (await ask(page, "/api/entries/list")).entries[0].firstLine).toBe("Precious");
	});
}

test("an answer that comes late never replaces a newer one", async ({ openTab }) => {
	const page = await openInDecember(openTab);
	for (const date of ["2026-12-01", "2026-12-02", "2026-11-03"]) await addEntry(page, `On ${date}`, { date, newTags: [`Tag ${date}`] });
	await page.reload();
	await expect(tagRow(page, "Tag 2026-12-01")).toBeVisible();
	const release: (() => void)[] = [];
	const hold = (page: Page, path: string) =>
		page.route(path, async (route) => {
			const response = await answerOf(route);
			await new Promise<void>((resolve) => release.push(resolve));
			await route.fulfill({ response });
		}, { times: 1 });
	await hold(page, "**/api/day");
	await day(page, "December 1").click();
	await expect.poll(() => release.length).toBe(1);
	await day(page, "December 2").click();
	await expect(entries(page)).toHaveText([/On 2026-12-02/]);
	await hold(page, "**/api/calendar");
	await click(page, m.calendar_previous());
	await expect.poll(() => release.length).toBe(2);
	await click(page, m.calendar_next());
	await expect(day(page, "December 2")).toHaveAccessibleName(/1 entry/);
	const late = Promise.all(["**/api/day", "**/api/calendar"].map((path) => page.waitForResponse(path)));
	for (const answer of release) answer();
	await late;
	await page.evaluate(() => new Promise(requestAnimationFrame));
	await expect(title(page)).toHaveText("Wednesday, December 2, 2026");
	await expect(entries(page)).toHaveText([/On 2026-12-02/]);
	await expect(day(page, "December 2")).toHaveAccessibleName(/1 entry/);
});

test("everything on the screen follows what is written here and in another tab", async ({ openTab }) => {
	const page = await openTab();
	await createJournal(page);
	const today = grid(page).locator("[aria-current='date']");
	await startEntry(page);
	await page.keyboard.type("First");
	await tagField(page).fill("Work");
	await page.keyboard.press("Enter");
	await expect(today).toHaveAccessibleName(/1 entry\. .*Work/);
	await expect(tagRow(page, "Work")).toHaveAccessibleName(/1 entry/);
	await expectSaved(page);
	await goBack(page);
	await expect(entries(page)).toHaveText([/First/]);

	const other = await openTab();
	await unlock(other);
	await expectOpen(other);
	await setVisibility(page, "hidden");
	await addEntry(other, "Second", { newTags: ["Work", "Home"] });
	await setVisibility(page, "visible");
	await expect(entries(page)).toHaveText([/First/, /Second/]);
	await expect(today).toHaveAccessibleName(/2 entries\. .*Home/);
	await expect(tagRow(page, "Work")).toHaveAccessibleName(/2 entries/);

	// Two windows can also be visible side by side.
	await addEntry(other, "Third");
	await page.evaluate(() => window.dispatchEvent(new Event("focus")));
	await expect(entries(page)).toHaveCount(3);
});

/** Lets the page see a list of any length without a server that has it. */
async function pretendEntries(page: Page, count: number) {
	const all = Array.from({ length: count }, (_, i) => ({ id: newId(), firstLine: `Entry ${i}`, date: new Date(Date.UTC(2026, 11, 24 - Math.floor(i / 7))).toISOString().slice(0, 10), tags: [] }));
	await page.route("**/api/entries/list", (route) => {
		const { after } = route.request().postDataJSON();
		const start = after ? all.findIndex(({ id }) => id === after.entry) + 1 : 0;
		const entries = all.slice(start, start + 100);
		const last = entries.at(-1)!;
		return route.fulfill({ json: { entries, total: all.length, days: Math.ceil(all.length / 7), next: start + 100 < all.length ? { entry: last.id, date: last.date } : undefined } });
	});
	return all;
}

test("a list of thousands stays small on the page, and keeps its place", async ({ openTab }) => {
	const page = await openInDecember(openTab);
	const all = await pretendEntries(page, 3000);
	await showAll(page);
	await expect(entries(page)).toHaveCount(500);
	const scroll = (to: "scrollHeight" | "top") => page.evaluate((to) => scrollTo(0, to === "top" ? 0 : document.body.scrollHeight), to);
	const last = entries(page).filter({ hasText: "Entry 2999" });
	await expect(async () => {
		await scroll("scrollHeight");
		await expect(last).toBeVisible({ timeout: 100 });
	}).toPass();
	expect(await entries(page).count()).toBeLessThanOrEqual(500);
	// Every day has one title, although the parts of the list begin in the middle of a day.
	const titles = await page.getByRole("main").getByRole("heading", { level: 2 }).allTextContents();
	expect(new Set(titles).size).toBe(titles.length);

	await scroll("top");
	await expect(entries(page).first()).toHaveText("Entry 0");
	await expect(entries(page).first()).toBeInViewport();

	const some = entries(page).filter({ hasText: "Entry 250" });
	await some.scrollIntoViewIfNeeded();
	const place = await some.boundingBox();
	await page.route("**/api/entries/read", (route) => route.fulfill({ json: { ...all[250], text: "Entry 250", revision: 1, created: "2026-12-24T12:00:00Z" } }));
	await openEntry(page, "Entry 250");
	expect(await page.evaluate(() => scrollY)).toBe(0);
	await page.goBack();
	await expect(some.getByRole("button")).toBeFocused();
	expect((await some.boundingBox())!.y).toBeCloseTo(place!.y, 0);

	// Entries that were deleted meanwhile move the borders between the parts.
	all.splice(50, 20);
	await setVisibility(page, "hidden");
	await setVisibility(page, "visible");
	await expect(entries(page).nth(50)).toHaveText("Entry 70");
	await expect.poll(async () => {
		const texts = await entries(page).allTextContents();
		return texts.every((text, i) => text.trim() === all[i]!.firstLine) && texts.length;
	}).toBe(500);
});

test("a day with many entries shows all of them, formatted", async ({ openTab }) => {
	const page = await openTab();
	await createJournal(page);
	const text = `## Title\n\n${"Some *words* about the day. ".repeat(10)}`;
	const all = Array.from({ length: 150 }, (_, i) => ({ id: newId(), revision: 1, text: `Entry ${i}\n\n${text}`, date: "2026-12-24", tags: [], created: "2026-12-24T12:00:00Z" }));
	await page.route("**/api/day", (route) => {
		const start = route.request().postDataJSON().after?.start ?? 0;
		return route.fulfill({ json: { entries: all.slice(start, start + 60), total: 150, next: start + 60 < 150 ? { start: start + 60, date: "2026-12-24" } : undefined } });
	});
	await page.reload();
	await expect(entries(page)).toHaveCount(150);
	await expect(entries(page).getByRole("heading", { name: "Title" })).toHaveCount(150);
	await expect(about(page)).toHaveText(`${m.today()} · ${m.entries({ number: 150 })}`);
});

test("a list that cannot be loaded says why, and can be tried again", async ({ openTab }) => {
	const page = await openTab();
	await createJournal(page);
	await addEntry(page, "Here");
	await page.route("**/api/day", (route) => route.fulfill({ status: 500, json: { error: "internal" } }));
	await page.reload();
	await expect(alert(page)).toContainText(m.error_unknown());
	await page.unroute("**/api/day");
	await click(page, m.try_again());
	await expect(entries(page)).toHaveCount(1);
	await expect(alert(page)).toHaveCount(0);
});

const dialog = (page: Page) => page.getByRole("dialog");

test("a tag can get another name, color and emoji", async ({ openTab }) => {
	const page = await openTab();
	await createJournal(page);
	await addEntry(page, "Entry", { newTags: ["Work"] });
	await page.reload();
	await tagRow(page, "Work").click();
	await click(page, m.tag_edit());
	await expect(dialog(page)).toContainText(m.tag_edit_text({ number: 1 }));
	const [name, emoji] = [dialog(page).getByLabel(m.tag_name()), dialog(page).getByRole("textbox", { name: m.tag_emoji() })];
	await name.fill("  ");
	await click(page, m.save());
	await expect(name).toHaveAccessibleDescription(m.error_tag_name_unusable());
	await name.fill("Office");
	await dialog(page).getByRole("radio", { name: m.color_teal() }).focus();
	await page.keyboard.press("Space");
	await emoji.fill("x");
	await click(page, m.save());
	await expect(emoji).toHaveAccessibleDescription(new RegExp(m.error_not_an_emoji()));
	// The system's emoji picker adds to what is there.
	await emoji.fill("💼👩‍👩‍👧");
	await expect(emoji).toHaveValue("👩‍👩‍👧");
	await click(page, "🎨");
	await click(page, m.save());
	await expect(page.locator("dialog")).toHaveCount(0);
	await expect(tagRow(page, "Office")).toBeVisible();
	await expect(entries(page)).toContainText("🎨");
	expect((await allTags(page)).tags).toEqual([expect.objectContaining({ name: "Office", color: "teal", emoji: "🎨" })]);

	await click(page, m.tag_edit());
	await emoji.fill("");
	await dialog(page).getByRole("radio", { name: m.color_none() }).click();
	await click(page, m.save());
	await expect(page.locator("dialog")).toHaveCount(0);
	const [{ color, emoji: left }] = (await allTags(page)).tags as [Tags["tags"][number]];
	expect([color, left]).toEqual([undefined, undefined]);
});

test("every offered emoji is accepted", async ({ openTab }) => {
	const page = await openTab();
	await createJournal(page);
	await addEntry(page, "Entry", { newTags: ["Work"] });
	const [{ id }] = (await allTags(page)).tags as [Tags["tags"][number]];
	const { emojis } = await import("../src/tags.ts");
	for (const emoji of emojis) expect(await ask(page, "/api/tags/change", { id, emoji }), emoji).toBeUndefined();
	expect(emojis.length).toBe(new Set(emojis).size);
});

test("a name that is taken leads to merging, which says what it changes", async ({ openTab }) => {
	const page = await openTab();
	await createJournal(page);
	await addEntry(page, "One", { newTags: ["Job"] });
	await addEntry(page, "Two", { newTags: ["Job", "Work"] });
	await page.reload();
	await tagRow(page, "Job").click();
	await click(page, m.tag_edit());
	await addEntry(page, "Three", { newTags: ["Job"] }); // the numbers are not from when the page was loaded
	await dialog(page).getByLabel(m.tag_name()).fill("WORK");
	await click(page, m.save());
	await expect(dialog(page)).toContainText(m.tag_merge_text({ number: 3, old: "Job", name: "Work" }));
	await click(page, m.cancel());
	await expect(dialog(page).getByLabel(m.tag_name())).toHaveValue("WORK");
	await click(page, m.save());

	let finish = () => {};
	await page.route("**/api/tags/merge", async (route) => {
		await new Promise<void>((resolve) => (finish = resolve));
		await route.continue();
	});
	await click(page, m.tag_merge());
	await expect(dialog(page).getByRole("status").filter({ hasText: m.working() })).toBeVisible();
	await page.keyboard.press("Escape");
	await expect(dialog(page)).toBeVisible();
	finish();
	await expect(page.locator("dialog")).toHaveCount(0);
	await expect(title(page)).toHaveText("Work");
	await expect(entries(page)).toHaveCount(3);
	await expect(tagRow(page, "Job")).toHaveCount(0);
});

test("deleting a tag says first which entries go with it", async ({ openTab }) => {
	const page = await openTab();
	await createJournal(page);
	await addEntry(page, "Text", { newTags: ["Work"] });
	await addEntry(page, "", { newTags: ["Work"] });
	await page.reload();
	await tagRow(page, "Work").click();
	await expect(entries(page)).toHaveCount(2);
	await click(page, m.tag_edit());
	await click(page, m.tag_delete());
	await expect(dialog(page)).toContainText(m.tag_delete_text({ number: 2 }));
	await expect(dialog(page)).toContainText(m.tag_delete_nothing_else({ number: 1 }));
	await click(page, m.tag_delete());
	await expect(page.locator("dialog")).toHaveCount(0);
	await expect(entries(page)).toHaveText([/Text/]);
	await expect(title(page)).toBeFocused();
	await expect(page.getByText(m.tags_empty())).toBeVisible();
	expect((await allTags(page)).deleted).toHaveLength(1);
});

test("in a narrow window, the sidebar is a drawer that takes the focus and gives it back", async ({ openTab }) => {
	const page = await openInDecember(openTab);
	await addEntry(page, "Entry", { date: "2026-12-03" });
	await page.setViewportSize({ width: 320, height: 600 });
	await expect(sidebar(page)).toHaveCount(0);
	const menu = page.getByRole("button", { name: m.sidebar_show() });
	await tabTo(page, menu);
	await page.keyboard.press("Enter");
	const drawer = page.getByRole("dialog", { name: m.sidebar() });
	await expect(drawer).toBeVisible();
	await expect(drawer).toBeFocused();
	await page.keyboard.press("Escape");
	await expect(drawer).toBeHidden();
	await expect(menu).toBeFocused();
	await page.keyboard.press("Enter");
	await page.mouse.click(310, 300); // beside the drawer
	await expect(drawer).toBeHidden();
	await page.keyboard.press("Enter");
	await day(page, "December 3").click();
	await expect(drawer).toBeHidden();
	await expect(title(page)).toHaveText("Thursday, December 3, 2026");
	await expect(title(page)).toBeFocused();
	await expect(entries(page)).toHaveCount(1);
	await menu.click();
	await drawer.getByRole("button", { name: m.entry_new() }).click();
	await expect(editor(page)).toBeFocused();
	await expect(title(page)).toContainText("December 3, 2026");
	await page.setViewportSize({ width: 1000, height: 600 });
	await expect(sidebar(page)).toBeVisible();
	await expect(drawer).toHaveCount(0);
	await expect(editor(page)).toBeVisible();
});

test("the keyboard can skip the sidebar", async ({ openTab }) => {
	const page = await openTab();
	await createJournal(page);
	await page.reload();
	await expect(title(page)).toBeFocused();
	const skip = page.getByRole("button", { name: m.sidebar_skip() });
	await skip.focus();
	await expect(skip).toBeInViewport();
	await page.keyboard.press("Enter");
	await expect(title(page)).toBeFocused();
});
