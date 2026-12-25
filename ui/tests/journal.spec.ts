import { m } from "../src/paraglide/messages.js";
import { checkScreen, createJournal, expect, expectGone, expectLocked, expectOpen, expectScreen, looks, test, unlock } from "./app.ts";

for (const look of looks) {
	test.describe(`${look.language}, ${look.theme}`, () => {
		test.use({ settings: look });

		test("creates a journal, locks it, unlocks it and quits", async ({ openTab }) => {
			const page = await openTab();
			await expectScreen(page, m.setup_title());
			await expect(page.getByLabel(m.passphrase())).toBeFocused();
			await checkScreen(page);
			await createJournal(page);
			await checkScreen(page);

			await page.getByRole("button", { name: m.lock() }).click();
			await expectLocked(page);
			await expect(page.getByLabel(m.passphrase())).toBeFocused();
			await expect(page.getByRole("status")).toHaveText(m.locked_title());
			await unlock(page, "not the right passphrase");
			await expect(page.getByRole("alert")).toHaveText(m.error_wrong_secret());
			await checkScreen(page);
			await unlock(page);
			await expectOpen(page);

			await page.getByRole("button", { name: m.quit() }).click();
			await expectGone(page);
			await checkScreen(page);
		});

		test("explains a tab without a session", async ({ app, openTab, context }) => {
			await openTab();
			const page = await context.newPage();
			await page.goto(app.lastAddress);
			await expectScreen(page, m.no_session_title());
			await checkScreen(page);
		});

		test.describe(() => {
			test.use({ files: { "settings.json": JSON.stringify({ ...look, port: "none" }) } });

			test("says that the settings were damaged", async ({ openTab }) => {
				const page = await openTab();
				await expect(page.getByRole("alert").first()).toHaveText(m.settings_damaged());
				await checkScreen(page);
			});
		});

		test.describe(() => {
			test.use({ files: { "journal/journal.db": "not a database" } });

			test("explains why a journal cannot be opened", async ({ openTab }) => {
				const page = await openTab();
				await expectScreen(page, m.problem_title());
				await expect(page.getByText(m.error_unreadable())).toBeVisible();
				await checkScreen(page);
			});
		});
	});
}
