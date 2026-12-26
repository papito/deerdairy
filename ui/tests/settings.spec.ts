import type { Page } from "@playwright/test";
import { m } from "../src/paraglide/messages.js";
import {
	addEntry, alert, checkScreen, click, createJournal, editor, entries, expect, expectLocked, expectOpen, lock, openEntry, recordRequests, sidebar, test, unlock,
} from "./app.ts";

const select = (page: Page, label: string) => page.getByLabel(label, { exact: true });
const saved = (page: Page) => expect(page.getByText(m.settings_saved(), { exact: true })).toBeVisible();
const firstDay = (page: Page) => page.getByRole("grid").getByRole("columnheader").first();

/** What one element looks like. */
const styleOf = (page: Page, selector: string, name: "fontFamily" | "fontSize" | "backgroundColor") =>
	page.locator(selector).first().evaluate((element, name) => getComputedStyle(element)[name], name);

const storedSettings = (page: Page) =>
	page.evaluate(async () => (await fetch("/api/settings", { headers: { Authorization: `Bearer ${sessionStorage.getItem("journal")}` } })).json());

async function openSettings(openTab: () => Promise<Page>) {
	const page = await openTab();
	await createJournal(page);
	await click(page, m.settings());
	return page;
}

async function lockAndUnlock(page: Page) {
	await lock(page);
	await expectLocked(page);
	await unlock(page);
	await expectOpen(page);
}

test("every choice of every setting is accepted, applies at once and is still there after unlocking", async ({ openTab }) => {
	const page = await openSettings(openTab);
	const seen = new Set<string>();
	for (const [name, label] of Object.entries({
		interfaceFont: m.settings_font(), writingFont: m.settings_writing_font(), interfaceTextSize: m.settings_size(), writingTextSize: m.settings_writing_size(),
		firstDayOfWeek: m.settings_first_day(), lockAfterMinutes: m.settings_lock(),
	})) {
		const count = await select(page, label).locator("option").count();
		expect(count, name).toBeGreaterThan(3);
		const looks = new Set<string>();
		for (let index = 1; index <= count; index++) {
			await select(page, label).selectOption({ index: index % count });
			await saved(page);
			seen.add(`${name} ${(await storedSettings(page))[name]}`);
			const styles = [["body", "fontFamily"], ["body", "fontSize"], [".text", "fontFamily"], [".text", "fontSize"]] as const;
			looks.add((await Promise.all(styles.map(([selector, style]) => styleOf(page, selector, style)))).join());
		}
		if (/Font|Size/.test(name)) expect(looks.size, name).toBe(count);
	}
	expect(seen.size).toBe(5 + 5 + 4 + 4 + 8 + 4);

	for (const [label, value] of [
		[m.settings_font(), "serif"], [m.settings_writing_font(), "monospace"], [m.settings_size(), "large"], [m.settings_writing_size(), "small"], [m.settings_first_day(), "saturday"],
	] as const) await select(page, label).selectOption(value);
	await page.getByRole("checkbox", { name: m.settings_spell() }).check();
	await click(page, m.back());
	const expectChosen = async () => {
		await expect(firstDay(page)).toHaveAttribute("abbr", "Saturday");
		await expect.poll(() => styleOf(page, "h1", "fontFamily")).toContain("Georgia");
		expect(await styleOf(page, "body", "fontSize")).toBe("17px");
	};
	await expectChosen();
	await addEntry(page, "# One\n\n## Two\n\nText");
	await lockAndUnlock(page);
	await expectChosen();
	await page.reload();
	await expectChosen();
	await openEntry(page, "One");
	expect(await styleOf(page, ".text", "fontFamily")).toContain("monospace");
	// Each level of heading is 1.3 times the one below.
	expect(await Promise.all([".text p", ".text h2", ".text h1"].map((selector) => styleOf(page, selector, "fontSize")))).toEqual(["17px", "22px", "29px"]);
	await expect(editor(page)).toHaveAttribute("spellcheck", "true");
});

test("without a choice, everything is as in the design", async ({ openTab }) => {
	const page = await openTab();
	await createJournal(page);
	await addEntry(page, "# One\n\n## Two\n\nText");
	await page.reload();
	await openEntry(page, "One");
	const sizes = ["body", ".saved, .bar .soft", ".text p", ".text h2", ".text h1"].map((selector) => styleOf(page, selector, "fontSize"));
	expect(await Promise.all(sizes)).toEqual(["15px", "13px", "19px", "25px", "32px"]);
	await expect(editor(page)).toHaveAttribute("spellcheck", "false");
	await expect(firstDay(page)).toHaveAttribute("abbr", "Sunday");
});

test("the theme applies at once, on the locked screen, and in a new tab", async ({ openTab }) => {
	const page = await openSettings(openTab);
	const theme = select(page, m.settings_theme());
	const colors = [await styleOf(page, "body", "backgroundColor")];
	await theme.selectOption("dark");
	await saved(page);
	colors.push(await styleOf(page, "body", "backgroundColor"));
	expect(new Set(colors).size).toBe(2);
	await click(page, m.back());
	await lock(page);
	await expectLocked(page);
	expect(await styleOf(page, "body", "backgroundColor")).toBe(colors[1]);
	const other = await openTab();
	expect(await styleOf(other, "body", "backgroundColor")).toBe(colors[1]);
	await unlock(other);
	await click(other, m.settings());
	await expect(select(other, m.settings_theme())).toHaveValue("dark");
	await select(other, m.settings_theme()).selectOption("");
	await saved(other);
	expect(await styleOf(other, "body", "backgroundColor")).toBe(colors[0]);
	await other.emulateMedia({ colorScheme: "dark" });
	expect(await styleOf(other, "body", "backgroundColor")).toBe(colors[1]);
});

test("the locked screen does not show what was chosen in the journal", async ({ openTab }) => {
	const page = await openSettings(openTab);
	const look = () => Promise.all([styleOf(page, "body", "fontFamily"), styleOf(page, "body", "fontSize")]);
	const before = await look();
	await select(page, m.settings_font()).selectOption("monospace");
	await select(page, m.settings_size()).selectOption("very large");
	await saved(page);
	expect(await look()).not.toEqual(before);
	await click(page, m.back());
	await lock(page);
	await expectLocked(page);
	expect(await look()).toEqual(before);
	expect(await page.evaluate(() => ({ ...document.documentElement.dataset }))).toEqual({});
});

test("quick changes and changes in two tabs never undo each other", async ({ openTab }) => {
	const page = await openSettings(openTab);
	const other = await openTab();
	await unlock(other);
	await click(other, m.settings());
	await expect(select(other, m.settings_size())).toBeVisible();

	// The first of these answers is the last one to come.
	const bodies = recordRequests(page, "/api/settings");
	const released = Promise.withResolvers<void>();
	await page.route("**/api/settings", async (route) => {
		await released.promise;
		await route.continue();
	}, { times: 1 });
	for (const value of ["serif", "humanist", "monospace"]) await select(page, m.settings_font()).selectOption(value);
	await select(page, m.settings_writing_font()).selectOption("old-style");
	await expect(select(page, m.settings_font())).toHaveValue("monospace");
	await select(other, m.settings_size()).selectOption("small");
	await saved(other);
	released.resolve();
	await expect.poll(() => bodies.filter(Boolean)).toEqual(
		[{ interfaceFont: "serif" }, { interfaceFont: "humanist" }, { interfaceFont: "monospace" }, { writingFont: "old-style" }].map((body) => JSON.stringify(body)),
	);
	const expected = { interfaceFont: "monospace", writingFont: "old-style", interfaceTextSize: "small" };
	await expect.poll(() => storedSettings(other)).toMatchObject(expected);

	// Each tab learns about the other one when the writer returns to it.
	for (const tab of [page, other]) {
		await tab.evaluate(() => window.dispatchEvent(new Event("focus")));
		await expect(select(tab, m.settings_size())).toHaveValue("small");
		await expect(select(tab, m.settings_font())).toHaveValue("monospace");
	}
});

test("settings that are still being saved are not lost when the journal is locked", async ({ openTab }) => {
	const page = await openSettings(openTab);
	const released = Promise.withResolvers<void>();
	await page.route("**/api/settings", async (route) => {
		if (route.request().method() === "POST") await released.promise; // the page sends them only after it has loaded the settings
		await route.continue();
	});
	const locks = recordRequests(page, "/api/lock");
	const held = page.waitForRequest((request) => request.url().endsWith("/api/settings") && request.method() === "POST");
	await select(page, m.settings_font()).selectOption("serif");
	await page.getByRole("checkbox", { name: m.settings_spell() }).check();
	await held;
	await click(page, m.back());
	await lock(page);
	await expectOpen(page);
	expect(locks).toEqual([]);
	released.resolve();
	await expectLocked(page);
	await unlock(page);
	await expectOpen(page);
	expect(await storedSettings(page)).toMatchObject({ interfaceFont: "serif", spellChecker: true });
});

test("a setting that cannot be saved goes back to what it was, and says why", async ({ openTab }) => {
	const page = await openSettings(openTab);
	await page.route("**/api/settings", (route) => (route.request().method() === "POST" ? route.fulfill({ status: 507, json: { error: "disk_full" } }) : route.continue()));
	const before = await styleOf(page, "body", "fontFamily");
	await select(page, m.settings_font()).selectOption("monospace");
	await expect(alert(page)).toContainText(m.error_disk_full());
	await expect(select(page, m.settings_font())).toHaveValue("automatic");
	expect(await styleOf(page, "body", "fontFamily")).toBe(before);
	const box = page.getByRole("checkbox", { name: m.settings_spell() });
	await box.click();
	await expect(alert(page)).toHaveCount(1);
	await expect(box).not.toBeChecked();
	await page.unroute("**/api/settings");
	await box.click();
	await saved(page);
	await expect(box).toBeChecked();
	await expect(alert(page)).toHaveCount(0);
});

for (const [language, chosen] of [["en", "very large"], ["en-XA", "very large"], ["en-XA", "small"]] as const) {
	test.describe(() => {
		test.use({ settings: { language } });

		test(`everything can be used with ${chosen} text and the language ${language}`, async ({ openTab }) => {
			test.slow();
			const page = await openSettings(openTab);
			for (const label of [m.settings_size(), m.settings_writing_size()]) await select(page, label).selectOption(chosen);
			await select(page, m.settings_font()).selectOption("monospace");
			await expect.poll(() => storedSettings(page)).toMatchObject({ interfaceFont: "monospace" });
			await checkScreen(page);
			await click(page, m.back());
			await addEntry(page, `# One\n\n${"a_long_word".repeat(20)}\n\n- [ ] task`, { newTags: ["Work", "A tag with a name of fifty characters, as they say"] });
			await page.reload();
			await expect(entries(page)).toHaveCount(1);
			await checkScreen(page);
			await openEntry(page, "One");
			await checkScreen(page);
			await page.getByRole("heading", { level: 1 }).first().focus();
			await page.keyboard.press("?");
			await checkScreen(page);
			await page.keyboard.press("Escape");
			await expect(page.locator("dialog")).toHaveCount(0);
			await click(page, m.entry_delete());
			await click(page, m.deleted_title());
			await expect(entries(page)).toHaveCount(1);
			await checkScreen(page);
			await page.setViewportSize({ width: 320, height: 700 });
			await click(page, m.sidebar_show());
			await expect(page.getByRole("dialog").getByRole("grid")).toBeVisible();
			await checkScreen(page);
		});
	});
}

test.describe(() => {
	test.use({ locale: "de-DE" });

	test("the first day of the week can differ from the region, and the calendar follows it", async ({ openTab }) => {
		const page = await openSettings(openTab);
		const setting = select(page, m.settings_first_day());
		await expect(setting.locator("option").first()).toHaveText(m.settings_automatic_as({ choice: "Montag" }));
		await expect(setting.locator("option").last()).toHaveText("Sonntag");
		await setting.selectOption("sunday");
		await saved(page);
		await click(page, m.back());
		await expect(firstDay(page)).toHaveAttribute("abbr", "Sonntag");
		await sidebar(page).locator("[aria-current='date']").click();
		await page.keyboard.press("Home");
		await expect(page.locator("td:focus")).toHaveAccessibleName(/^Sonntag/);
	});
});
