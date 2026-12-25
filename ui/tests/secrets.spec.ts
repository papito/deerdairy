import type { Page } from "@playwright/test";
import { m } from "../src/paraglide/messages.js";
import {
	checkScreen, choosePassphrase, click, createJournal, createJournalWithKey, expect, expectError, expectGone, expectLocked, expectOpen,
	expectScreen, field, looks, passphrase, shownKey, test, typeGroup, unlock, unlockWithKey,
} from "./app.ts";

const newPassphrase = "nine loud herons leave the lake";

const wrongKey = "VT9C-960W-YZZG-D1QQ-NQBC-8KF0-DZ0N";

async function openSettings(page: Page) {
	await click(page, m.settings());
	await expectScreen(page, m.settings());
	await expect(page.getByRole("combobox")).toBeVisible();
}

const status = (page: Page, text: string) => page.getByRole("status").filter({ hasText: text });

for (const look of looks) {
	test.describe(`${look.language}, ${look.theme}`, () => {
		test.use({ settings: look });

		test("replaces a forgotten passphrase", async ({ openTab }) => {
			const page = await openTab();
			const key = await createJournalWithKey(page);
			await click(page, m.lock());
			await click(page, m.locked_forgot());
			await expectScreen(page, m.locked_forgot());
			await expect(field(page, m.key())).toBeFocused();
			await checkScreen(page);
			for (const [typed, error] of [
				[`!${key.slice(1)}`, m.key_typo_unusable({ characters: "!" })],
				[key.slice(0, 7) + key.slice(8), m.key_typo_group({ group: 2, characters: 3 })],
				[key.slice(5), m.key_typo_length({ characters: 24 })],
				[(key[0] === "7" ? "8" : "7") + key.slice(1), m.key_typo_other()],
				[wrongKey, m.error_wrong_recovery_key()],
			] as const) {
				await unlockWithKey(page, typed);
				await expectError(page, m.key(), error);
			}
			await checkScreen(page);
			await unlockWithKey(page, key.toLowerCase().replaceAll("-", " "));

			await expectScreen(page, m.new_passphrase_title());
			await checkScreen(page);
			await page.reload();
			await expectScreen(page, m.new_passphrase_title());
			await choosePassphrase(page, "too short");
			await click(page, m.passphrase_change());
			await expectError(page, m.passphrase_new(), m.error_passphrase_too_short());
			await choosePassphrase(page, newPassphrase);
			await click(page, m.passphrase_change());

			await expectScreen(page, m.passphrase_changed_title());
			await expect(page.getByText(m.passphrase_changed_text())).toBeVisible();
			await checkScreen(page);
			await click(page, m.settings_key_replace());
			const newKey = await shownKey(page);
			await click(page, m.continue());
			await typeGroup(page, newKey);
			await field(page, m.passphrase_current()).fill(newPassphrase);
			await checkScreen(page);
			await click(page, m.settings_key_replace());
			await expectScreen(page, m.key_made_title());
			await checkScreen(page);
			await click(page, m.done());
			await expectOpen(page);

			await click(page, m.lock());
			await unlock(page);
			await expectError(page, m.passphrase(), m.error_wrong_passphrase());
			await click(page, m.locked_forgot());
			await unlockWithKey(page, key);
			await expectError(page, m.key(), m.error_wrong_recovery_key());
			await click(page, m.back());
			await unlock(page, newPassphrase);
			await expectOpen(page);
		});

		test("changes everything in the settings", async ({ openTab }) => {
			const page = await openTab();
			await createJournal(page);
			await openSettings(page);
			await expect(page.getByText(m.settings_key_missing())).toBeVisible();
			await expect(page.getByText(m.settings_privacy_text())).toBeVisible();
			await checkScreen(page);

			await page.getByRole("combobox").selectOption(m.settings_lock_choice({ minutes: 30 }));
			await expect(status(page, m.settings_saved())).toBeVisible();

			await click(page, m.settings_key_make());
			const key = await shownKey(page);
			await click(page, m.continue());
			await typeGroup(page, key);
			await field(page, m.passphrase_current()).fill(newPassphrase);
			await click(page, m.settings_key_make());
			await expectError(page, m.passphrase_current(), m.error_wrong_passphrase());
			await checkScreen(page);
			await field(page, m.passphrase_current()).fill(passphrase);
			await click(page, m.settings_key_make());
			await expectScreen(page, m.key_made_title());
			await expect(page.getByText(m.key_made_text())).toBeVisible();
			await click(page, m.done());
			await expect(page.getByText(m.settings_key_exists())).toBeVisible();
			await checkScreen(page);

			await click(page, m.settings_key_check());
			await field(page, m.key()).fill(wrongKey);
			await click(page, m.key_check());
			await expectError(page, m.key(), m.error_wrong_recovery_key());
			await checkScreen(page);
			await field(page, m.key()).fill(key);
			await click(page, m.key_check());
			await expectScreen(page, m.key_checked_title());
			await checkScreen(page);
			await click(page, m.done());

			await click(page, m.passphrase_change());
			await checkScreen(page);
			await field(page, m.passphrase_current()).fill("not the passphrase");
			await choosePassphrase(page, newPassphrase);
			await click(page, m.passphrase_change());
			await expectError(page, m.passphrase_current(), m.error_wrong_passphrase());
			await click(page, m.passphrase_use_key());
			await field(page, m.key()).fill(key);
			await click(page, m.passphrase_change());
			await expectScreen(page, m.passphrase_changed_title());
			await expect(page.getByText(m.passphrase_changed_text())).toBeVisible();
			await click(page, m.done());

			await click(page, m.settings_key_remove());
			await expectScreen(page, m.key_remove_title());
			await checkScreen(page);
			await field(page, m.passphrase_current()).fill(newPassphrase);
			await click(page, m.settings_key_remove());
			await expectScreen(page, m.key_removed_title());
			await expect(page.getByText(m.key_removed_text())).toBeVisible();
			await click(page, m.done());
			await expect(page.getByText(m.settings_key_missing())).toBeVisible();

			await click(page, m.back());
			await click(page, m.lock());
			await unlock(page, newPassphrase);
			await openSettings(page);
			await expect(page.getByRole("combobox")).toHaveValue(/^30$|^\d$/);
			await expect(page.getByRole("combobox").locator("option:checked")).toHaveText(m.settings_lock_choice({ minutes: 30 }));
		});

		test("counts down after too many wrong tries", async ({ openTab }) => {
			const page = await openTab();
			const key = await createJournalWithKey(page);
			await click(page, m.lock());
			await click(page, m.locked_forgot());
			const tries: number[] = [];
			page.on("response", (response) => {
				if (response.url().endsWith("/api/unlock")) tries.push(response.status());
			});
			await page.evaluate(() => {
				const texts: string[] = ((window as any).announced = []);
				new MutationObserver(() => {
					const text = document.querySelector("form [role=status]")?.textContent;
					if (text && texts.at(-1) !== text) texts.push(text);
				}).observe(document.body, { subtree: true, childList: true, characterData: true });
			});
			const button = page.getByRole("button", { name: m.locked_unlock() });
			const visibleWait = (seconds: number) => expect(page.locator("form [aria-hidden]", { hasText: m.wait({ seconds }) })).toBeVisible();
			await page.clock.install();
			await page.clock.pauseAt(Date.now() + 1000); // only for the page, not for the app
			const send = async (typed: string) => {
				await field(page, m.key()).fill(typed);
				await page.keyboard.press("Enter");
			};
			for (let count = 1; count <= 5; count++) {
				await send(wrongKey);
				await expect.poll(() => tries).toHaveLength(count);
				await expect(page.locator("form")).toHaveAttribute("aria-busy", "false");
			}
			await expectError(page, m.key(), m.error_wrong_recovery_key());
			await visibleWait(1);
			await expect(button).toHaveAttribute("aria-disabled", "true");
			await page.waitForTimeout(1000);
			await page.clock.runFor(1000);
			await expect(button).toHaveAttribute("aria-disabled", "false");

			await send(wrongKey);
			await visibleWait(2);
			await send(key);
			await page.waitForTimeout(1000);
			await page.clock.runFor(1000);
			await visibleWait(1);
			await page.keyboard.press("Enter");
			await page.waitForTimeout(1000);
			await page.clock.runFor(1000);
			await expect(button).toHaveAttribute("aria-disabled", "false");
			expect(tries).toHaveLength(6);
			expect(await page.evaluate(() => (window as any).announced)).toEqual([
				m.wait({ seconds: 1 }), m.wait_over(), m.wait({ seconds: 2 }), m.wait_over(),
			]);
			await page.keyboard.press("Enter");
			await expectScreen(page, m.new_passphrase_title());
		});

		test("sets a journal aside and switches back", async ({ openTab }) => {
			const page = await openTab();
			await createJournal(page);
			await click(page, m.lock());
			await click(page, m.locked_forgot());
			await expect(page.getByRole("button", { name: m.setup_aside() })).toHaveCount(0);
			await click(page, m.new_journal());
			await expectScreen(page, m.new_journal_title());
			await checkScreen(page);
			await click(page, m.new_journal_confirm());

			await expectScreen(page, m.setup_title());
			await expect(status(page, m.notice_aside())).toContainText("set-aside");
			await checkScreen(page);
			await choosePassphrase(page, newPassphrase);
			await click(page, m.continue());
			await click(page, m.key_skip());
			await click(page, m.key_skip_confirm());
			await click(page, m.continue());
			await expectOpen(page);
			await click(page, m.lock());
			await expect(status(page, m.notice_aside())).toHaveCount(0);

			for (const [current, other] of [[newPassphrase, passphrase], [passphrase, newPassphrase]] as const) {
				await click(page, m.locked_forgot());
				await click(page, m.setup_aside());
				await expectScreen(page, m.aside_title());
				await checkScreen(page);
				const others = page.getByRole("button").filter({ hasNotText: m.back() });
				await expect(others).toHaveCount(1);
				await others.click();
				await expectLocked(page);
				await unlock(page, current);
				await expectError(page, m.passphrase(), m.error_wrong_passphrase());
				await unlock(page, other);
				await expectOpen(page);
				await click(page, m.lock());
			}
		});
	});
}

test("setup offers journals that were set aside, and says why switching fails", async ({ openTab }) => {
	const page = await openTab();
	await createJournal(page);
	await click(page, m.lock());
	await click(page, m.locked_forgot());
	await click(page, m.new_journal());
	await click(page, m.new_journal_confirm());
	await click(page, m.setup_aside());
	await expect(page.getByText("set-aside")).toHaveCount(1); // the notice before named the same folder
	const other = page.getByRole("button").filter({ hasNotText: m.back() });
	await page.route("**/api/switch", (route) => route.fulfill({ status: 409, json: { error: "in_use" } }));
	await other.click();
	await expect(page.getByRole("alert")).toHaveText(m.error_in_use());
	await page.unroute("**/api/switch");
	await other.click();
	await expectLocked(page);
	await unlock(page);
	await expectOpen(page);
});

const lockInAnotherTab = async (page: Page, other: Page) => {
	await click(other, m.lock());
	await expectLocked(page);
	await page.bringToFront(); // WebKit on Windows can stop drawing a tab behind another one, and then clicks wait forever
};

for (const [name, answer, notice] of [
	["was finished", "real", m.notice_passphrase_changed],
	["was stopped", "locked", m.notice_passphrase_kept],
	["got no answer", "none", m.notice_passphrase_unsure],
] as const) {
	test(`after locking, the page says that a change of the passphrase ${name}`, async ({ openTab }) => {
		const [page, other] = [await openTab(), await openTab()];
		await expectScreen(other, m.setup_title());
		await createJournal(page);
		await other.reload();
		await unlock(other);
		await expectOpen(other);
		await openSettings(page);
		await click(page, m.passphrase_change());
		await field(page, m.passphrase_current()).fill(passphrase);
		await choosePassphrase(page, newPassphrase);
		await page.route("**/api/passphrase", async (route) => {
			const headers = { ...route.request().headers(), "sec-fetch-site": "same-origin" }; // which Playwright leaves out
			const response = answer === "real" ? await route.fetch({ headers }) : undefined;
			await lockInAnotherTab(page, other);
			if (response) await route.fulfill({ response });
			else if (answer === "locked") await route.fulfill({ status: 401, json: { error: "locked" } });
			else await route.abort();
		});
		await click(page, m.passphrase_change());
		await expect(status(page, notice())).toBeVisible();
		await expectLocked(page);
		await checkScreen(page);
		await unlock(page, answer === "real" ? newPassphrase : passphrase);
		await expectOpen(page);
		await click(page, m.lock());
		await expect(status(page, notice())).toHaveCount(0);
	});
}

test("after quitting, the page says that it is not certain whether the recovery key was changed", async ({ openTab }) => {
	const page = await openTab();
	await createJournalWithKey(page);
	await openSettings(page);
	await click(page, m.settings_key_remove());
	await field(page, m.passphrase_current()).fill(passphrase);
	await page.route("**/api/recovery-key/remove", async (route) => {
		await page.evaluate(() => fetch("/api/quit", { method: "POST", headers: { Authorization: `Bearer ${sessionStorage.getItem("journal")}` } }));
		await expectGone(page);
		await route.abort();
	});
	await click(page, m.settings_key_remove());
	await expect(status(page, m.notice_key_unsure())).toBeVisible();
	await expectGone(page);
	await checkScreen(page);
});
