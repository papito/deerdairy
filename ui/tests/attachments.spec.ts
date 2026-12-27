import { mkdtemp, rm, writeFile } from "node:fs/promises";
import { tmpdir } from "node:os";
import path from "node:path";
import type { Locator, Page } from "@playwright/test";
import { m } from "../src/paraglide/messages.js";
import {
	addEntry, alert, ask, attached, awaitBackup, bring, checkScreen, click, createJournal, editor, entries, expect, expectLocked, expectOpen, expectSaved, goBack, hold, lock, looks, openEntry, showAll, startEntry,
	storedTexts, tabTo, test, unlock,
} from "./app.ts";

const addPath = "**/api/attachments/add";
const rows = (page: Page) => attached(page).getByRole("listitem");
const announced = (page: Page) => attached(page).getByRole("status");
const question = (page: Page) => page.getByRole("dialog", { name: m.leave_files_title() });

type Chosen = { name: string; content?: string };
const choose = (page: Page, ...files: Chosen[]) =>
	attached(page).locator("input").setInputFiles(files.map(({ name, content = "" }) => ({ name, mimeType: "", buffer: Buffer.from(content) })));

/** Drops files, or a folder without a name in the list, as the browser does. Returns whether the page took care of it. */
const drop = (target: Locator, names: string[], isFolder = false) =>
	target.evaluate((element, { names, isFolder }) => {
		const dataTransfer = new DataTransfer();
		for (const name of names) dataTransfer.items.add(new File([name], name));
		if (isFolder) DataTransferItem.prototype.webkitGetAsEntry = () => ({ isDirectory: true, name: names[0] }) as FileSystemEntry;
		return ["dragover", "drop"].every((type) => !element.dispatchEvent(new DragEvent(type, { dataTransfer, bubbles: true, cancelable: true })));
	}, { names, isFolder });

/** The names of the attachments of every entry, as they are stored. */
async function stored(page: Page): Promise<string[][]> {
	const { entries } = await ask(page, "/api/entries/list");
	return entries.map(({ attachments = [] }: { attachments?: Chosen[] }) => attachments.map(({ name }) => name));
}

const holdUploads = (page: Page) => hold(page, addPath);

/** Like holdUploads, for a page that is about to close. If the test holds a request from outside, WebKit drops the last save. */
async function holdUploadsInside(page: Page) {
	await page.evaluate(() => {
		const { send } = XMLHttpRequest.prototype;
		XMLHttpRequest.prototype.send = function (body) {
			Object.assign(window, { release: () => ((XMLHttpRequest.prototype.send = send), this.send(body)) });
		};
	});
	return { started: page.waitForFunction(() => "release" in window), release: () => void page.evaluate(() => (window as any).release()) };
}

async function open(openTab: () => Promise<Page>) {
	const page = await openTab();
	await createJournal(page);
	await startEntry(page);
	return page;
}

for (const look of looks) {
	test.describe(`${look.language}, ${look.theme}`, () => {
		test.use({ settings: look });

		test("attachments are easy to see, read and click in every state", async ({ openTab }) => {
			test.slow();
			const page = await open(openTab);
			await choose(page, { name: "lake.txt", content: "x".repeat(3000) }, { name: `${"a_long_name".repeat(12)}.pdf` });
			await expect(announced(page)).toHaveText(m.files_added({ number: 2 }));
			await page.route(addPath, (route) => route.fulfill({ status: 507, json: { error: "disk_full" } }), { times: 1 });
			await choose(page, { name: `${"another_long_name".repeat(8)}.jpg` });
			await expect(alert(page)).toContainText(m.error_disk_full());
			await holdUploads(page);
			await choose(page, { name: "video.mp4", content: "video" }, { name: "waiting.zip" });
			await expect(attached(page).getByRole("progressbar")).toHaveCount(2);
			await checkScreen(page);
			await goBack(page);
			await expect(question(page)).toBeVisible();
			await checkScreen(page);
			await click(page, m.leave_files_confirm());
			await expectOpen(page);
			await expect(entries(page)).toContainText("lake.txt");
			await checkScreen(page);
			await showAll(page);
			await expect(entries(page).getByRole("button")).toHaveText(m.files({ number: 2 }));
			await checkScreen(page);
		});
	});
}

test("files are added in order by button, drop and paste, and removed, with the keyboard too", async ({ openTab }) => {
	const page = await open(openTab);
	const choosing = page.waitForEvent("filechooser"); // Playwright misses a file chooser that opens a moment after this
	await tabTo(page, attached(page).getByRole("button", { name: m.files_add() }));
	await page.keyboard.press("Enter");
	await (await choosing).setFiles([{ name: "1 湖.txt", mimeType: "", buffer: Buffer.from("lake") }, { name: "2 empty", mimeType: "", buffer: Buffer.alloc(0) }]);
	await expect(rows(page)).toHaveText([/1 湖\.txt/, /2 empty/]);
	await expect(announced(page)).toHaveText(m.files_added({ number: 2 }));
	await expectSaved(page);
	expect(await storedTexts(page)).toEqual([""]);

	expect(await drop(page.getByRole("heading", { level: 1 }).first(), ["3.txt"])).toBe(true);
	expect(await drop(editor(page), ["4.txt"])).toBe(true);
	await expect(rows(page)).toHaveCount(4);
	await editor(page).focus();
	await page.keyboard.type("Words");
	await page.keyboard.press("ControlOrMeta+a");
	await bring(page, "paste", { picture: true });
	await bring(page, "paste", { picture: true, text: "a.gif" }); // a file that was copied in a file manager
	await bring(page, "paste", { picture: true, html: '<a href="https://example.com"><img src="https://tracker.example/1.png"></a>', text: "https://tracker.example/1.png" });
	await expect(editor(page).getByText("a.gif")).toHaveCount(3);
	await expect(editor(page)).toContainText("Words");
	await expect(rows(page)).toHaveCount(4);
	await expect.poll(() => stored(page)).toEqual([["1 湖.txt", "2 empty", "3.txt", "4.txt", "a.gif", "a.gif", "a.gif"]]);
	await bring(page, "paste", { picture: true, html: "<p>From a word processor</p>", text: "From a word processor" });
	await expect(editor(page)).toHaveText("From a word processor");
	await expect(rows(page)).toHaveCount(4);
	expect(await drop(page.getByRole("complementary").first(), ["outside.txt"])).toBe(true);

	const button = attached(page).getByRole("button", { name: m.file_remove({ name: "2 empty" }) });
	await button.focus();
	await page.keyboard.press("Enter");
	await expect(attached(page).getByRole("button", { name: m.files_add() })).toBeFocused();
	await expectSaved(page);
	await expect.poll(() => stored(page)).toEqual([["1 湖.txt", "3.txt", "4.txt"]]);
	await goBack(page);
	await openEntry(page, "From a word processor");
	await expect(rows(page)).toHaveCount(3);
});

const exits: Record<string, { leave: (page: Page, other: Page) => Promise<unknown>; isOver: (page: Page) => Promise<unknown>; asks?: "page" | "browser" }> = {
	"goes back": { leave: (page) => goBack(page), isOver: expectOpen, asks: "page" },
	"goes back in the browser": { leave: (page) => page.evaluate(() => history.back()), isOver: expectOpen, asks: "page" },
	"starts another entry with a shortcut": {
		leave: async (page) => {
			await page.getByRole("heading", { level: 1 }).first().focus();
			await page.keyboard.press("n");
		},
		isOver: async (page) => {
			await expect(rows(page)).toHaveCount(0);
			await expect(editor(page)).toHaveText("");
		},
		asks: "page",
	},
	"locks the journal": { leave: (page) => lock(page), isOver: expectLocked, asks: "page" },
	"loads the page again": { leave: async (page) => void page.reload().catch(() => {}), isOver: expectOpen, asks: "browser" },
	"locks the journal in another tab": { leave: (_page, other) => lock(other), isOver: expectLocked },
};

for (const [name, { leave, isOver, asks }] of Object.entries(exits)) {
	test(`an upload is finished, or the writer learns that it stopped, if the writer ${name}`, async ({ openTab }) => {
		const page = await open(openTab);
		const other = await openTab();
		await unlock(other);
		await expectOpen(other);
		await awaitBackup(other);
		const reopen = async () => {
			if (await other.getByLabel(m.passphrase(), { exact: true }).isVisible()) await unlock(other);
			await expectOpen(other);
		};
		for (const isQuick of [true, false]) {
			await page.keyboard.type(isQuick ? "Quick" : "Slow");
			const upload = await (asks === "browser" ? holdUploadsInside : holdUploads)(page);
			await choose(page, { name: "lake.txt", content: "lake" });
			await upload.started;
			const asked = asks === "browser" ? page.waitForEvent("dialog") : undefined;
			await leave(page, other);
			if (asks === "browser") {
				const dialog = await asked!;
				expect(dialog.type()).toBe("beforeunload");
				await (isQuick ? dialog.dismiss() : dialog.accept());
			} else if (asks) {
				await expect(question(page)).toContainText("lake.txt");
				if (!isQuick) await click(page, m.leave_files_confirm());
			}
			if (isQuick) upload.release();
			if (isQuick && asks === "browser") {
				await expect(announced(page)).toHaveText(m.files_added({ number: 1 }));
				await expect.poll(() => stored(other)).toEqual([["lake.txt"]]);
				await goBack(page);
			}
			await isOver(page);
			await page.unroute(addPath);
			if (!asks) await expect(page.getByText(m.notice_files_unsaved())).toHaveCount(isQuick ? 0 : 1);
			if (name.includes("locks")) await expectLocked(other);
			await reopen();
			await expect.poll(async () => (await stored(other)).toSorted()).toEqual(isQuick ? [["lake.txt"]] : [[], ["lake.txt"]]);
			await expect.poll(() => storedTexts(other)).toEqual(isQuick ? ["Quick\n"] : ["Quick\n", "Slow\n"]);
			if (!isQuick) return;
			if (name.includes("locks")) await unlock(page);
			if (!name.includes("shortcut")) await startEntry(page);
		}
	});
}

test("a file that cannot be added is explained by name, and holds back nothing", async ({ openTab, complaints }) => {
	const page = await open(openTab);
	const folder = await mkdtemp(path.join(tmpdir(), "deerdairy-files-"));
	const [first, second] = [path.join(folder, "first.txt"), path.join(folder, "gone.txt")];
	await Promise.all([first, second].map((file) => writeFile(file, "content")));
	const upload = await holdUploads(page);
	await attached(page).locator("input").setInputFiles([first, second]);
	await upload.started;
	await rm(folder, { recursive: true });
	await page.evaluate(() => {
		const { get } = Object.getOwnPropertyDescriptor(Blob.prototype, "size")!;
		Object.defineProperty(File.prototype, "size", { get(this: File) { return this.name === "large.mov" ? 500 * 2 ** 20 + 1 : get!.call(this); } });
	});
	await choose(page, { name: "large.mov" }, { name: "canceled.txt" });
	await click(page, m.file_cancel({ name: "canceled.txt" }));
	await click(page, m.file_cancel({ name: "first.txt" }));
	await expect(alert(page).filter({ hasText: "gone.txt" })).toContainText(m.error_file_unreadable());
	await expect(alert(page).filter({ hasText: "large.mov" })).toContainText(m.error_attachment_too_large());
	await expect(attached(page).getByRole("button", { name: m.try_again() })).toHaveCount(0);
	complaints.length = 0; // WebKit reports the file that is gone
	await page.unroute(addPath);

	await page.route(addPath, (route) => route.fulfill({ status: 507, json: { error: "disk_full" } }), { times: 1 });
	await choose(page, { name: "lake.txt" }, { name: "next.txt" });
	await expect(alert(page).filter({ hasText: "lake.txt" })).toContainText(m.error_disk_full());
	await expect(announced(page)).toHaveText(m.files_added({ number: 1 })); // until then, the button can move away from the mouse
	await page.route(addPath, (route) => route.abort(), { times: 2 });
	await attached(page).getByRole("button", { name: m.try_again() }).click();
	await expect(attached(page).getByRole("button", { name: m.try_again() })).toHaveCount(0);
	await expectSaved(page);
	await expect.poll(() => stored(page)).toEqual([["next.txt", "lake.txt"]]);
	expect(await drop(page.getByRole("heading", { level: 1 }).first(), ["Photos"], true)).toBe(true);
	await expect(alert(page).filter({ hasText: "Photos" })).toContainText(m.error_is_folder());
	await goBack(page); // the writer has seen all this
	await expectOpen(page);
});

test("a file that is still being added when the tab is out of date is kept with the text", async ({ openTab }) => {
	const page = await openTab();
	await createJournal(page);
	const id = await addEntry(page, "Original");
	await page.reload();
	await openEntry(page, "Original");
	const upload = await holdUploads(page);
	await choose(page, { name: "lake.txt" });
	await upload.started;
	const { revision, date } = await ask(page, "/api/entries/read", { id });
	await ask(page, "/api/entries/save", { entry: id, session: "f".repeat(32), number: 1, base: revision, date, text: "Newer" });
	await editor(page).focus();
	await page.keyboard.press("End");
	await page.keyboard.type(" and mine");
	await expect(alert(page)).toContainText(m.out_of_date_version());
	upload.release();
	await expect(rows(page)).toHaveCount(0);
	await expect.poll(async () => {
		const versions = await ask(page, "/api/past-versions/list", { id });
		return versions.map(({ attachments }: { attachments: Chosen[] }) => attachments.map(({ name }) => name)).toSorted();
	}).toEqual([[], ["lake.txt"]]);
	await click(page, m.out_of_date_load());
	await expect(editor(page)).toHaveText("Newer");
	await expect(entries(page)).toHaveCount(0);
});
