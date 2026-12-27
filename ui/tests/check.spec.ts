import { m } from "../src/paraglide/messages.js";
import {
	addAttachment, addEntry, alert, answerOf, checkScreen, click, createJournal, editor, expect, expectLocked, expectOpen, expectSaved, looks, startEntry, test, unlock,
} from "./app.ts";

for (const look of looks) {
	test.describe(`${look.language}, ${look.theme}`, () => {
		test.use({ settings: look });

		test("a check says what it has found, and leads to the repair", async ({ app, openTab }) => {
			const page = await openTab();
			await createJournal(page);
			const photo = await addAttachment(page, "lake.txt", "The lake");
			await addEntry(page, "", { addAttachments: [photo] });
			await click(page, m.settings());
			const [asked, released] = [Promise.withResolvers<void>(), Promise.withResolvers<void>()];
			await page.route("**/api/check", async (route) => {
				if (route.request().method() === "GET") return route.continue();
				const response = await answerOf(route);
				asked.resolve();
				await released.promise;
				await route.fulfill({ response });
			});
			await click(page, m.check_now());
			await asked.promise;
			await expect(page.getByText(m.check_working())).toBeVisible();
			await checkScreen(page);
			released.resolve();
			await expect(page.getByText(m.check_fine())).toBeVisible();
			await expect(page.getByText(m.check_last({ date: "" }).replace(/\]$/, ""))).toBeVisible();
			await checkScreen(page);

			const [file] = await app.files("journal/attachments");
			await app.write(`journal/attachments/${file}`, Buffer.alloc("The lake".length + 28));
			await click(page, m.check_now());
			await expect(alert(page)).toContainText(m.damage_attachments({ number: 1 }));
			await expect(page.getByText(m.check_fine())).toHaveCount(0);
			await checkScreen(page);
			await click(page, m.back());
			await expect(alert(page)).toContainText(m.check_found_title());
			await checkScreen(page);
			await startEntry(page);
			await editor(page).pressSequentially("Still writing");
			await expectSaved(page);
			await click(page, m.check_found_lock());
			await expectLocked(page);
			await unlock(page);
			await expectOpen(page);
			await expect(page.getByText(m.damage_title())).toBeVisible();
			await expect(page.getByText(m.damage_attachments({ number: 1 }))).toBeVisible();
			await expect(page.getByText(m.check_found_title())).toHaveCount(0);
			await click(page, m.damage_drop());
			await page.getByRole("dialog").getByRole("button", { name: m.damage_drop() }).click();
			await expect(page.getByText(m.damage_repaired_title())).toBeVisible();
		});

		test("the page warns about attachments in the backups that cannot be replaced", async ({ openTab }) => {
			const page = await openTab();
			await createJournal(page);
			await page.route("**/api/backups", (route) => route.fulfill({ json: { last: "2026-12-01T12:00:00Z", problem: "backup_copy_unusable" } }));
			await page.evaluate(() => window.dispatchEvent(new Event("focus")));
			await expect(alert(page)).toHaveText(new RegExp(m.error_backup_copy_unusable().replace(/[[\]]/g, "\\$&")));
			await checkScreen(page);
			await click(page, m.backups_settings());
			await expect(alert(page)).toHaveText(m.error_backup_copy_unusable());
			await checkScreen(page);
		});

		test("the settings show the backups while the first one is running", async ({ openTab }) => {
			const page = await openTab();
			await createJournal(page);
			let isRunning = true;
			await page.route("**/api/backups", async (route) => {
				if (!isRunning) return route.continue();
				await new Promise((resolve) => setTimeout(resolve, 100));
				await route.fulfill({ json: { folder: "/a/drive", running: true } });
			});
			await click(page, m.settings());
			await expect(page.getByText("/a/drive")).toBeVisible();
			await expect(page.getByText(m.backups_working())).toBeVisible();
			await checkScreen(page);
			isRunning = false;
			await expect(page.getByText(m.backups_working())).toHaveCount(0);
			await expect(page.getByText(m.backups_local())).toBeVisible();
		});
	});
}
