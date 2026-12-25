import { m } from "../src/paraglide/messages.js";
import { checkScreen, click, createJournal, expect, expectError, expectGone, expectLocked, expectOpen, expectScreen, field, looks, openAddress, test, unlock } from "./app.ts";

for (const look of looks) {
	test.describe(`${look.language}, ${look.theme}`, () => {
		test.use({ settings: look });

		test("creates a journal, locks it, unlocks it and quits", async ({ openTab }) => {
			const page = await openTab();
			await expectScreen(page, m.setup_title());
			await createJournal(page);
			await checkScreen(page);

			await click(page, m.lock());
			await expectLocked(page);
			await expect(field(page, m.passphrase())).toBeFocused();
			await expect(page.getByRole("status").first()).toHaveText(m.locked_title());
			await unlock(page, "not the right passphrase");
			await expectError(page, m.passphrase(), m.error_wrong_passphrase());
			await checkScreen(page);
			await unlock(page);
			await expectOpen(page);

			await click(page, m.quit());
			await expectGone(page);
			await checkScreen(page);
		});

		test("explains a tab without a session", async ({ app, openTab, context }) => {
			await openTab();
			const page = await context.newPage();
			await openAddress(page, app.lastAddress);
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
