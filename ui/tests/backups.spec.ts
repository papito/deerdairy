import { chmod, mkdir, mkdtemp, readdir, rename, rm } from "node:fs/promises";
import { tmpdir } from "node:os";
import path from "node:path";
import type { Page } from "@playwright/test";
import { m } from "../src/paraglide/messages.js";
import {
	alert, test as base, checkScreen, choosePassphrase, click, createJournal, expect, expectError, expectOpen, expectScreen, field, looks,
} from "./app.ts";

/** The drive is a folder that does not exist yet. */
const test = base.extend<{ drive: string }>({
	drive: async ({}, use) => {
		const folder = await mkdtemp(path.join(tmpdir(), "deerdairy-"));
		await use(path.join(folder, "A drive with a long name, 日記"));
		await rm(folder, { recursive: true, maxRetries: 10 });
	},
});

const backupsOn = async (drive: string) => (await readdir(drive, { recursive: true })).filter((name) => name.endsWith(".db")).length;
const lastBackup = (page: Page) => page.getByText(m.backups_last({ date: "" }).replace(/\]$/, ""));
const comeBack = (page: Page) => page.evaluate(() => window.dispatchEvent(new Event("focus")));

async function goToBackupStep(page: Page) {
	await choosePassphrase(page);
	await click(page, m.continue());
	await click(page, m.key_skip());
	await click(page, m.key_skip_confirm());
	await expectScreen(page, m.backups_setup_title());
}

for (const look of looks) {
	test.describe(`${look.language}, ${look.theme}`, () => {
		test.use({ settings: look });

		test("setup asks for a backup folder and backs up to it at once", async ({ openTab, drive }) => {
			const page = await openTab();
			await goToBackupStep(page);
			await expect(page.getByText(m.backups_local())).toBeVisible();
			for (const [pasted, error] of [["A drive", m.error_folder_not_absolute()], [drive, m.error_backup_folder_missing()]] as const) {
				await field(page, m.backups_folder()).fill(pasted);
				await click(page, m.backups_folder_use());
				await expectError(page, m.backups_folder(), error);
			}
			await checkScreen(page);
			await mkdir(drive);
			await field(page, m.backups_folder()).fill(` "${drive}" `);
			await page.keyboard.press("Enter");
			await expectScreen(page, m.setup_ready_title());
			expect(await backupsOn(drive)).toBe(1);
			await click(page, m.continue());
			await expectOpen(page);
		});

		test("the settings always show the last good backup, and what is wrong with the folder", async ({ openTab, drive }) => {
			const page = await openTab();
			await createJournal(page);
			await click(page, m.settings());
			await expect(page.getByText(m.backups_local())).toBeVisible();
			await expect(lastBackup(page)).toBeVisible();

			await mkdir(drive);
			await field(page, m.backups_folder()).fill(drive);
			await click(page, m.backups_folder_use());
			await expect(page.getByText(m.backups_done())).toBeVisible();
			await expect(page.getByText(drive)).toBeVisible();
			await expect(page.getByText(m.backups_local())).toHaveCount(0);
			await expect(field(page, m.backups_folder())).toHaveValue("");
			await click(page, m.backups_now());
			await expect(page.getByText(m.backups_done())).toBeVisible();
			await checkScreen(page);

			const expectProblem = async (text: string) => {
				await comeBack(page);
				await expect(alert(page)).toHaveText(text);
				await click(page, m.backups_now());
				await expect(page.getByText(m.backups_done())).toHaveCount(0);
				await expect(alert(page)).toHaveText(text);
				await expect(lastBackup(page)).toBeVisible();
				await checkScreen(page);
			};
			await rm(drive, { recursive: true });
			await expectProblem(m.error_backup_folder_missing());
			// Rights do not stop root, and Node cannot take them away on Windows.
			if (process.platform !== "win32" && process.getuid!() !== 0) {
				await mkdir(drive, { mode: 0o500 });
				await expectProblem(m.error_backup_folder_not_writable());
				await chmod(drive, 0o700);
			}
			await click(page, m.backups_folder_none());
			await expect(page.getByText(m.backups_done())).toBeVisible();
			await expect(page.getByText(m.backups_local())).toBeVisible();
			await expect(alert(page)).toHaveCount(0);
		});

		test("the settings offer to delete older backups, and say first how many there are", async ({ openTab, drive }) => {
			const page = await openTab();
			await createJournal(page);
			await click(page, m.settings());
			await mkdir(drive);
			await field(page, m.backups_folder()).fill(drive);
			await click(page, m.backups_folder_use());
			await expect(page.getByText(m.backups_done())).toBeVisible();

			const dialog = page.getByRole("dialog");
			const deleteOlder = dialog.getByRole("button", { name: m.older_delete() });
			await rename(drive, `${drive} 2`);
			await click(page, m.older_delete());
			await expect(dialog).toContainText(m.error_backup_folder_missing());
			await expect(deleteOlder).toHaveCount(0);
			await checkScreen(page);
			await rename(`${drive} 2`, drive);
			await dialog.getByRole("button", { name: m.try_again() }).click();
			await expect(dialog).toContainText(m.older_backups({ number: 2 }));
			await expect(alert(page)).toHaveText(m.older_only_copy());
			await checkScreen(page);

			await rename(drive, `${drive} 2`);
			await deleteOlder.click();
			await expect(dialog).toContainText(m.error_backup_folder_missing());
			await rename(`${drive} 2`, drive);
			expect(await backupsOn(drive)).toBe(1);
			await dialog.getByRole("button", { name: m.try_again() }).click();
			await deleteOlder.click();
			await expect(dialog).toContainText(m.older_done_text());
			await checkScreen(page);
			await dialog.getByRole("button", { name: m.close() }).click();
			await expect(dialog).toHaveCount(0);
			await click(page, m.older_delete());
			await expect(dialog).toContainText(m.older_backups({ number: 1 }));
			expect(await backupsOn(drive)).toBe(1);
		});

		test("the page explains copies that were set aside", async ({ openTab }) => {
			const page = await openTab();
			await createJournal(page);
			await click(page, m.settings());
			const dialog = page.getByRole("dialog");
			const answers = [{ backups: 0, setAside: 0 }, { backups: 1, setAside: 2, unidentified: 1, asideFolder: "/a/folder" }];
			for (const json of answers) {
				await page.route("**/api/backups/older", (route) => route.fulfill({ json }), { times: 1 });
				await click(page, m.older_delete());
				await expect(dialog).toContainText(json.backups ? m.older_set_aside({ number: 2 }) : m.older_none());
				await checkScreen(page);
				await dialog.getByRole("button", { name: json.backups ? m.cancel() : m.close() }).click();
				await expect(dialog).toHaveCount(0);
			}
		});

		test.describe(() => {
			test.use({ files: async ({ drive }, use) => use({ "settings.json": JSON.stringify({ ...look, backupFolder: drive }) }) });

			test("a warning says that there is no recent backup, until there is one", async ({ openTab, drive }) => {
				const page = await openTab();
				await goToBackupStep(page);
				await expect(page.getByText(drive)).toBeVisible();
				await click(page, m.continue());
				await expectScreen(page, m.setup_ready_title());
				await click(page, m.continue());
				await expectOpen(page);
				await expect(alert(page)).toContainText(m.backups_none());
				await expect(alert(page)).toContainText(m.error_backup_folder_missing());
				await checkScreen(page);

				await page.route("**/api/backups", (route) => route.fulfill({ json: { last: "2026-12-01T12:00:00Z", overdue: true } }), { times: 1 });
				await comeBack(page);
				await expect(alert(page)).toContainText(m.backups_overdue({ date: "Tuesday, December 1, 2026 at 12:00 PM" }));
				await expect(alert(page)).not.toContainText(m.error_backup_folder_missing());

				await click(page, m.backups_settings());
				await expect(page.getByText(m.backups_none())).toBeVisible();
				await mkdir(drive);
				await click(page, m.backups_now());
				await expect(lastBackup(page)).toBeVisible();
				await click(page, m.back());
				await expectOpen(page);
				await expect(alert(page)).toHaveCount(0);
			});
		});
	});
}

test("setup does not lose a click when the first backup finishes during it", async ({ openTab }) => {
	const page = await openTab();
	const backedUp = Promise.withResolvers<void>();
	await page.route("**/api/backups", async (route) => {
		await backedUp.promise;
		await route.continue();
	});
	await goToBackupStep(page);
	await page.getByRole("button", { name: m.backups_later() }).hover();
	await page.mouse.down();
	backedUp.resolve();
	await expect(page.getByText(m.backups_local())).toBeVisible();
	await page.mouse.up();
	await expectScreen(page, m.setup_ready_title());
});
