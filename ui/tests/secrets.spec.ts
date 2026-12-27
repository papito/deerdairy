import { connect, createServer, type AddressInfo } from "node:net";
import type { Page, Route } from "@playwright/test";
import { m } from "../src/paraglide/messages.js";
import {
	type App, ask, awaitBackup, checkScreen, choosePassphrase, click, createJournal, createJournalWithKey, expect, expectError, expectGone, expectLocked, expectOpen,
	expectScreen, field, looks, openAddress, passphrase, recordRequests, setVisibility, shownKey, test, typeGroup, unlock, unlockWithKey,
} from "./app.ts";

const newPassphrase = "nine loud herons leave the lake";

const wrongKey = "VT9C-960W-YZZG-D1QQ-NQBC-8KF0-DZ0N";

async function openSettings(page: Page) {
	await click(page, m.settings());
	await expectScreen(page, m.settings());
	await expect(lockTime(page)).toBeVisible();
}

async function deleteOlder(page: Page) {
	const dialog = page.getByRole("dialog");
	await click(page, m.older_delete());
	await expect(dialog).toContainText(m.older_text());
	await dialog.getByRole("button", { name: m.older_delete() }).click();
	await expect(dialog).toContainText(m.older_done_text());
	await dialog.getByRole("button", { name: m.close() }).click();
	await expect(dialog).toHaveCount(0);
}

const lockTime = (page: Page) => page.getByLabel(m.settings_lock());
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
			await deleteOlder(page);
			await click(page, m.settings_key_replace());
			const newKey = await shownKey(page);
			await click(page, m.continue());
			await typeGroup(page, newKey);
			await field(page, m.passphrase_current()).fill(newPassphrase);
			await checkScreen(page);
			await click(page, m.settings_key_replace());
			await expectScreen(page, m.key_made_title());
			await checkScreen(page);
			await deleteOlder(page);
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

			await lockTime(page).selectOption(m.settings_lock_choice({ minutes: 30 }));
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
			await expect(page.getByRole("button", { name: m.older_delete() })).toHaveCount(0); // the new key opens none of them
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
			await deleteOlder(page);
			await click(page, m.done());

			await click(page, m.settings_key_remove());
			await expectScreen(page, m.key_remove_title());
			await checkScreen(page);
			await field(page, m.passphrase_current()).fill(newPassphrase);
			await click(page, m.settings_key_remove());
			await expectScreen(page, m.key_removed_title());
			await expect(page.getByText(m.key_removed_text())).toBeVisible();
			await deleteOlder(page);
			await click(page, m.done());
			await expect(page.getByText(m.settings_key_missing())).toBeVisible();

			await click(page, m.back());
			await click(page, m.lock());
			await unlock(page, newPassphrase);
			await openSettings(page);
			await expect(lockTime(page)).toHaveValue(/^30$|^\d$/);
			await expect(lockTime(page).locator("option:checked")).toHaveText(m.settings_lock_choice({ minutes: 30 }));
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
			await click(page, m.backups_later());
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

/** Locks the journal as another tab would. A real one is not needed, and WebKit on Windows can stop drawing the tab behind it. */
const lockElsewhere = async (page: Page) => expect(await ask(page, "/api/lock")).toBeUndefined();

/** Lets the app answer a request without passing the answer on to the page. */
const letAppAnswer = (route: Route) =>
	route.fetch({ headers: { ...route.request().headers(), "sec-fetch-site": "same-origin" } }); // which Playwright leaves out

async function fillPassphraseChange(page: Page) {
	await openSettings(page);
	await click(page, m.passphrase_change());
	await field(page, m.passphrase_current()).fill(passphrase);
	await choosePassphrase(page, newPassphrase);
}

for (const [name, answer, notice] of [
	["was finished", "real", m.notice_passphrase_changed],
	["was stopped", { status: 401, json: { error: "locked" } }, m.notice_passphrase_kept],
	["failed for an unknown reason", { status: 500, json: { error: "internal" } }, m.notice_passphrase_unsure],
	["got half an answer", { status: 409, body: '{"error":"dam' }, m.notice_passphrase_unsure],
	["got no answer", "none", m.notice_passphrase_unsure],
] as const) {
	test(`after locking, the page shows the right notice for a change of the passphrase that ${name}`, async ({ openTab }) => {
		const page = await openTab();
		await createJournal(page);
		await fillPassphraseChange(page);
		await page.route("**/api/passphrase", async (route) => {
			const response = answer === "real" ? await letAppAnswer(route) : undefined;
			await lockElsewhere(page);
			await expectLocked(page);
			if (answer === "none") await route.abort();
			else await route.fulfill(answer === "real" ? { response } : answer);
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

async function fillKeyChange(page: Page) {
	await openSettings(page);
	await click(page, m.settings_key_replace());
	const key = await shownKey(page);
	await click(page, m.continue());
	await typeGroup(page, key);
	await field(page, m.passphrase_current()).fill(passphrase);
}

for (const [name, path, button, notice, fill] of [
	["a change of the passphrase", "/api/passphrase", m.passphrase_change, m.notice_passphrase_unsure, fillPassphraseChange],
	["the replacement of a forgotten passphrase", "/api/passphrase", m.passphrase_change, m.notice_passphrase_unsure, async (page: Page, key: string) => {
		await click(page, m.lock());
		await click(page, m.locked_forgot());
		await unlockWithKey(page, key);
		await expectScreen(page, m.new_passphrase_title());
		await choosePassphrase(page, newPassphrase);
	}],
	["the replacement of the recovery key", "/api/recovery-key", m.settings_key_replace, m.notice_key_unsure, fillKeyChange],
	["the removal of the recovery key", "/api/recovery-key/remove", m.settings_key_remove, m.notice_key_unsure, async (page: Page) => {
		await openSettings(page);
		await click(page, m.settings_key_remove());
		await field(page, m.passphrase_current()).fill(passphrase);
	}],
] as const) {
	test(`a page that loses the answer and then finds the journal locked is not certain about ${name}`, async ({ openTab }) => {
		const page = await openTab();
		await fill(page, await createJournalWithKey(page));
		await page.route(`**${path}`, async (route) => {
			await setVisibility(page, "hidden"); // so that no stream tells the page about locking
			expect((await letAppAnswer(route)).status()).toBe(204);
			await lockElsewhere(page);
			await route.abort();
		});
		const lost = page.waitForEvent("requestfailed", (request) => request.url().endsWith(path));
		await click(page, button());
		await lost; // during a slow backup, the page can find out about locking before this
		await expect(status(page, notice())).toBeVisible();
		await expectLocked(page);
	});
}

const useless = (page: Page) => status(page, m.notice_key_useless());

test("a writer who has taken a new recovery key is told that it will never work if the journal is locked before the last step", async ({ openTab }) => {
	const page = await openTab();
	const key = await createJournalWithKey(page);
	const lockAndUnlock = async (isTaken: boolean) => {
		await lockElsewhere(page);
		await expectLocked(page);
		await expect(useless(page)).toHaveCount(isTaken ? 1 : 0);
		if (isTaken) await checkScreen(page);
		await unlock(page);
		await expectOpen(page);
	};
	await openSettings(page);
	await click(page, m.settings_key_replace());
	await shownKey(page);
	await lockAndUnlock(false);

	await openSettings(page);
	await click(page, m.settings_key_replace());
	await shownKey(page);
	await page.evaluate(() => Object.defineProperty(navigator.clipboard, "writeText", { value: () => Promise.resolve() }));
	await click(page, m.key_copy());
	await lockAndUnlock(true);

	await fillKeyChange(page);
	await lockAndUnlock(true);

	await fillKeyChange(page);
	await page.route("**/api/recovery-key", async (route) => {
		await lockElsewhere(page);
		await expectLocked(page);
		await route.fulfill({ status: 401, json: { error: "locked" } });
	});
	const answered = page.waitForResponse("**/api/recovery-key");
	await click(page, m.settings_key_replace());
	await answered;
	await expect(useless(page)).toBeVisible();
	await expectLocked(page);

	await click(page, m.locked_forgot());
	await unlockWithKey(page, key); // the old one still works
	await expectScreen(page, m.new_passphrase_title());
	await choosePassphrase(page, newPassphrase);
	await click(page, m.passphrase_change());
	await click(page, m.settings_key_replace());
	await shownKey(page);
	await click(page, m.continue());
	await lockElsewhere(page);
	await expectLocked(page);
	await expect(useless(page)).toBeVisible();
});

test("locking the journal closes the question about older backups", async ({ openTab }) => {
	const page = await openTab();
	await createJournal(page);
	await awaitBackup(page);
	await openSettings(page);
	await click(page, m.older_delete());
	await expect(page.getByRole("dialog")).toContainText(m.older_text());
	await lockElsewhere(page);
	await expectLocked(page);
	await expect(page.locator("dialog")).toHaveCount(0);
	await unlock(page);
	await expectOpen(page);
	await expect(page.locator("dialog")).toHaveCount(0);
});

test("a new recovery key that was added just before the journal was locked is not called useless", async ({ openTab }) => {
	const page = await openTab();
	await createJournalWithKey(page);
	await fillKeyChange(page);
	await click(page, m.settings_key_replace());
	await expectScreen(page, m.key_made_title());
	await lockElsewhere(page);
	await expectLocked(page);
	await expect(page.getByRole("status").filter({ hasText: /\S/ })).toHaveCount(1); // only that the journal is locked

	await unlock(page);
	await fillKeyChange(page);
	await page.route("**/api/recovery-key", async (route) => {
		await letAppAnswer(route);
		await route.abort();
	});
	await click(page, m.settings_key_replace());
	await expect(page.getByText(m.notice_key_unsure())).toBeVisible();
	await lockElsewhere(page);
	await expectLocked(page);
	await expect(status(page, m.notice_key_unsure())).toBeVisible();
	await expect(useless(page)).toHaveCount(0);
});

test("a writer who has taken a recovery key during setup is told that it will never work if the app ends before the last step", async ({ openTab, app }) => {
	const page = await openTab();
	await choosePassphrase(page);
	await click(page, m.continue());
	await shownKey(page);
	await click(page, m.continue());
	await app.crash();
	await expectGone(page);
	await expect(useless(page)).toBeVisible();
});

async function fillSetup(page: Page) {
	await choosePassphrase(page);
	await click(page, m.continue());
	const key = await shownKey(page);
	await click(page, m.continue());
	await typeGroup(page, key);
}

test("a recovery key is not called useless if the app ends while it creates the journal", async ({ openTab, app }) => {
	const page = await openTab();
	await fillSetup(page);
	await page.route("**/api/journal", async (route) => {
		await letAppAnswer(route);
		await app.crash();
		await route.abort();
	});
	await click(page, m.setup_create());
	await expectGone(page);
	await expect(status(page, m.notice_key_unsure())).toBeVisible();
});

test("a writer is told that the recovery key will never work if another tab has created the journal", async ({ openTab }) => {
	const page = await openTab();
	const other = await openTab();
	await expectScreen(other, m.setup_title());
	await fillSetup(page);
	await createJournal(other);
	await page.bringToFront();
	await click(page, m.setup_create());
	await expectLocked(page);
	await expect(useless(page)).toBeVisible();
});

test("a recovery key that may be the current one is not called useless", async ({ openTab }) => {
	const page = await openTab();
	await createJournalWithKey(page);
	await fillKeyChange(page);
	await page.route("**/api/recovery-key", async (route) => {
		await letAppAnswer(route);
		await route.abort();
	});
	await click(page, m.settings_key_replace());
	await expect(page.getByText(m.notice_key_unsure())).toBeVisible();
	await click(page, m.key_show_again());
	await click(page, m.back());
	await expectScreen(page, m.settings());
});

async function openWithoutPassphrase(page: Page) {
	const key = await createJournalWithKey(page);
	await click(page, m.lock());
	await click(page, m.locked_forgot());
	await unlockWithKey(page, key);
	await expectScreen(page, m.new_passphrase_title());
}

for (const look of looks) {
	test.describe(`${look.language}, ${look.theme}`, () => {
		test.use({ settings: look });

		test("the page goes on if the new passphrase was set but the answer was lost", async ({ openTab }) => {
			const page = await openTab();
			await openWithoutPassphrase(page);
			await choosePassphrase(page, newPassphrase);
			await page.route("**/api/passphrase", async (route) => {
				expect((await letAppAnswer(route)).status()).toBe(204);
				await route.abort();
			});
			await click(page, m.passphrase_change());
			await expectScreen(page, m.new_passphrase_unclear_title());
			await checkScreen(page);
			await click(page, m.done());
			await expectOpen(page);
			await click(page, m.lock());
			await unlock(page, newPassphrase);
			await expectOpen(page);
		});
	});
}

test("a copied tab goes on if the other one has set the new passphrase", async ({ openTab, context }) => {
	const page = await openTab();
	await openWithoutPassphrase(page);
	const copied = context.waitForEvent("page");
	await page.evaluate(() => void open("/"));
	const copy = await copied;
	await expectScreen(copy, m.new_passphrase_title());
	await choosePassphrase(page, newPassphrase);
	await click(page, m.passphrase_change());
	await expectScreen(page, m.passphrase_changed_title());

	await copy.bringToFront();
	await choosePassphrase(copy, "ten more deer follow slowly");
	await click(copy, m.passphrase_change());
	await expectScreen(copy, m.new_passphrase_unclear_title());
	await click(copy, m.done());
	await expectOpen(copy);
	await click(copy, m.lock());
	await unlock(copy, newPassphrase);
	await expectOpen(copy);
});

test("a page that is not certain about a change stays so when a second try is refused", async ({ openTab }) => {
	const page = await openTab();
	await createJournalWithKey(page);
	await fillKeyChange(page);
	await page.route("**/api/recovery-key", async (route) => {
		await letAppAnswer(route);
		await route.abort();
	});
	await click(page, m.settings_key_replace());
	await expect(page.getByText(m.notice_key_unsure())).toBeVisible();
	await page.unroute("**/api/recovery-key");
	await page.route("**/api/recovery-key", async (route) => {
		await lockElsewhere(page);
		await expectLocked(page);
		await route.fulfill({ status: 401, json: { error: "locked" } });
	});
	const answered = page.waitForResponse("**/api/recovery-key");
	await click(page, m.settings_key_replace());
	await answered;
	await expect(status(page, m.notice_key_unsure())).toBeVisible();
	await expectLocked(page);
});

test("a page that is not certain about a change is certain again after a change that succeeds", async ({ openTab }) => {
	const page = await openTab();
	await createJournalWithKey(page);
	await fillKeyChange(page);
	await page.route("**/api/recovery-key", (route) => route.abort(), { times: 1 });
	await click(page, m.settings_key_replace());
	await expect(page.getByText(m.notice_key_unsure())).toBeVisible();
	await click(page, m.settings_key_replace());
	await expectScreen(page, m.key_made_title());
	await click(page, m.done());
	await click(page, m.back());

	await fillKeyChange(page);
	await page.route("**/api/recovery-key", async (route) => {
		await lockElsewhere(page);
		await expectLocked(page);
		await route.fulfill({ status: 401, json: { error: "locked" } });
	});
	await click(page, m.settings_key_replace());
	await expect(useless(page)).toBeVisible();
	await expectLocked(page);
});

for (const [name, path, lastCheck, button, notice, fill] of [
	["passphrase", "/api/passphrase", "/api/passphrase/check", m.passphrase_change, m.notice_passphrase_kept, fillPassphraseChange],
	["recovery key", "/api/recovery-key", "/api/recovery-key/read", m.settings_key_replace, m.notice_key_useless, fillKeyChange],
] as const) {
	test(`a page that loses the app before it sends a new ${name} says that nothing was changed`, async ({ openTab }) => {
		const page = await openTab();
		await createJournalWithKey(page);
		await fill(page);
		const changes = recordRequests(page, path);
		await page.route(`**${lastCheck}`, async (route) => {
			const response = await letAppAnswer(route);
			const contact = page.waitForResponse("**/api/contact");
			await setVisibility(page, "hidden"); // so that the page asks for the proof again before it sends anything
			await (await contact).finished();
			await page.route("**/api/contact", (route) => route.fulfill({ json: { proof: "unknown" } }));
			await route.fulfill({ response });
		});
		await click(page, button());
		await expectGone(page);
		await expect(status(page, notice())).toBeVisible();
		expect(changes).toEqual([]);
	});

	test(`a page that finds the journal locked before it sends a new ${name} says that nothing was changed`, async ({ openTab }) => {
		const page = await openTab();
		await createJournalWithKey(page);
		await fill(page);
		await page.route(`**${lastCheck}`, async (route) => {
			const response = await letAppAnswer(route);
			await lockElsewhere(page);
			await expectLocked(page);
			await route.fulfill({ response });
		});
		const refused = page.waitForResponse(`**${path}`);
		await click(page, button());
		expect((await refused).status()).toBe(401);
		await page.waitForTimeout(300); // a wrong notice would replace the right one
		await expect(status(page, notice())).toBeVisible();
		await expectLocked(page);
	});
}

test("a change that the browser sends twice is not reported as refused", async ({ app, context }) => {
	const address = new URL(await app.nextAddress());
	const { port } = address;
	let isBroken = false;
	const proxy = createServer((browser) => {
		const server = connect(Number(port), "127.0.0.1");
		let breaks = false;
		browser.on("data", (data) => {
			const text = data.toString("latin1");
			if (!isBroken && text.startsWith("POST /api/passphrase ")) isBroken = breaks = true;
			server.write(text.replace(`Host: 127.0.0.1:${address.port}`, `Host: 127.0.0.1:${port}`), "latin1");
		});
		server.on("data", (data) => {
			if (breaks) browser.destroy(); // Chromium then sends the request again
			else browser.write(data);
		});
		browser.on("error", () => {}).on("close", () => server.destroy());
		server.on("error", () => {}).on("close", () => browser.destroy());
	});
	await new Promise<void>((resolve) => proxy.listen(0, "127.0.0.1", resolve));
	address.port = String((proxy.address() as AddressInfo).port);
	const page = await context.newPage();
	await openAddress(page, address.href);
	await createJournal(page);
	await fillPassphraseChange(page);
	await click(page, m.passphrase_change());
	await expect(page.getByText(m.notice_passphrase_unsure())).toBeVisible();
	expect(isBroken).toBe(true);
	await click(page, m.back());
	await click(page, m.back());
	await click(page, m.lock());
	await unlock(page, newPassphrase);
	await expectOpen(page);
	proxy.close();
});

for (const [name, end] of [
	["quitting", (_: App, page: Page) =>
		page.evaluate(() => fetch("/api/quit", { method: "POST", headers: { Authorization: `Bearer ${sessionStorage.getItem("journal")}` } }))],
	["a crash", (app: App) => app.crash()],
] as const) {
	test(`after ${name}, the page says that it is not certain whether the recovery key was changed`, async ({ app, openTab }) => {
		const page = await openTab();
		await createJournalWithKey(page);
		await openSettings(page);
		await click(page, m.settings_key_remove());
		await field(page, m.passphrase_current()).fill(passphrase);
		await page.route("**/api/recovery-key/remove", async (route) => {
			await end(app, page);
			await expectGone(page);
			await route.abort();
		});
		await click(page, m.settings_key_remove());
		await expect(status(page, m.notice_key_unsure())).toBeVisible();
		await expectGone(page);
		await checkScreen(page);
	});
}
