import { mkdtemp, readdir, readFile, rm, writeFile } from "node:fs/promises";
import { tmpdir } from "node:os";
import path from "node:path";
import { pathToFileURL } from "node:url";
import type { Page } from "@playwright/test";
import { micromark } from "micromark";
import { m } from "../src/paraglide/messages.js";
import { addAttachment, addEntry, alert, answerOf, checkScreen, click, createJournal, expect, expectError, expectScreen, field, looks, test as base, today } from "./app.ts";

/** folder is an empty folder for exports. */
const test = base.extend<{ folder: string }>({
	folder: async ({}, use) => {
		const folder = await mkdtemp(path.join(tmpdir(), "deerdairy-export-"));
		await use(folder);
		await rm(folder, { recursive: true, maxRetries: 10 });
	},
});

async function openExport(page: Page) {
	await click(page, m.settings());
	await click(page, m.export_title());
	await expectScreen(page, m.export_title());
}

async function exportTo(page: Page, folder: string) {
	await field(page, m.export_folder()).fill(folder);
	await click(page, m.export());
}

for (const look of looks) {
	test.describe(`${look.language}, ${look.theme}`, () => {
		test.use({ settings: look });

		test("the writer sees the warnings, exports the journal and is told where the files are", async ({ openTab, folder }) => {
			const page = await openTab();
			await createJournal(page);
			await addEntry(page, "# By the lake\n\nThree herons.", { newTags: ["Work"] });
			await openExport(page);
			for (const text of [m.export_warning_plain(), m.export_warning_location(), m.export_warning_synced(), m.export_left_out()]) await expect(page.getByText(text)).toBeVisible();
			await checkScreen(page);
			await exportTo(page, folder);
			await expectScreen(page, m.export_done_title());
			const exported = path.join(folder, `Deer Dairy export ${today()}`);
			await expect(page.getByText(exported)).toBeVisible();
			await checkScreen(page);
			expect(await readdir(folder)).toEqual([path.basename(exported)]);
			expect((await readdir(exported)).sort()).toEqual([today().slice(0, 4), "README.txt", "journal.json"]);
			const entry = await readFile(path.join(exported, today().slice(0, 4), `${today()}.md`), "utf8");
			expect(entry).toContain('tags: ["Work"]\nattachments: []\n---\n\n# By the lake\n\nThree herons.\n');
			await click(page, m.done());
			await expectScreen(page, m.settings());
		});
	});
}

test("an exported entry shows its images in a browser", async ({ openTab, folder }) => {
	const page = await openTab();
	await createJournal(page);
	const pixel = Buffer.from("iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR42mNk+M9QDwADhgGAWjR9awAAAABJRU5ErkJggg==", "base64");
	const names = ["lake.png", "lake.png", "100% #1? a)b(c &amp; [d](e).png", "湖 é.png", "no extension"];
	const ids = [];
	for (const name of names) ids.push(await addAttachment(page, name, pixel));
	await addEntry(page, `![One](attachments/${ids[0]}.png) and ![three][3]\n\n[3]: attachments/${ids[2]}.png`, { addAttachments: ids });
	await openExport(page);
	await exportTo(page, folder);
	await expectScreen(page, m.export_done_title());

	const year = path.join(folder, `Deer Dairy export ${today()}`, today().slice(0, 4));
	const [, text] = (await readFile(path.join(year, `${today()}.md`), "utf8")).split(/\n---\n\n([^]*)/);
	await writeFile(path.join(year, "entry.html"), `<meta charset="utf-8">${micromark(text!)}`);
	await page.goto(pathToFileURL(path.join(year, "entry.html")).href);
	expect(await page.locator("img").evaluateAll((all) => all.map((image) => (image as HTMLImageElement).naturalWidth))).toEqual(names.map(() => 1));
});

test("a folder that does not exist is explained, and the next try works", async ({ openTab, folder }) => {
	const page = await openTab();
	await createJournal(page);
	await openExport(page);
	await exportTo(page, path.join(folder, "missing"));
	await expectError(page, m.export_folder(), m.error_export_folder_missing());
	await checkScreen(page);
	await exportTo(page, folder);
	await expectScreen(page, m.export_done_title());
});

test("the Stop button and leaving the screen both stop an export", async ({ openTab, folder }) => {
	const page = await openTab();
	await createJournal(page);
	await openExport(page);
	await page.route("**/api/export", () => {}); // never answered
	for (const stop of [m.export_stop(), m.back()]) {
		const stopped = page.waitForEvent("requestfailed", (request) => request.url().endsWith("/api/export"));
		await exportTo(page, folder);
		await expect(page.getByText(m.export_working()).last()).toBeVisible();
		if (stop === m.export_stop()) await checkScreen(page);
		await click(page, stop);
		await stopped;
	}
	await expectScreen(page, m.settings());
	await click(page, m.export_title());
	await expect(page.getByText(m.export_stopped())).toHaveCount(0);
	await exportTo(page, folder);
	await click(page, m.export_stop());
	await expect(page.getByRole("status").filter({ hasText: m.export_stopped() })).toBeVisible();
	await expect(page.getByRole("button", { name: m.export_stop() })).toHaveCount(0);
	await expect(alert(page)).toHaveCount(1); // only the warnings
	await checkScreen(page);
});

test("the writer is told that damaged items and attachments are left out", async ({ app, openTab, folder }) => {
	const page = await openTab();
	await createJournal(page);
	await addEntry(page, "", { addAttachments: [await addAttachment(page, "lake.txt", "a lake")] });
	const [file] = await app.files("journal/attachments");
	await app.remove(`journal/attachments/${file}`);
	await page.route("**/api/state", async (route) => {
		const response = await answerOf(route);
		await route.fulfill({ response, json: { ...(await response.json()), damage: { items: 1 } } });
	});
	await page.reload();
	await openExport(page);
	await expect(page.getByText(m.export_damage())).toBeVisible();
	await checkScreen(page);
	await exportTo(page, folder);
	await expect(page.getByText(m.export_attachments_missing())).toBeVisible();
	await checkScreen(page);
});
