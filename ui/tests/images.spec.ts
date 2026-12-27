import type { Locator, Page } from "@playwright/test";
import { m } from "../src/paraglide/messages.js";
import {
	addAttachment, addEntry, addStored, ask, attached, bring, checkScreen, click, createJournal, editor, entries, expect, expectLocked, expectOpen, expectSaved, field, goBack, heic, hold, lock, lockAndClose, looks, openEntry, showAll, startEntry,
	tabTo, test, unlock,
} from "./app.ts";

/** Draws a photo of one color. */
const draw = async (page: Page, color: string, width = 400, height = 300) =>
	Buffer.from(await page.evaluate(async ([color, width, height]) => {
		const canvas = new OffscreenCanvas(width, height).getContext("2d")!;
		canvas.fillStyle = color;
		canvas.fillRect(0, 0, width, height);
		return [...new Uint8Array(await (await canvas.canvas.convertToBlob({ type: "image/jpeg" })).arrayBuffer())];
	}, [color, width, height] as const));

/** Pastes an image at the cursor, or drops it in the middle of an element. */
const bringImage = (target: Locator, kind: "paste" | "drop", name: string, content: Buffer) =>
	target.evaluate((element, { kind, name, content }) => {
		const data = new DataTransfer();
		data.items.add(new File([Uint8Array.from(content)], name, { type: "image/jpeg" }));
		const { x, y, width, height } = element.getBoundingClientRect();
		const more = { bubbles: true, cancelable: true };
		const event = kind === "paste" ? new ClipboardEvent("paste", more) : new DragEvent("drop", { dataTransfer: data, clientX: x + width / 2, clientY: y + height * 0.7, ...more });
		if (kind === "paste") Object.defineProperty(event, "clipboardData", { value: data }); // Firefox ignores it in the constructor
		element.dispatchEvent(event);
	}, { kind, name, content: [...content] });

const isShown = (image: Locator) => expect.poll(() => image.evaluate((image: HTMLImageElement) => image.complete && image.naturalWidth > 0)).toBe(true);
/** The editor adds images of its own, which are only there for the cursor. */
const nearAreShown = (place: Locator) =>
	expect.poll(() => place.locator("img:not([class^=ProseMirror])").evaluateAll((all) => all.filter((image) => image.getBoundingClientRect().top < innerHeight * 1.9).every((image) => (image as HTMLImageElement).naturalWidth > 0))).toBe(true);
const inText = (page: Page) => editor(page).getByRole("img");
const below = (page: Page) => attached(page).locator("img");
const large = (page: Page) => page.getByRole("dialog");
const largeButton = (page: Page, name: string) => page.getByRole("button", { name: m.image_open({ name }) });

/** The texts of all entries, with the names of their attachments in place of the identifiers. */
async function storedWithNames(page: Page): Promise<string[]> {
	const { entries } = await ask(page, "/api/entries/list");
	const found = await Promise.all(entries.map(async ({ id }: { id: string }) => {
		const { text, attachments = [] } = await ask(page, "/api/entries/read", { id });
		return `${attachments.reduce((text: string, { id, name }: { id: string; name: string }) => text.replaceAll(`attachments/${id}`, name), text)}[${attachments.map(({ name }: { name: string }) => name).toSorted()}]`;
	}));
	return found.toSorted();
}

for (const look of looks) {
	test.describe(`${look.language}, ${look.theme}`, () => {
		test.use({ settings: look });

		test("images are easy to see, read and click on every screen", async ({ openTab }) => {
			test.slow();
			const page = await openTab();
			await createJournal(page);
			const [lake, hill, tall] = [await draw(page, "#26a", 1600, 1200), await draw(page, "#6a2"), await draw(page, "#a26", 300, 900)];
			const ids = [];
			for (const [i, content] of [lake, hill, tall, tall, lake, hill, heic].entries()) ids.push(await addAttachment(page, `${i}.jpg`, content));
			const id = await addEntry(page, `The lake\n\n![At noon](attachments/${ids[0]}.jpg)\n\nand [![A link](attachments/${ids[1]}.jpg)](https://example.com)\n\n![](attachments/${ids[6]}.heic)`, { addAttachments: ids });
			const { revision, date } = await ask(page, "/api/entries/read", { id });
			await page.reload();
			await expect(entries(page).getByText(m.image_unusable())).toBeVisible();
			for (const image of await entries(page).locator("img").all()) await isShown(image);
			await checkScreen(page);
			await showAll(page);
			for (const image of await entries(page).locator("img").all()) await isShown(image);
			await checkScreen(page);
			await openEntry(page, "The lake");
			await isShown(inText(page).first());
			await checkScreen(page);
			for (const name of ["2.jpg", "0.jpg"]) {
				await (name === "0.jpg" ? inText(page).first() : largeButton(page, name)).click();
				await isShown(large(page).locator("img"));
				await checkScreen(page);
				await click(page, m.close());
			}

			await ask(page, "/api/entries/save", { entry: id, session: "f".repeat(32), number: 1, base: revision, date, text: "Nothing", removeAttachments: ids });
			await page.reload();
			await openEntry(page, "Nothing");
			await page.getByText(m.versions({ number: 1 })).click();
			await page.getByRole("button", { name: m.version_view() }).click();
			await isShown(large(page).locator("img").first());
			await checkScreen(page);
		});
	});
}

test("a writer puts images into the text and below it, describes, moves and enlarges them, with the mouse and the keyboard, while others come and go", async ({ openTab }) => {
	test.slow();
	const page = await openTab();
	await createJournal(page);
	await startEntry(page);
	const stored = async (...texts: string[]) => {
		await expectSaved(page);
		await expect.poll(() => storedWithNames(page)).toEqual(texts);
	};
	await page.keyboard.type("Morning");
	await bringImage(editor(page), "paste", "lake.jpg", await draw(page, "#26a"));
	await isShown(inText(page));
	await page.keyboard.type("Evening");
	await stored("Morning\n\n![](lake.jpg.jpg)\n\nEvening\n[lake.jpg]");
	await bringImage(editor(page).getByText("Morning"), "drop", "hill.jpg", await draw(page, "#6a2"));
	await expect(inText(page)).toHaveCount(2);
	await stored("Morning\n\n![](hill.jpg.jpg)\n\n![](lake.jpg.jpg)\n\nEvening\n[hill.jpg,lake.jpg]");

	// The cursor is after the text, and before that is the second image.
	await page.keyboard.press("ControlOrMeta+z");
	await expect(inText(page)).toHaveCount(1);
	await stored("Morning\n\n![](lake.jpg.jpg)\n\nEvening\n[lake.jpg]");
	await page.keyboard.press("ControlOrMeta+Shift+z");
	await stored("Morning\n\n![](hill.jpg.jpg)\n\n![](lake.jpg.jpg)\n\nEvening\n[hill.jpg,lake.jpg]");

	await inText(page).first().click();
	await field(page, m.image_description()).fill("The hill [at] noon");
	await page.keyboard.press("Escape");
	await expect(large(page)).toHaveCount(0);
	await expect(editor(page)).toBeFocused();
	await stored("Morning\n\n![The hill \\[at\\] noon](hill.jpg.jpg)\n\n![](lake.jpg.jpg)\n\nEvening\n[hill.jpg,lake.jpg]");

	await page.keyboard.press("ArrowLeft");
	await page.keyboard.press("Enter");
	await expect(large(page)).toBeVisible();
	await page.keyboard.press("ArrowRight");
	await expect(large(page).getByRole("status")).toContainText(m.image_number({ number: 2, total: 2 }));
	await page.keyboard.press("ArrowLeft");
	await tabTo(page, page.getByRole("button", { name: m.image_move_below() }));
	await page.keyboard.press("Enter");
	await expect(largeButton(page, "hill.jpg")).toBeFocused();
	await stored("Morning\n\n![](lake.jpg.jpg)\n\nEvening\n[hill.jpg,lake.jpg]");
	await page.keyboard.press("Enter");
	await click(page, m.image_move_into_text());
	await expect(editor(page)).toBeFocused();
	await expect(below(page)).toHaveCount(0);
	await page.keyboard.press("ControlOrMeta+z");
	await expect(below(page)).toHaveCount(1);
	await expect(inText(page)).toHaveCount(1);
	await stored("Morning\n\n![](lake.jpg.jpg)\n\nEvening\n[hill.jpg,lake.jpg]");

	await inText(page).dragTo(editor(page).getByText("Evening"), { targetPosition: { x: 200, y: 25 } });
	await stored("Morning\n\nEvening\n\n![](lake.jpg.jpg)\n[hill.jpg,lake.jpg]");
	await inText(page).dragTo(page.getByRole("heading", { level: 1 }).first());
	await expect(inText(page)).toHaveCount(1);
	await expect(below(page)).toHaveCount(1);

	await goBack(page); // the editor remembers a drag for a moment, and would take a dropped file for the dragged image
	await openEntry(page, "Morning");
	const adding = "**/api/attachments/add";
	const photo = await draw(page, "#a26");
	let upload = await hold(page, adding);
	await bringImage(editor(page).getByText("Morning"), "drop", "second.jpg", photo);
	await upload.started;
	await inText(page).click();
	await field(page, m.image_description()).pressSequentially("Lake ");
	upload.release();
	await expect(inText(page)).toHaveCount(2);
	await field(page, m.image_description()).pressSequentially("at noon");
	await click(page, m.close());
	await stored("Morning\n\n![](second.jpg.jpg)\n\nEvening\n\n![Lake at noon](lake.jpg.jpg)\n[hill.jpg,lake.jpg,second.jpg]");

	await page.unroute(adding);
	await attached(page).locator("input").setInputFiles({ name: "2.jpg", mimeType: "", buffer: photo });
	await expect(below(page)).toHaveCount(2);
	upload = await hold(page, adding);
	await bringImage(editor(page).getByText("Morning"), "drop", "third.jpg", photo);
	await upload.started;
	await largeButton(page, "2.jpg").click();
	upload.release();
	await expect(inText(page)).toHaveCount(3);
	await expect(large(page).getByRole("img", { name: "2.jpg" })).toBeVisible();
	await click(page, m.image_move_into_text());
	await expect(below(page)).toHaveCount(1);
	await expect(largeButton(page, "hill.jpg")).toBeVisible();
	await expectSaved(page);

	await goBack(page);
	await largeButton(page, "hill.jpg").click();
	await isShown(large(page).locator("img"));
	const [{ id, attachments }] = (await ask(page, "/api/entries/list")).entries;
	const { revision, date } = await ask(page, "/api/entries/read", { id });
	const removeAttachments = [attachments.find(({ name }: { name: string }) => name === "hill.jpg").id];
	await ask(page, "/api/entries/save", { entry: id, session: "f".repeat(32), number: 1, base: revision, date, removeAttachments });
	await page.evaluate(() => dispatchEvent(new Event("focus")));
	await expect(large(page)).toHaveCount(0);
	await expect(largeButton(page, "hill.jpg")).toHaveCount(0);
});

test("a cut or deleted image leaves its entry, comes back with undo or in another entry, and never keeps the text from being saved", async ({ openTab, complaints }) => {
	const page = await openTab();
	await createJournal(page);
	const image = await addAttachment(page, "lake.jpg", await draw(page, "#26a"));
	await addEntry(page, `One\n\n![A lake](attachments/${image}.jpg)`);
	await addEntry(page, "Two");
	await page.reload();
	await openEntry(page, "One");
	await isShown(inText(page));
	await editor(page).focus();
	await page.keyboard.press("ControlOrMeta+a");
	await page.keyboard.press("ArrowRight");
	await page.keyboard.press("Backspace");
	await expect.poll(() => storedWithNames(page)).toEqual(["One[]", "Two[]"]);
	await page.keyboard.press("ControlOrMeta+z");
	await expect(inText(page)).toHaveCount(1);
	await expect.poll(() => storedWithNames(page)).toEqual(["One\n\n![A lake](lake.jpg.jpg)[lake.jpg]", "Two[]"]);

	const copied = await editor(page).evaluate((root) => {
		const data = new DataTransfer();
		getSelection()!.selectAllChildren(root);
		document.dispatchEvent(new Event("selectionchange"));
		const event = new ClipboardEvent("cut", { bubbles: true, cancelable: true });
		Object.defineProperty(event, "clipboardData", { value: data });
		root.dispatchEvent(event);
		return { html: data.getData("text/html"), text: data.getData("text/plain") };
	});
	expect(copied.html + copied.text).not.toMatch(/files[/]|127\.0\.0\.1/);
	expect(copied.text).toContain(`![A lake](attachments/${image}.jpg)`);
	await goBack(page);
	await openEntry(page, "Two");
	await editor(page).focus();
	await bring(page, "paste", copied);
	await isShown(inText(page));
	await expect.poll(async () => (await storedWithNames(page)).join()).toMatch(/!\[A lake\]\(lake\.jpg\.jpg\).*\[lake\.jpg\]/s);
	await inText(page).click();
	await click(page, m.image_move_below());
	await expect(largeButton(page, "lake.jpg")).toBeFocused();

	const gone = await addAttachment(page, "hill.jpg", await draw(page, "#6a2"));
	await lock(page);
	await unlock(page);
	await openEntry(page, "One");
	await editor(page).focus();
	await page.keyboard.press("ControlOrMeta+a");
	await page.keyboard.press("ArrowRight");
	await bring(page, "paste", { html: `<p><img data-image="attachments/${gone}.jpg" alt="A hill"></p>` });
	await page.keyboard.type("An hour of writing");
	await expectSaved(page);
	await expect(editor(page).getByText(m.file_damaged())).toBeVisible();
	const other = await openTab();
	await unlock(other);
	await expectOpen(other);
	await page.keyboard.type(" and more");
	await lock(other);
	await expectLocked(page);
	await unlock(page);
	await expect(entries(page).getByText(m.file_damaged())).toBeVisible();
	expect((await storedWithNames(page))[0]).toContain("![A hill](.jpg)\n\nAn hour of writing and more"); // the app no longer knows its name
	complaints.length = 0; // browsers report the image that is gone
});

test("a day with 100 photos loads only what is near the window, and nothing jumps", async ({ openTab }) => {
	test.slow();
	const page = await openTab();
	await createJournal(page);
	const photo = await draw(page, "#26a", 3000, 2000);
	const ids: string[] = [];
	for (let i = 0; i < 100; i++) ids.push(await addAttachment(page, `${i}.jpg`, photo));
	const embedded = ids.slice(0, 30).map((id) => `![](attachments/${id}.jpg)`).join("\n\n");
	await addEntry(page, `Start\n\n${embedded}\n\nEnd`, { addAttachments: ids });
	const loads = new Set<string>();
	page.on("request", (request) => {
		const { pathname } = new URL(request.url());
		if (request.method() === "GET" && /^[/]files[/][^/]+$/.test(pathname)) loads.add(pathname);
	});
	const end = entries(page).getByText("End", { exact: true });
	await page.reload();
	await expect(end).toBeVisible();
	const top = async () => (await end.boundingBox())!.y;
	const before = await top();
	const pictures = entries(page).locator("img");
	await expect(pictures).toHaveCount(100);
	for (let i = 0; i < 3; i++) await isShown(pictures.nth(i));
	await nearAreShown(entries(page));
	expect(loads.size).toBeGreaterThan(0);
	expect(loads.size).toBeLessThan(15);
	expect(await top()).toBe(before);

	await end.scrollIntoViewIfNeeded();
	await isShown(pictures.nth(35));
	await page.reload();
	await isShown(pictures.first());
	loads.clear();
	await openEntry(page, "Start");
	await isShown(inText(page).first());
	await nearAreShown(editor(page));
	expect(loads.size).toBeGreaterThan(0);
	expect(loads.size).toBeLessThan(20);
});

test("a journal that is open for reading only, and Recently deleted, show images until the journal is locked", async ({ app, openTab, complaints }) => {
	const page = await openTab();
	await createJournal(page);
	const ids = [await addAttachment(page, "0.jpg", await draw(page, "#26a")), await addAttachment(page, "1.jpg", await draw(page, "#6a2"))];
	const add = (text: string) => addEntry(page, `${text}\n\n![In the text](attachments/${ids[0]}.jpg)`, { addAttachments: ids });
	await add("Kept");
	await ask(page, "/api/entries/delete", { id: await add("Deleted"), offset: 0 });
	const lost = await addStored(app, page, "2.txt", "2");
	await addEntry(page, "", { addAttachments: [lost.id] });
	await lockAndClose(page);
	await app.remove(lost.path);
	await unlock(page);
	await click(page, m.deleted_title());
	await openEntry(page, "Deleted");
	for (const image of [inText(page), below(page)]) await isShown(image);
	await expect(page.getByRole("button", { name: m.file_remove({ name: "1.jpg" }) })).toHaveCount(0);
	await largeButton(page, "In the text").focus();
	await page.keyboard.press("Enter");
	await isShown(large(page).locator("img"));
	await expect(field(page, m.image_description())).toHaveCount(0);

	const address = await large(page).locator("img").evaluate((image: HTMLImageElement) => image.src);
	const other = await openTab();
	await unlock(other);
	await expectOpen(other);
	await lock(other);
	await expectLocked(page);
	await expect(page.locator("img")).toHaveCount(0);
	const canShow = async () => (await page.requestGC(), page.evaluate((address) => new Promise((resolve) => {
		const image = new Image();
		image.onload = () => resolve(true);
		image.onerror = () => resolve(false);
		image.src = address;
	}), address));
	await expect.poll(canShow).toBe(false); // the browser had the image in its memory
	complaints.length = 0; // browsers report the refused address
});
