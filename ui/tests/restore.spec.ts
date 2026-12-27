import { cpSync, globSync, readFileSync } from "node:fs";
import { mkdir, mkdtemp, rm } from "node:fs/promises";
import { tmpdir } from "node:os";
import path from "node:path";
import type { Page } from "@playwright/test";
import { m } from "../src/paraglide/messages.js";
import {
	addAttachment, addEntry, ask, test as base, checkScreen, choosePassphrase, click, createJournal, expect, expectError, expectLocked, expectOpen, expectScreen, field,
	lock, lockAndClose, looks, passphrase, storedTexts, tabTo,
} from "./app.ts";

const testdata = "../internal/backup/testdata";
/** A backup of another journal, by its path in the folder of all backups. */
const [committed] = globSync("*/*.db", { cwd: `${testdata}/Deer Dairy backups` }) as [string];
const contents = JSON.parse(readFileSync(`${testdata}/contents.json`, "utf8"));
const committedTexts = contents.entries.map(({ text }: { text: string }) => text).sort();
const committedFile = readFileSync(path.join(testdata, "Deer Dairy backups", committed));

/** The drive has the backup of another journal, and an empty folder. */
const test = base.extend<{ drive: string }>({
	drive: async ({}, use) => {
		const folder = await mkdtemp(path.join(tmpdir(), "deerdairy-"));
		cpSync(testdata, folder, { recursive: true });
		await mkdir(path.join(folder, "empty"));
		await use(folder);
		await rm(folder, { recursive: true, maxRetries: 10 });
	},
});

const backups = (page: Page) => page.getByRole("button", { name: m.restore_from({ date: "" }).replace(/\]$/, "") });
const headings = (page: Page) => page.getByRole("heading", { level: 2 });

async function show(page: Page, folder: string) {
	await field(page, m.backups_folder()).fill(folder);
	await click(page, m.restore_show());
}

async function restoreWith(page: Page, label: string, secret: string) {
	await field(page, label).fill(secret);
	await click(page, m.restore());
}

for (const look of looks) {
	test.describe(`${look.language}, ${look.theme}`, () => {
		test.use({ settings: look, files: { [`backups/${committed}`]: committedFile } });

		test("restores an older backup from the locked screen, and keeps the journal that was in use", async ({ openTab, drive }) => {
			const page = await openTab();
			await createJournal(page);
			await addEntry(page, "Before the backup");
			await ask(page, "/api/backups/make");
			await addEntry(page, "After the backup");
			await lock(page);
			await expectLocked(page);
			await click(page, m.restore_backup());

			await expectScreen(page, m.restore_backup());
			await expect(field(page, m.backups_folder())).toHaveValue(/backups$/); // it comes with the state after locking, and would replace a typed one
			const offered = await field(page, m.backups_folder()).inputValue();
			for (const [folder, error] of [
				["backups", m.error_folder_not_absolute()],
				[path.join(drive, "missing"), m.error_backup_folder_missing()],
				[path.join(drive, "empty"), m.error_no_backups()],
			] as const) {
				await show(page, folder);
				await expectError(page, m.backups_folder(), error);
			}
			await checkScreen(page);
			await show(page, offered);
			await expectScreen(page, m.restore_choose_title());
			await expect(headings(page)).toHaveText([m.restore_current(), m.restore_other()]);
			await expect(backups(page)).toHaveCount(2);
			await checkScreen(page);

			const name = await backups(page).first().innerText();
			await backups(page).first().click();
			await expectScreen(page, name);
			await expect(page.getByText(m.restore_aside({ forgot: m.locked_forgot(), aside: m.setup_aside() }))).toBeVisible();
			await restoreWith(page, m.restore_passphrase(), "not the right passphrase");
			await expectError(page, m.restore_passphrase(), m.error_wrong_passphrase());
			await checkScreen(page);
			await restoreWith(page, m.restore_passphrase(), passphrase);
			await expectOpen(page);
			expect(await storedTexts(page)).toEqual(["Before the backup"]);

			await lock(page);
			await click(page, m.locked_forgot());
			await click(page, m.setup_aside());
			await page.getByRole("button").filter({ hasNotText: m.back() }).click();
			await field(page, m.passphrase()).fill(passphrase);
			await click(page, m.locked_unlock());
			await expectOpen(page);
			expect(await storedTexts(page)).toEqual(["After the backup", "Before the backup"]);
		});

		test("restores and repairs without an attachment that cannot be read only if the writer chooses that", async ({ app, openTab }) => {
			const page = await openTab();
			await createJournal(page);
			await addAttachment(page, "lake.txt", "the lake");
			await ask(page, "/api/backups/make");
			await lockAndClose(page);
			const folders = (await app.files("backups")).map((journal) => `backups/${journal}/attachments`);
			const [folder] = folders.filter((folder) => !committed.startsWith(folder.split("/")[1]!)) as [string];
			const [file] = (await app.files(folder)) as [string];
			await app.write(`${folder}/${file}.online`, Buffer.from("")); // as some sync services do
			await app.remove(`${folder}/${file}`);

			await click(page, m.restore_backup());
			await click(page, m.restore_show());
			await backups(page).first().click();
			await restoreWith(page, m.restore_passphrase(), passphrase);
			const alert = page.getByRole("alert").filter({ hasText: m.error_backup_attachments_unreadable() });
			await expect(alert).toContainText(m.damage_unreadable_text());
			await checkScreen(page);
			await click(page, m.damage_unreadable_continue());
			await expectOpen(page);
			await expect(page.getByText(m.damage_attachments({ number: 1 }))).toBeVisible();

			await click(page, m.damage_drop());
			const dialog = page.getByRole("dialog");
			await dialog.getByRole("button", { name: m.damage_drop() }).click();
			await expect(dialog.getByRole("alert")).toContainText(m.damage_unreadable_text());
			await checkScreen(page);
			await dialog.getByRole("button", { name: m.damage_unreadable_continue() }).click();
			await expect(page.getByText(m.damage_repaired_title())).toBeVisible();
			expect(await app.files(folder)).toEqual([`${file}.online`]);
		});

		test("restores a backup from another computer during setup, with the passphrase or the recovery key", async ({ openTab, drive }) => {
			const page = await openTab();
			const open = async () => {
				await click(page, m.restore_backup());
				await show(page, drive);
				await expect(headings(page)).toHaveCount(0);
				await backups(page).click();
			};
			await open();
			await expect(page.getByText(m.locked_forgot())).toHaveCount(0); // there is no journal to set aside
			await click(page, m.passphrase_use_key());
			await restoreWith(page, m.restore_key(), contents.recoveryKey.slice(5));
			await expectError(page, m.restore_key(), m.key_typo_length({ characters: 24 }));
			await checkScreen(page);
			await restoreWith(page, m.restore_key(), contents.recoveryKey);
			await expectScreen(page, m.new_passphrase_title());
			await choosePassphrase(page);
			await click(page, m.passphrase_change());
			await click(page, m.new_passphrase_keep_key());
			await expectScreen(page, m.backups_setup_title());
			await checkScreen(page);
			await click(page, m.backups_later());
			await click(page, m.continue());
			await expectOpen(page);
			expect(await storedTexts(page)).toEqual(committedTexts);

			await lock(page);
			await click(page, m.locked_forgot());
			await click(page, m.new_journal());
			await click(page, m.new_journal_confirm());
			await expectScreen(page, m.setup_title());
			await open();
			await restoreWith(page, m.restore_passphrase(), contents.passphrase);
			await expectScreen(page, m.backups_setup_title());
			await field(page, m.backups_folder()).fill(drive);
			await click(page, m.backups_folder_use());
			await expectScreen(page, m.setup_ready_title());
			await click(page, m.continue());
			await expectOpen(page);
			expect(await storedTexts(page)).toEqual(committedTexts);
		});

		test.describe(() => {
			test.use({
				files: {
					"journal/journal.db": "not a database",
					[`backups/${committed}`]: committedFile,
					"backups/0123456789abcdef0123456789abcdef/2026-12-25T10-00-00Z.db": "not a database",
				},
			});

			test("restores a backup by keyboard alone if the journal cannot be opened", async ({ openTab }) => {
				const page = await openTab();
				const press = async (name: string) => {
					await tabTo(page, page.getByRole("button", { name, exact: true }));
					await page.keyboard.press("Enter");
				};
				const pressBackup = async (number: number) => {
					await tabTo(page, backups(page).nth(number));
					await page.keyboard.press("Enter");
				};
				await expectScreen(page, m.problem_title());
				await press(m.restore_backup());
				await press(m.back());
				await expectScreen(page, m.problem_title());
				await press(m.restore_backup());
				await expect(field(page, m.backups_folder())).toBeFocused();
				await page.keyboard.press("Enter");
				await expect(headings(page)).toHaveText([m.restore_number({ number: 1 }), m.restore_number({ number: 2 })]);
				await press(m.back());
				await expectScreen(page, m.restore_backup());
				await press(m.restore_show());

				await pressBackup(1);
				await tabTo(page, field(page, m.restore_passphrase()));
				await page.keyboard.insertText(contents.passphrase);
				await page.keyboard.press("Enter");
				await expect(page.getByRole("alert").filter({ hasText: m.error_backup_unusable() })).toBeVisible();
				await checkScreen(page);
				await press(m.back());
				await expectScreen(page, m.restore_choose_title());
				await pressBackup(0);
				await tabTo(page, field(page, m.restore_passphrase()));
				await expect(field(page, m.restore_passphrase())).toHaveValue("");
				await page.keyboard.insertText(contents.passphrase);
				await page.keyboard.press("Enter");
				await expectOpen(page);
				expect(await storedTexts(page)).toEqual(committedTexts);
			});
		});
	});
}
