import type { Page, Route } from "@playwright/test";
import type { Attachment } from "../src/server.svelte.ts";
import { m } from "../src/paraglide/messages.js";
import {
	addAttachment, addEntry, type App, ask, createJournal, entries, expect, expectOpen, goBack, heic, isCovered, lock, openEntry, recordRequests, test, unlock,
} from "./app.ts";

/** Loads the page again, which forgets what it knows about files. */
async function reload(page: Page) {
	await page.reload();
	await expectOpen(page);
	await expect.poll(() => isCovered(page)).toBe(false);
}

const images = (page: Page) => entries(page).locator("img");

/** Waits until an image of the day is shown. Says how large it is, and returns the color of the middle of each quarter. */
const look = (page: Page, index = 0) =>
	images(page).nth(index).evaluate(async (image: HTMLImageElement) => {
		while (!image.complete || !image.naturalWidth) await new Promise(requestAnimationFrame);
		const { naturalWidth: width, naturalHeight: height } = image;
		const canvas = new OffscreenCanvas(width, height).getContext("2d")!;
		canvas.drawImage(image, 0, 0);
		const colorAt = (x: number, y: number) => {
			const [red, green, blue, alpha] = canvas.getImageData(x * width, y * height, 1, 1).data as unknown as [number, number, number, number];
			return alpha < 128 ? "clear" : red > 200 && blue < 50 ? "red" : blue > 200 && red < 50 ? "blue" : red > 70 && red < 180 && Math.abs(red - green) < 20 ? "gray" : "other";
		};
		return { size: `${width} × ${height}`, colors: [colorAt(0.25, 0.25), colorAt(0.75, 0.25), colorAt(0.25, 0.75), colorAt(0.75, 0.75)].join(" ") };
	});

/** The left half is red. At the right, the top is blue, and the bottom has black and white lines or is transparent. */
async function draw(page: Page, width: number, height: number, type: "image/png" | "image/jpeg", isTransparent = false): Promise<Buffer> {
	return Buffer.from(await page.evaluate(async ([width, height, type, isTransparent]) => {
		const canvas = new OffscreenCanvas(width, height).getContext("2d")!;
		canvas.fillStyle = "#f00";
		canvas.fillRect(0, 0, width / 2, height);
		canvas.fillStyle = "#00f";
		canvas.fillRect(width / 2, 0, width / 2, height / 2);
		for (let x = width / 2; x < width && !isTransparent; x++) {
			canvas.fillStyle = x % 2 ? "#fff" : "#000";
			canvas.fillRect(x, height / 2, 1, height / 2);
		}
		return [...new Uint8Array(await (await canvas.canvas.convertToBlob({ type })).arrayBuffer())];
	}, [width, height, type, isTransparent] as const));
}

/** Adds what cameras write into a photo that has to be turned clockwise to be upright. */
function turned(photo: Buffer): Buffer {
	const exif = Buffer.from("ffe100224578696600004d4d002a00000008000101120003000000010006000000000000", "hex");
	return Buffer.concat([photo.subarray(0, 2), exif, photo.subarray(2)]);
}

/** Puts an image into the journal, in an entry of its own. */
async function addImage(page: Page, content: string | Buffer): Promise<string> {
	return addEntry(page, "", { addAttachments: [await addAttachment(page, "a", content)] });
}

const imageOf = async (page: Page, entry: string): Promise<Attachment> => (await ask(page, "/api/entries/read", { id: entry })).attachments[0];

const folder = "journal/attachments";

/** Waits for the one file that something has added, and deletes it. */
async function removeNewFile(app: App, add: () => Promise<unknown>) {
	const before = await app.files(folder);
	await add();
	const added = async () => (await app.files(folder)).filter((name) => !before.includes(name) && !name.endsWith(".tmp"));
	await expect.poll(added).toHaveLength(1);
	await app.remove(`${folder}/${(await added())[0]}`);
}

test("a thumbnail is made again after its file was deleted", async ({ app, openTab, complaints }) => {
	const page = await openTab();
	await createJournal(page);
	const entry = await addImage(page, await draw(page, 1000, 500, "image/png"));
	const expected = { size: "480 × 240", colors: "red blue red gray" };
	const hasThumbnail = async () => (await imageOf(page, entry)).thumbnail;
	expect(await hasThumbnail()).toBeUndefined();
	await removeNewFile(app, async () => {
		await reload(page);
		expect(await look(page)).toEqual(expected);
		await expect.poll(hasThumbnail).toBe(true);
	});

	const asked = recordRequests(page, `/api/attachments/${(await imageOf(page, entry)).id}/thumbnail`);
	await removeNewFile(app, async () => {
		await reload(page);
		await expect.poll(() => asked.length).toBe(1);
		expect(await look(page)).toEqual(expected);
	});

	await lock(page);
	await unlock(page);
	await expectOpen(page);
	expect(await look(page)).toEqual(expected);
	await expect.poll(hasThumbnail).toBe(true);
	await addEntry(page, "The journal is open for writing.");
	expect((await ask(page, "/api/entries/list")).total).toBe(2);
	complaints.length = 0; // browsers report the missing file
});

test("a thumbnail looks like its original, whose view explains when it is missing", async ({ openTab, complaints }) => {
	const page = await openTab();
	await createJournal(page);
	const originals = [
		{ content: await draw(page, 2000, 1000, "image/jpeg"), size: "480 × 240", colors: "red blue red gray" },
		{ content: turned(await draw(page, 2000, 1000, "image/jpeg")), size: "240 × 480", colors: "red red gray blue" },
		{ content: await draw(page, 1000, 500, "image/png", true), size: "480 × 240", colors: "red blue red clear" },
		{ content: await draw(page, 40, 20, "image/png", true), size: "40 × 20", colors: "red blue red clear" },
	];
	for (const { content } of originals) await addImage(page, content);
	await reload(page);
	for (const [i, { size, colors }] of originals.entries()) {
		expect(await look(page, i)).toEqual({ size, colors });
		expect(await images(page).nth(i).getAttribute("src")).toMatch(/thumbnail/);
	}

	await reload(page);
	await look(page, 1);
	await page.route(/[/]files[/][\w-]+([?]again)?$/, (route) => route.fulfill({ status: 404 }));
	await images(page).nth(1).click();
	await expect(page.getByRole("dialog").getByText(m.image_unusable())).toBeVisible();
	complaints.length = 0; // browsers report the missing original
});

test("an image that the browser cannot show is tried only once, and shown as a card", async ({ openTab }) => {
	const page = await openTab();
	await createJournal(page);
	const ids = [];
	for (const [name, start] of [["lake.jpg", Buffer.from("ffd8ffe000104a46494600", "hex")], ["phone.heic", heic]] as const) ids.push(await addAttachment(page, name, start));
	const loads: string[] = [];
	page.on("request", (request) => {
		if (request.method() === "GET" && request.url().includes("/files/")) loads.push(request.url());
	});
	await addEntry(page, `Two\n\n![](attachments/${ids[1]}.heic)`, { addAttachments: ids });
	await reload(page);
	const expectCards = async (place = entries(page)) => {
		await expect(place.getByText(m.image_unusable())).toHaveCount(2);
		await expect(place).toContainText("lake.jpg");
		await expect(place).toContainText("phone.heic");
	};
	await expectCards();
	await openEntry(page, "Two");
	await expectCards(page.getByRole("article"));
	await goBack(page);
	await expectCards();
	expect(loads).toHaveLength(2);
});

test("originals are shown if thumbnails cannot be stored, and few thumbnails are made at once", async ({ app, openTab }) => {
	const page = await openTab();
	await createJournal(page);
	const content = await draw(page, 1000, 500, "image/png");
	for (let i = 0; i < 6; i++) await addImage(page, content);
	const held: Route[] = [];
	await page.route("**/api/attachments/*/thumbnail", (route) => void held.push(route));
	const asked = recordRequests(page, "/api/attachments/addresses");
	const expectOriginals = async () => {
		for (let i = 0; i < 6; i++) expect(await look(page, i)).toMatchObject({ size: "1000 × 500" });
		const addresses = await images(page).evaluateAll((all) => all.map((image) => image.getAttribute("src")!));
		expect(new Set(addresses).size).toBe(6);
		for (const address of addresses) expect(address).toMatch(/^[/]files[/][\w-]+$/);
	};
	await reload(page);
	for (let i = 0; i < 3; i++) {
		await expect.poll(() => held.length).toBe(2);
		await page.waitForTimeout(200); // for a third one, which must not come
		expect(held).toHaveLength(2);
		for (const route of held.splice(0)) await route.fulfill({ status: 507, json: { error: "disk_full" } });
	}
	await expectOriginals();
	expect(asked).toHaveLength(1);

	await removeNewFile(app, () => addAttachment(page, "a.txt", "a"));
	await lock(page);
	await unlock(page);
	await expectOpen(page);
	await expectOriginals();
	expect(held).toHaveLength(0); // the journal is damaged, so the page does not even try
});
