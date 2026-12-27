import type { Locator, Page } from "@playwright/test";
import { m } from "../src/paraglide/messages.js";
import {
	addEntry, checkScreen, click, createJournal, editor, entries, expect, expectLocked, expectOpen, looks, openEntry, sidebar, startEntry, storedTexts,
	tagField, test, today, unlock,
} from "./app.ts";

const title = (page: Page) => page.getByRole("main").getByRole("heading", { level: 1 }).first();
const list = (page: Page) => page.getByRole("dialog", { name: m.shortcuts_title() });
const noDialog = (page: Page) => expect(page.locator("dialog")).toHaveCount(0);

for (const look of looks) {
	test.describe(`${look.language}, ${look.theme}`, () => {
		test.use({ settings: look });

		test("the list of shortcuts is easy to see and read", async ({ openTab }) => {
			const page = await openTab();
			await createJournal(page);
			await page.keyboard.press("?");
			await expect(list(page)).toBeVisible();
			await checkScreen(page);
		});
	});
}

test("single keys start an entry, show today, list the shortcuts and lock", async ({ openTab }) => {
	const page = await openTab();
	await createJournal(page);
	await addEntry(page, "Older", { date: "2025-05-05" });
	await page.reload();
	await expect(title(page)).toBeFocused();
	await page.keyboard.press("n");
	await expect(editor(page)).toBeFocused();
	await page.keyboard.type("not a shortcut: n t l ?");
	await expect(editor(page)).toHaveText("not a shortcut: n t l ?");
	await page.keyboard.press("Escape"); // leaves the text
	await page.keyboard.press("N"); // a capital letter without Shift, as when Caps Lock is on
	await expect(editor(page)).toHaveText("");
	await expect(editor(page)).toBeFocused();
	expect(await storedTexts(page)).toEqual(["Older", "not a shortcut: n t l ?\n"]);

	await page.keyboard.press("Escape");
	await page.keyboard.press("t");
	await expect(entries(page)).toHaveText([/not a shortcut/]);
	await expect(title(page)).toBeFocused();
	await click(page, m.day_previous({ date: "Monday, May 5, 2025" }));
	await expect(entries(page)).toHaveText([/Older/]);
	await page.keyboard.press("t");
	await expect(entries(page)).toHaveText([/not a shortcut/]);
	await expect(sidebar(page).getByRole("gridcell", { selected: true })).toHaveAttribute("aria-current", "date");

	await page.keyboard.press("?");
	for (const label of [m.entry_new(), m.key_week(), m.format_bold(), m.key_leave()]) await expect(list(page).getByText(label, { exact: true })).toBeVisible();
	await expect(list(page).getByText(m.shortcuts_off())).toHaveCount(0);
	for (const key of ["l", "n", "t", "?"]) await page.keyboard.press(key);
	await expect(list(page)).toHaveCount(1);
	await page.keyboard.press("Escape");
	await noDialog(page);
	await expect(editor(page)).toHaveCount(0);
	await page.keyboard.press("l");
	await expectLocked(page);
	await page.getByRole("heading", { level: 1 }).focus();
	for (const key of ["n", "t", "?"]) await page.keyboard.press(key);
	await expectLocked(page);
	await noDialog(page);
});

for (const [key, happens] of [["n", (page: Page) => expect(editor(page)).toHaveText("")], ["l", expectLocked]] as const) {
	test(`the last words are saved before the shortcut ${key} does something`, async ({ openTab }) => {
		const page = await openTab();
		await createJournal(page);
		await startEntry(page);
		await page.keyboard.type("Last words");
		await page.keyboard.press("Escape");
		await page.keyboard.press(key);
		await happens(page);
		if (key === "l") {
			await unlock(page);
			await expectOpen(page);
		}
		expect(await storedTexts(page)).toEqual(["Last words\n"]);
	});

	test(`the shortcut ${key} does not lose a text that cannot be saved`, async ({ openTab }) => {
		const page = await openTab();
		await createJournal(page);
		await startEntry(page);
		await page.route("**/api/entries/save", (route) => route.fulfill({ status: 507, json: { error: "disk_full" } }));
		await page.keyboard.type("Precious");
		await page.keyboard.press("Escape");
		await page.keyboard.press(key);
		await page.getByRole("dialog").getByRole("button", { name: m.leave_stay() }).click();
		await noDialog(page);
		await expect(editor(page)).toHaveText("Precious");
	});
}

type Press = Pick<KeyboardEventInit, "key" | "code" | "shiftKey" | "ctrlKey" | "metaKey" | "altKey" | "repeat" | "isComposing"> & { keyCode?: number };

/** Presses a key as a certain keyboard would. Returns whether the page has used it. */
const press = (target: Locator, init: Press) =>
	target.evaluate((element, { keyCode, ...init }) => {
		const event = new KeyboardEvent("keydown", { bubbles: true, cancelable: true, composed: true, ...init });
		if (keyCode) Object.defineProperty(event, "keyCode", { value: keyCode });
		return !element.dispatchEvent(event);
	}, init);

test("shortcuts work with the letters on the keyboard, also if they are not Latin", async ({ openTab }) => {
	const page = await openTab();
	await createJournal(page);
	const isListed = async (init: Press) => {
		const isUsed = await press(title(page), init);
		if (isUsed) {
			await expect(list(page)).toBeVisible();
			await page.keyboard.press("Escape");
			await noDialog(page);
		}
		return isUsed;
	};
	for (const [name, init, expected] of [
		["German", { key: "?", code: "Minus", shiftKey: true }, true],
		["Russian", { key: "?", code: "Digit7", shiftKey: true }, true],
		["Arabic", { key: "؟", code: "Slash", shiftKey: true }, true],
		["Russian, in the place of an English slash", { key: ".", code: "Slash" }, false],
	] as const) expect(await isListed(init), name).toBe(expected);

	for (const [name, init, expected] of [
		["Dvorak", { key: "n", code: "KeyL" }, true],
		["Russian", { key: "т", code: "KeyN" }, true],
		["Greek", { key: "ν", code: "KeyN" }, true],
		["Hebrew", { key: "מ", code: "KeyN" }, true],
		["another letter in that place on Dvorak", { key: "b", code: "KeyN" }, false],
		["a letter with an accent", { key: "ñ", code: "KeyN" }, false],
		["a dead key", { key: "Dead", code: "KeyN" }, false],
	] as const) {
		expect(await press(title(page), init), name).toBe(expected);
		if (!expected) continue;
		await expect(editor(page)).toBeFocused();
		await page.keyboard.press("Escape");
		await page.keyboard.press("t");
		await expectOpen(page);
	}
});

test("shortcuts ignore keys that belong to something else", async ({ openTab }) => {
	const page = await openTab();
	await createJournal(page);
	await addEntry(page, "Entry", { newTags: ["Work"] });
	await page.reload();
	const n = { key: "n", code: "KeyN" };
	for (const [name, init] of Object.entries<Press>({
		"with Control": { ctrlKey: true }, "with Command or Windows": { metaKey: true }, "with Alt": { altKey: true }, "with Shift": { shiftKey: true, key: "N" },
		"held down": { repeat: true }, "during a composition": { isComposing: true }, "that ends a composition in Safari": { keyCode: 229 },
	})) expect(await press(title(page), { ...n, ...init }), name).toBe(false);

	await click(page, m.range());
	const date = page.getByLabel(m.range_from(), { exact: true });
	expect(await press(date, n), "in a date").toBe(false);
	await openEntry(page, "Entry");
	expect(await press(tagField(page), n), "in the field for tags").toBe(false);
	expect(await press(editor(page).locator("p"), n), "in the text").toBe(false);
	await page.getByRole("button", { name: m.format_link() }).click();
	await expect(page.getByRole("dialog")).toBeVisible();
	expect(await press(page.locator("body"), n), "beside a dialog").toBe(false);
	await page.keyboard.press("Escape");
	await noDialog(page);

	await page.setViewportSize({ width: 600, height: 700 });
	await click(page, m.sidebar_show());
	expect(await press(page.getByRole("dialog").getByRole("button").first(), n), "in the drawer").toBe(false);
	await page.keyboard.press("Escape");
	await click(page, m.sidebar_show());
	await page.getByRole("dialog").getByRole("button", { name: m.settings() }).click();
	const select = page.getByLabel(m.settings_theme());
	await expect(select).toBeVisible();
	expect(await press(select, n), "in a menu").toBe(false);

	// A new recovery key would be lost.
	await click(page, m.settings_key_make());
	await expect(title(page)).toHaveText(m.key_title());
	for (const key of ["n", "t", "l", "?"]) await page.keyboard.press(key);
	await expect(title(page)).toHaveText(m.key_title());
	await noDialog(page);
	await click(page, m.back());
	await expect(title(page)).toHaveText(m.settings());
	expect(await press(title(page), n), "in the list of settings").toBe(true);
	await expect(editor(page)).toBeFocused();
});

test("shortcuts can be turned off, also in other tabs", async ({ openTab }) => {
	const page = await openTab();
	await createJournal(page);
	const other = await openTab();
	await unlock(other);
	await expectOpen(other);
	await click(page, m.settings());
	const box = page.getByRole("checkbox", { name: m.settings_shortcuts_use() });
	await box.uncheck();
	await expect(page.getByText(m.settings_saved())).toBeVisible();
	for (const key of ["n", "t", "l", "?"]) await page.keyboard.press(key);
	await expect(title(page)).toHaveText(m.settings());
	await noDialog(page);
	await click(page, m.settings_shortcuts_show());
	await expect(list(page)).toContainText(m.shortcuts_off());
	await page.keyboard.press("Escape");
	await noDialog(page);

	await other.evaluate(() => window.dispatchEvent(new Event("focus")));
	await expect.poll(() => press(title(other), { key: "?", code: "Slash", shiftKey: true })).toBe(false);

	await box.check();
	await page.keyboard.press("?");
	await expect(list(page)).toBeVisible();
	await expect(list(page)).not.toContainText(m.shortcuts_off());
});

test("shortcuts work in the text of a deleted entry, because it cannot be changed", async ({ openTab }) => {
	const page = await openTab();
	await createJournal(page);
	await addEntry(page, "Entry", { date: today() });
	await page.reload();
	await openEntry(page, "Entry");
	await click(page, m.entry_delete());
	await click(page, m.deleted_title());
	await openEntry(page, "Entry");
	expect(await press(editor(page).locator("p"), { key: "t", code: "KeyT" })).toBe(true);
	await expect(page.getByText(m.journal_empty())).toBeVisible();
	await expectOpen(page);
});
