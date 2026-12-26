import { copyFileSync, mkdtempSync, readFileSync, rmSync } from "node:fs";
import { tmpdir } from "node:os";
import path from "node:path";
import { DatabaseSync } from "node:sqlite";
import { m } from "../src/paraglide/messages.js";
import { checkScreen, click, editor, entries, expect, expectOpen, expectScreen, goBack, looks, showAll, tagField, test, unlock, unlockWithKey } from "./app.ts";

const sample = "../docs/format/sample-journal";
const secrets = JSON.parse(readFileSync(`${sample}/secrets.json`, "utf8"));

/** Returns the sample journal after a change with SQL. Its attachments are missing, which is damage too. */
function changed(statement: string): Buffer {
	const folder = mkdtempSync(path.join(tmpdir(), "deerdairy-"));
	const file = path.join(folder, "journal.db");
	copyFileSync(`${sample}/journal/journal.db`, file);
	const database = new DatabaseSync(file);
	database.exec(statement);
	database.close();
	const content = readFileSync(file);
	rmSync(folder, { recursive: true });
	return content;
}

for (const look of looks) {
	test.describe(`${look.language}, ${look.theme}`, () => {
		test.use({
			settings: look,
			files: { "journal/journal.db": changed("UPDATE records SET data = x'00' WHERE id = x'00000000000000000000000000000001'; UPDATE top SET data = x'00'") },
		});

		test("shows how much of a journal is damaged, and that it can only be read", async ({ openTab }) => {
			const page = await openTab();
			await unlock(page, secrets.passphrase);
			await expectOpen(page);
			for (const text of [
				m.damage_title(), m.damage_items({ number: 1 }), m.damage_attachments({ number: 3 }), m.damage_structure(), m.damage_read_only(),
				m.open_last_change_unknown(),
			]) {
				await expect(page.getByText(text)).toBeVisible();
			}
			await checkScreen(page);
			await expect(page.getByRole("button", { name: m.entry_new() })).toHaveCount(0);
			await showAll(page);
			await entries(page).getByRole("button").first().click();
			await expect(editor(page)).toHaveAttribute("contenteditable", "false");
			await expect(editor(page)).toHaveText(/\S/);
			for (const way of [page.getByRole("toolbar"), tagField(page), page.getByRole("button", { name: m.entry_delete() })]) await expect(way).toHaveCount(0);
			await checkScreen(page);
			await goBack(page);
			await expectOpen(page);

			await entries(page).getByRole("button", { name: "Continued, and finished." }).click();
			await page.locator("article summary").click();
			await expect(page.getByText(m.version_from_tab())).toBeVisible();
			await expect(page.getByRole("button", { name: m.versions_clear() })).toHaveCount(0);
			await page.locator("article details li").last().getByRole("button").click();
			const dialog = page.getByRole("dialog");
			await expect(dialog).toContainText("To be continued");
			await expect(dialog.getByRole("button")).toHaveText([m.close()]);
			await checkScreen(page);
			await page.keyboard.press("Escape");
			await expect(page.locator("dialog")).toHaveCount(0);
			await click(page, m.deleted_title());
			await expect(entries(page)).toHaveCount(2);
			const changes = page.getByRole("button", { name: new RegExp([m.restore(), m.delete_for_good()].map((name) => name.replace(/[[\]]/g, "\\$&")).join("|")) });
			await expect(changes).toHaveCount(0);
			await checkScreen(page);
			await entries(page).getByRole("button", { name: "In Recently deleted" }).click();
			await expect(page.getByText(m.entry_deleted())).toBeVisible();
			await expect(changes).toHaveCount(0);
			await page.keyboard.press("n");
			await expect(editor(page)).toHaveText("In Recently deleted");

			await click(page, m.settings());
			await expect(page.getByText(m.settings_damage())).toBeVisible();
			for (const setting of await page.locator("select, input").all()) {
				const label = await setting.evaluate((element: HTMLSelectElement | HTMLInputElement) => element.labels![0]!.textContent.trim());
				await expect(setting, label).toBeEnabled({ enabled: label === m.settings_theme() });
			}
			await page.getByLabel(m.settings_theme()).selectOption(look.theme === "light" ? "dark" : "light");
			await expect(page.getByText(m.settings_saved(), { exact: true })).toBeVisible();
			await expect(page.getByText(m.backups_damage())).toBeVisible();
			for (const name of [m.backups_now(), m.passphrase_change(), m.settings_key_replace(), m.settings_key_remove()]) {
				await expect(page.getByRole("button", { name })).toHaveCount(0);
			}
			await checkScreen(page);
			await click(page, m.settings_key_check());
			await page.getByRole("textbox").fill(secrets.recoveryKey);
			await click(page, m.key_check());
			await expectScreen(page, m.key_checked_title());
		});

		test("opens a damaged journal with the recovery key, although there is no new passphrase yet", async ({ openTab }) => {
			const page = await openTab();
			await click(page, m.locked_forgot());
			await unlockWithKey(page, secrets.recoveryKey);
			await expectScreen(page, m.open_title());
			await expect(page.getByText(m.damage_passphrase())).toBeVisible();
			await expect(page.getByRole("button", { name: m.settings() })).toHaveCount(0);
			await checkScreen(page);
			await click(page, m.lock());
			await expectScreen(page, m.locked_title());
		});

		test.describe(() => {
			test.use({ files: { "journal/journal.db": "not a database" } });

			test("offers other journals if this one cannot be opened", async ({ openTab }) => {
				const page = await openTab();
				await expectScreen(page, m.problem_title());
				await click(page, m.new_journal());
				await click(page, m.new_journal_confirm());
				await expectScreen(page, m.setup_title());
				await click(page, m.setup_aside());
				await page.getByRole("button").filter({ hasNotText: m.back() }).click();
				await expectScreen(page, m.problem_title());
			});

			test("lets the writer try again, before and after the problem is fixed", async ({ app, openTab }) => {
				const page = await openTab();
				await expectScreen(page, m.problem_title());
				await click(page, m.try_again());
				await expect(page.getByRole("heading", { level: 1 })).toBeFocused();
				await expectScreen(page, m.problem_title());
				await app.write("journal/journal.db", readFileSync(`${sample}/journal/journal.db`));
				await click(page, m.try_again());
				await expectScreen(page, m.locked_title());
			});
		});
	});
}
