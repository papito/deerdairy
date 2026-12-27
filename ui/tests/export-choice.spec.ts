import { readdir, readFile } from "node:fs/promises";
import path from "node:path";
import type { Page } from "@playwright/test";
import { m } from "../src/paraglide/messages.js";
import { addAttachment, addEntry, alert, checkScreen, click, createJournal, entries, expect, expectScreen, field, looks, showAll, today } from "./app.ts";
import { exportTo, openExport, test } from "./exports.ts";

const choice = (page: Page, name: string) => page.getByRole("radio", { name, exact: true });

/** The only export in a folder. */
async function readExport(folder: string) {
	const [name, ...others] = await readdir(folder);
	expect(others).toEqual([]);
	const { entries, tags } = JSON.parse(await readFile(path.join(folder, name!, "journal.json"), "utf8"));
	const files = (await readdir(path.join(folder, name!), { recursive: true })).map((file) => file.replaceAll("\\", "/")).sort();
	return { texts: entries.map(({ text }: { text: string }) => text), tags: tags.map(({ name }: { name: string }) => name), files };
}

for (const look of looks) {
	test.describe(`${look.language}, ${look.theme}`, () => {
		test.use({ settings: look });

		test("the export has exactly the results of a search with a tag and dates", async ({ openTab, folder }) => {
			const page = await openTab();
			await createJournal(page);
			const [photo, other] = [await addAttachment(page, "lake.txt", "a lake"), await addAttachment(page, "other.txt", "a swan")];
			await addEntry(page, "Lake one", { date: "2026-11-30", newTags: ["Water"] });
			await addEntry(page, "Lake two", { date: "2026-12-01", newTags: ["Water", "Summer holiday"], addAttachments: [photo] });
			await addEntry(page, "Lake three", { date: "2026-12-02", newTags: ["Work"], addAttachments: [other] });
			await addEntry(page, "Swan", { date: "2026-12-03", newTags: ["Water"] });
			await addEntry(page, "Lakes", { date: "2026-12-04", newTags: ["Water"] });
			await addEntry(page, "Lake four", { date: "2026-12-05", newTags: ["Water"] });
			await addEntry(page, "Today");
			await page.reload();
			await page.getByRole("button", { name: "Water" }).click();
			await page.getByRole("combobox", { name: m.search(), exact: true }).fill("lake");
			await field(page, m.range_from()).fill("2026-12-01");
			await field(page, m.range_to()).fill("2026-12-04");
			await expect(entries(page)).toHaveText([/Lakes/, /Lake two/]);

			await openExport(page);
			await expect(choice(page, m.export_everything())).toBeChecked();
			await choice(page, m.range()).check();
			await expect(page.getByRole("status").filter({ hasText: /\d/ })).toBeVisible();
			await checkScreen(page);
			await choice(page, m.export_results()).check();
			await expect(choice(page, m.export_results())).toHaveAccessibleDescription(new RegExp(`lake.*2026.*Water.*${m.entries({ number: 2 }).replace(/[[\]]/g, "\\$&")}`));
			await checkScreen(page);
			await exportTo(page, folder);
			await expectScreen(page, m.export_done_title());
			expect(await readExport(folder)).toEqual({
				texts: ["Lake two", "Lakes"],
				tags: ["Summer holiday", "Water"],
				files: ["2026", "2026/2026-12-01.md", "2026/2026-12-04.md", "2026/attachments", "2026/attachments/lake.txt", "README.txt", "journal.json"],
			});
		});
	});
}

test("a date range without entries exports nothing, and another one works", async ({ openTab, folder }) => {
	const page = await openTab();
	await createJournal(page);
	await addEntry(page, "Before", { date: "2025-01-01" });
	await addEntry(page, "Within", { date: "2025-02-01" });
	await showAll(page);
	await expect(entries(page)).toHaveCount(2);
	await openExport(page);
	await expect(page.getByRole("radio")).toHaveCount(2); // all entries are not a choice of their own
	await choice(page, m.range()).check();
	await field(page, m.range_from()).fill("2025-01-02");
	await field(page, m.range_to()).fill("2025-01-31");
	await expect(page.getByText(m.entries_none())).toBeVisible();
	await exportTo(page, folder);
	await expect(alert(page).filter({ hasText: m.error_export_no_entries() })).toBeVisible();
	expect(await readdir(folder)).toEqual([]);
	await field(page, m.range_to()).fill("2024-01-31");
	await expect(page.getByText(m.range_reversed())).toBeVisible();
	await checkScreen(page);
	await field(page, m.range_to()).focus();
	for (const _ of ["month", "day", "year"]) for (const key of ["Backspace", "ArrowRight"]) await page.keyboard.press(key);
	await expect(field(page, m.range_to())).toHaveValue("");
	await expect(page.getByText(m.entries({ number: 1 }))).toBeVisible();
	await click(page, m.export());
	await expectScreen(page, m.export_done_title());
	expect((await readExport(folder)).texts).toEqual(["Within"]);
});

test("the last list can be exported without a search, unless it has no entries", async ({ openTab, folder }) => {
	const page = await openTab();
	await createJournal(page);
	await addEntry(page, "Tagged", { newTags: ["Water"] });
	await addEntry(page, "Not tagged");
	await page.reload();
	await page.getByRole("button", { name: "Water" }).click();
	await expect(entries(page)).toHaveCount(1);
	await field(page, m.range_from()).fill("2099-01-01");
	await expect(entries(page)).toHaveCount(0);
	const counted = page.waitForResponse("**/api/entries/list");
	await openExport(page);
	await counted;
	await expect(page.getByRole("radio")).toHaveCount(2);
	await click(page, m.back());
	await click(page, m.back());
	await field(page, m.range_from()).fill(today());
	await expect(entries(page)).toHaveCount(1);
	await openExport(page);
	await choice(page, m.export_list()).check();
	await exportTo(page, folder);
	await expectScreen(page, m.export_done_title());
	expect((await readExport(folder)).texts).toEqual(["Tagged"]);
});
