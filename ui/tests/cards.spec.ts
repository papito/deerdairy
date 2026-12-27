import { randomBytes } from "node:crypto";
import { readFile } from "node:fs/promises";
import type { Locator, Page } from "@playwright/test";
import { m } from "../src/paraglide/messages.js";
import {
	addAttachment, addEntry, addStored, alert, ask, attached, checkScreen, click, createJournal, editor, entries, expect, expectLocked, expectOpen, expectSaved, heic, hold, isCovered, lock, lockAndClose, looks, openEntry,
	recordRequests, startEntry, storedTexts, tabTo, test, unlock,
} from "./app.ts";

const photo = Buffer.from("R0lGODlhAQABAIAAAAAAAP///yH5BAEAAAAALAAAAAABAAEAAAIBRAA7", "base64");

const saveButton = (place: Page | Locator, name: string) => place.getByRole("button", { name: m.file_save({ name }), exact: true });
const dialog = (page: Page) => page.getByRole("dialog");

/** Checks the file that the browser saves when the test does something. */
async function expectDownload(page: Page, start: () => Promise<unknown>, name: string, content: Buffer) {
	const downloading = page.waitForEvent("download");
	await start();
	const download = await downloading;
	expect(await download.failure()).toBeNull();
	// WebKit replaces spaces on Linux and splits accents on macOS.
	expect(download.suggestedFilename().normalize().replaceAll("_", " ")).toBe(name.replaceAll("_", " "));
	expect(content.equals(await readFile(await download.path()))).toBe(true);
}

for (const look of looks) {
	test.describe(`${look.language}, ${look.theme}`, () => {
		test.use({ settings: look });

		test("cards of files are easy to see, read and click in every state", async ({ app, openTab, complaints }) => {
			test.slow();
			const page = await openTab();
			await createJournal(page);
			const image = await addAttachment(page, "phone.heic", heic);
			const report = await addStored(app, page, `${"a_long_name".repeat(12)}.pdf`, "x".repeat(3000));
			const lost = await addStored(app, page, "lost.docx", "lost");
			const ids = [image, report.id, lost.id, await addAttachment(page, "song.mp3", "la", "audio/mpeg"), await addAttachment(page, "data.xyz", "")];
			await addEntry(page, `Files\n\n![](attachments/${image}.heic) and [![A link](attachments/${image}.heic)](https://example.com)`, { addAttachments: ids });
			await page.reload();
			await expect(entries(page).getByText(m.image_unusable())).toHaveCount(2);
			await checkScreen(page);
			await openEntry(page, "Files");
			await expect(editor(page).getByText(m.image_unusable())).toHaveCount(2);
			await app.remove(lost.path);
			await saveButton(attached(page), "lost.docx").click();
			await expect(alert(page)).toHaveText(m.error_attachment_damaged());
			await checkScreen(page);
			await editor(page).getByText(m.image_unusable()).first().click();
			await expect(saveButton(dialog(page), "phone.heic")).toHaveCount(1);
			await checkScreen(page);
			await click(page, m.close());
			await lock(page);
			await unlock(page);
			await expect(entries(page).getByText(m.file_damaged())).toBeVisible();
			await expect(saveButton(page, "song.mp3")).toBeVisible();
			await expect(saveButton(page, "lost.docx")).toHaveCount(0);
			await checkScreen(page);
			complaints.length = 0; // browsers report the lost file
		});
	});
}

test("a file saved from a card is identical to the original, and the entry with unsaved text stays as it is", async ({ openTab }) => {
	test.slow();
	const page = await openTab();
	await createJournal(page);
	const questions: string[] = [];
	page.on("dialog", (question) => (questions.push(question.type()), question.accept()));
	const content = randomBytes(2.5 * 2 ** 20);
	await startEntry(page);
	await attached(page).locator("input").setInputFiles([
		{ name: "湖 🏔 'é' \u202Egpj.exe", mimeType: "image/jpeg", buffer: content },
		{ name: "empty", mimeType: "", buffer: Buffer.alloc(0) },
		{ name: "a.gif", mimeType: "", buffer: photo },
	]);
	await expect(attached(page).locator("img.loaded")).toBeVisible();
	await page.route("**/api/entries/save", (route) => route.fulfill({ status: 507, json: { error: "disk_full" } }));
	await editor(page).focus();
	await page.keyboard.type("Unsaved");
	await expect(alert(page)).toContainText(m.error_disk_full());

	const name = "湖 🏔 'é' _gpj.exe";
	await expect(attached(page).getByRole("listitem").filter({ hasText: name })).toContainText("2.5 MB");
	await expectDownload(page, () => saveButton(page, name).click(), name, content);
	await expectDownload(page, async () => {
		await tabTo(page, saveButton(page, "empty"));
		await page.keyboard.press("Enter");
	}, "empty", Buffer.alloc(0));
	await attached(page).locator("img").click();
	await expectDownload(page, () => saveButton(dialog(page), "a.gif").click(), "a.gif", photo);
	await click(page, m.close());

	await expect.poll(() => isCovered(page)).toBe(false);
	await editor(page).focus();
	await page.keyboard.press("ControlOrMeta+End");
	await page.keyboard.type(" words");
	expect(questions).toEqual([]);
	await page.unroute("**/api/entries/save");
	await expectSaved(page);
	expect(await storedTexts(page)).toEqual(["Unsaved words\n"]);

	await page.route("**/api/entries/save", (route) => route.fulfill({ status: 507, json: { error: "disk_full" } }));
	await page.keyboard.type(" and more");
	await expect(alert(page)).toContainText(m.error_disk_full());
	await page.reload();
	expect(questions).toEqual(["beforeunload"]); // saving a file has not turned it off
});

test("files are saved wherever an entry can be read", async ({ app, openTab }) => {
	test.slow();
	const page = await openTab();
	await createJournal(page);
	const image = await addAttachment(page, "phone.heic", heic);
	const text = await addAttachment(page, "lake.txt", "lake");
	const add = (firstLine: string) => addEntry(page, `${firstLine}\n\n[![](attachments/${image}.heic)](https://example.com)`, { addAttachments: [image, text] });
	const saveBoth = async (place: Page | Locator) => {
		await expectDownload(page, () => saveButton(place, "phone.heic").click(), "phone.heic", heic);
		await expectDownload(page, () => saveButton(place, "lake.txt").click(), "lake.txt", Buffer.from("lake"));
	};
	const id = await add("Kept");
	await ask(page, "/api/entries/delete", { id: await add("Deleted"), offset: 0 });
	const { revision, date } = await ask(page, "/api/entries/read", { id });
	await ask(page, "/api/entries/save", { entry: id, session: "f".repeat(32), number: 1, base: revision, date, addTags: [], newTags: ["Work"] });
	await page.reload();
	await saveBoth(entries(page));
	await openEntry(page, "Kept");
	await saveBoth(page);
	await expect(dialog(page)).toHaveCount(0);
	await page.getByText(m.versions({ number: 1 })).click();
	await page.getByRole("button", { name: m.version_view() }).click();
	await saveBoth(dialog(page));
	await click(page, m.close());

	const lost = await addStored(app, page, "lost.txt", "lost");
	await addEntry(page, "", { addAttachments: [lost.id] });
	await lockAndClose(page);
	await app.remove(lost.path);
	await unlock(page);
	await expect(page.getByText(m.damage_read_only())).toBeVisible();
	await openEntry(page, "Kept");
	await saveBoth(page);
	await click(page, m.deleted_title());
	await openEntry(page, "Deleted");
	await saveBoth(page);
});

test("a file that cannot be saved now is explained on the page, and files that are being added go on", async ({ app, openTab, complaints }) => {
	const page = await openTab();
	await createJournal(page);
	const { id, path } = await addStored(app, page, "lake.txt", "lake");
	await addEntry(page, "Words", { addAttachments: [id] });
	await page.reload();
	await openEntry(page, "Words");
	const uploads = recordRequests(page, "/api/attachments/add");
	const upload = await hold(page, "**/api/attachments/add");
	await attached(page).locator("input").setInputFiles({ name: "hill.txt", mimeType: "", buffer: Buffer.from("hill") });
	await upload.started;
	await saveButton(page, "lake.txt").click();
	await expect(alert(page)).toHaveText(m.error_files_not_added());
	upload.release();
	await expect(saveButton(page, "hill.txt")).toBeVisible();
	expect(uploads).toHaveLength(1);
	await expectDownload(page, () => saveButton(page, "lake.txt").click(), "lake.txt", Buffer.from("lake"));
	await expect(alert(page)).toHaveCount(0);

	await app.remove(path);
	await saveButton(page, "lake.txt").click();
	await expect(alert(page)).toHaveText(m.error_attachment_damaged());
	await expect(editor(page)).toHaveText("Words");
	complaints.length = 0; // browsers report the lost file
	await lock(page);
	await expectLocked(page);
});

test("photos that are still loading when a file is saved are shown afterwards", async ({ openTab }) => {
	const page = await openTab();
	await createJournal(page);
	const ids = [await addAttachment(page, "lake.txt", "lake")];
	for (let i = 0; i < 3; i++) ids.push(await addAttachment(page, `${i}.gif`, photo));
	await addEntry(page, "Lake", { addAttachments: ids });
	const photos = await hold(page, /[/]files[/][\w-]+([/]thumbnail)?([?]\w+)?$/);
	await page.reload();
	await expectOpen(page);
	await photos.started;
	await expectDownload(page, () => saveButton(page, "lake.txt").click(), "lake.txt", Buffer.from("lake"));
	photos.release();
	await expect(entries(page).locator("img.loaded")).toHaveCount(3);
});
