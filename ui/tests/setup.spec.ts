import { readFile } from "node:fs/promises";
import type { Page } from "@playwright/test";
import { m } from "../src/paraglide/messages.js";
import {
	checkScreen, choosePassphrase, click, createJournalWithKey, expect, expectError, expectLocked, expectOpen, expectScreen, field, looks,
	passphrase, shownKey, tabTo, test, typeGroup, unlock,
} from "./app.ts";

const button = (page: Page, name: string) => page.getByRole("button", { name, exact: true });
const title = (page: Page) => page.getByRole("heading", { level: 1 });

async function press(page: Page, name: string) {
	await tabTo(page, button(page, name));
	await page.keyboard.press("Enter");
}

async function type(page: Page, label: string, text: string) {
	await tabTo(page, field(page, label));
	await page.keyboard.insertText(text);
}

for (const look of looks) {
	test.describe(`${look.language}, ${look.theme}`, () => {
		test.use({ settings: look });

		test("sets up a journal with a recovery key by keyboard alone", async ({ openTab }) => {
			const page = await openTab();
			await expectScreen(page, m.setup_title());
			await expect(title(page)).toBeFocused();
			await checkScreen(page);
			await type(page, m.passphrase_new(), passphrase);
			await type(page, m.passphrase_repeat(), passphrase);
			await page.keyboard.press("Enter");

			await expectScreen(page, m.key_title());
			await expect(title(page)).toBeFocused();
			const key = await shownKey(page);
			await checkScreen(page);
			await press(page, m.continue());

			await expectScreen(page, m.key_type_title());
			await expect(page.getByRole("textbox")).toBeFocused();
			await checkScreen(page);
			await typeGroup(page, key, (group) => ` ${group.toLowerCase()} `);
			await page.keyboard.press("Enter");

			await expectScreen(page, m.backups_setup_title());
			await expect(title(page)).toBeFocused();
			await checkScreen(page);
			await press(page, m.backups_later());

			await expectScreen(page, m.setup_ready_title());
			await expect(title(page)).toBeFocused();
			await checkScreen(page);
			await press(page, m.continue());
			await expectOpen(page);
			await expect(title(page)).toBeFocused();
			await page.reload();
			await expectOpen(page);

			await press(page, m.lock());
			await expectLocked(page);
			await type(page, m.passphrase(), passphrase);
			await page.keyboard.press("Enter");
			await expectOpen(page); // without the warning, which comes only once
		});

		test("sets up a journal without a recovery key by keyboard alone", async ({ openTab }) => {
			const page = await openTab();
			await press(page, m.passphrase_suggest());
			await expect(page.getByRole("status").filter({ hasText: m.passphrase_suggested() })).toBeVisible();
			await expect(field(page, m.passphrase_new())).toHaveValue(/^([a-z-]+ ){5}[a-z-]+$/);
			await expect(field(page, m.passphrase_new())).toHaveAttribute("type", "text");
			await checkScreen(page);
			const suggested = await field(page, m.passphrase_new()).inputValue();
			await type(page, m.passphrase_repeat(), suggested);
			await press(page, m.continue());
			await press(page, m.key_skip());

			await expectScreen(page, m.key_skip_title());
			await expect(title(page)).toBeFocused();
			await checkScreen(page);
			await press(page, m.key_skip_back());
			await expectScreen(page, m.key_title());
			await press(page, m.key_skip());
			await press(page, m.key_skip_confirm());
			await press(page, m.backups_later());
			await expectScreen(page, m.setup_ready_title());
			await press(page, m.continue());
			await click(page, m.lock());
			await unlock(page, suggested);
			await expectOpen(page);
		});

		test("warns before giving up a recovery key that the writer has kept", async ({ openTab }) => {
			const page = await openTab();
			await choosePassphrase(page);
			await click(page, m.continue());
			await shownKey(page);
			await click(page, m.back());
			await expectScreen(page, m.setup_title()); // nobody has kept this key

			for (const [keep, leave, next] of [
				[async () => {
					const downloading = page.waitForEvent("download");
					await click(page, m.key_save());
					await downloading;
				}, m.back(), m.setup_title()],
				[async () => {
					await click(page, m.continue());
					await click(page, m.key_show_again());
				}, m.key_skip(), m.key_skip_title()],
			] as const) {
				await click(page, m.continue());
				const key = await shownKey(page);
				await keep();
				await click(page, leave);
				await expectScreen(page, m.key_leave_title());
				await expect(title(page)).toBeFocused();
				await checkScreen(page);
				await click(page, m.key_show_again());
				expect(await shownKey(page)).toBe(key);
				await click(page, leave);
				await click(page, m.key_leave_confirm());
				await expectScreen(page, next);
			}
		});

		test("explains what is wrong with a new passphrase", async ({ openTab }) => {
			const page = await openTab();
			for (const [text, error] of [
				["too short", m.error_passphrase_too_short()],
				["correct horse battery staple", m.error_passphrase_common()],
				["deer deer deer deer", m.error_passphrase_repeats()],
				["9876543210987654", m.error_passphrase_sequence()],
			] as const) {
				await choosePassphrase(page, text);
				await click(page, m.continue());
				await expectError(page, m.passphrase_new(), error);
			}
			await checkScreen(page);
			await choosePassphrase(page, passphrase, `${passphrase}s`);
			await click(page, m.continue());
			await expectError(page, m.passphrase_repeat(), m.error_passphrase_mismatch());
			await expect(field(page, m.passphrase_new())).not.toHaveAttribute("aria-invalid", "true");
			await field(page, m.passphrase_repeat()).fill(passphrase);
			await page.keyboard.press("Enter");
			await expectScreen(page, m.key_title());
		});

		test("prints only the recovery key, in dark on white", async ({ openTab }) => {
			const page = await openTab();
			await page.addInitScript(() => {
				window.print = () => document.documentElement.setAttribute("data-printed", "");
			});
			await page.reload();
			await choosePassphrase(page);
			await click(page, m.continue());
			const key = await shownKey(page);
			await click(page, m.key_print());
			await expect(page.locator("html")).toHaveAttribute("data-printed", "");
			await page.emulateMedia({ media: "print" });
			const paper = page.locator(".paper");
			await expect(paper).toContainText(key);
			await expect(page.getByRole("button")).toHaveCount(0);
			expect((await page.locator("body").innerText()).trim()).toBe((await paper.innerText()).trim());
			expect(await paper.evaluate((element) => [getComputedStyle(element).color, getComputedStyle(document.body).backgroundColor])).toEqual([
				"rgb(28, 28, 31)", "rgba(0, 0, 0, 0)",
			]);
		});
	});
}

test("the recovery key can be copied and saved", async ({ openTab }) => {
	const page = await openTab();
	// The real clipboard belongs to the person who runs the tests.
	await page.addInitScript(() => {
		navigator.clipboard.writeText = async (text) => {
			if ((window as any).copied === "refuse") throw new DOMException("refused");
			(window as any).copied = text;
		};
	});
	await page.reload();
	await choosePassphrase(page);
	await click(page, m.continue());
	const key = await shownKey(page);
	await click(page, m.key_copy());
	await expect(page.getByRole("status").filter({ hasText: m.key_copied() })).toBeVisible();
	expect(await page.evaluate(() => (window as any).copied)).toBe(key);
	await page.evaluate(() => ((window as any).copied = "refuse"));
	await click(page, m.key_copy());
	await expect(page.getByRole("status").filter({ hasText: m.key_not_copied() })).toBeVisible();

	const downloading = page.waitForEvent("download");
	await click(page, m.key_save());
	const download = await downloading;
	expect(download.suggestedFilename().replaceAll("_", " ")).toBe(`${m.key_file()}.txt`); // WebKit on Linux replaces spaces
	expect((await readFile(await download.path(), "utf8")).split("\n")).toContain(key);
	await expect(page.getByRole("status").filter({ hasText: m.key_saved() })).toBeVisible();
});

test("a wrong group is explained, and the key can be shown again", async ({ openTab }) => {
	const page = await openTab();
	await choosePassphrase(page);
	await click(page, m.continue());
	const key = await shownKey(page);
	await click(page, m.continue());
	const label = (await page.getByRole("textbox").evaluate((input: HTMLInputElement) => input.labels![0]!.textContent))!;
	const number = Number(/\d/.exec(label));
	for (const [change, error] of [
		[() => "", undefined],
		[(group: string) => group.slice(1), m.key_type_wrong({ number })],
		[() => key, m.key_type_wrong({ number })],
		[(group: string) => (group[0] === "7" ? "8" : "7") + group.slice(1), m.key_type_wrong({ number })],
		[() => "u!!u", m.key_typo_unusable({ characters: "u !" })],
	] as const) {
		await typeGroup(page, key, change);
		await click(page, m.setup_create());
		if (error) await expectError(page, label, error);
		await expectScreen(page, m.key_type_title());
	}
	await click(page, m.key_show_again());
	expect(await shownKey(page)).toBe(key);
	await click(page, m.continue());
	await typeGroup(page, key);
	await click(page, m.setup_create());
	await expectScreen(page, m.backups_setup_title());
});

test("an abandoned setup leaves nothing behind", async ({ app, openTab }) => {
	const page = await openTab();
	await choosePassphrase(page);
	await click(page, m.continue());
	const key = await shownKey(page);
	await page.reload();
	await expectScreen(page, m.setup_title());
	await expect(field(page, m.passphrase_new())).toHaveValue("");
	expect(await page.evaluate(() => JSON.stringify([{ ...sessionStorage }, { ...localStorage }, location.href, document.title, history.state]))).not.toMatch(
		new RegExp(`${passphrase}|${key}`),
	);
	expect(await app.files()).not.toContain("journal");
});

test("a double click on Skip does not confirm anything", async ({ openTab }) => {
	const page = await openTab();
	await choosePassphrase(page);
	await click(page, m.continue());
	await shownKey(page);
	await button(page, m.key_skip()).click();
	await button(page, m.key_skip_confirm()).evaluate((element) => element.dispatchEvent(new MouseEvent("click", { detail: 2, bubbles: true })));
	await page.waitForTimeout(300);
	await expectScreen(page, m.key_skip_title());
});

test("the page forgets secrets after each step", async ({ openTab }) => {
	const page = await openTab();
	const key = await createJournalWithKey(page);
	const text = () => page.evaluate(() => document.documentElement.outerHTML + [...document.querySelectorAll("input")].map((input) => input.value));
	expect(await text()).not.toContain(key.slice(0, 9));
	await click(page, m.lock());
	await expectLocked(page);
	expect(await text()).not.toContain(passphrase);
	expect(await text()).not.toContain(key.slice(0, 9));
});
