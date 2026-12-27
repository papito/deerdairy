import type { Page, Route } from "@playwright/test";
import type { Attachment } from "../src/server.svelte.ts";
import { addAttachment, addEntry, type App, ask, createJournal, expect, expectOpen, isCovered, journalFiles, lock, recordRequests, test, unlock } from "./app.ts";

/** Loads the page again, which forgets what it knows about files. */
async function useFiles(page: Page) {
	await page.reload();
	await expectOpen(page);
	await expect.poll(() => isCovered(page)).toBe(false);
	await page.route("**/journal-files.js", (route) => route.fulfill({ path: journalFiles, contentType: "text/javascript" }));
	await page.addScriptTag({ url: "/journal-files.js", type: "module" });
	await page.waitForFunction(() => "thumbnailOf" in window);
}

const thumbnailOf = (page: Page, image: Attachment, failed?: string): Promise<string | undefined> =>
	page.evaluate(([image, failed]) => (window as any).thumbnailOf(image, failed), [image, failed] as const);

/** Says how large an image is, and returns the color of the middle of each quarter. Returns nothing if the image cannot be shown. */
const look = (page: Page, address: string) =>
	page.evaluate(async (address) => {
		const image = new Image();
		image.src = address;
		if (!(await image.decode().then(() => true, () => false))) return;
		const { naturalWidth: width, naturalHeight: height } = image;
		const canvas = new OffscreenCanvas(width, height).getContext("2d")!;
		canvas.drawImage(image, 0, 0);
		const colorAt = (x: number, y: number) => {
			const [red, green, blue, alpha] = canvas.getImageData(x * width, y * height, 1, 1).data as unknown as [number, number, number, number];
			return alpha < 128 ? "clear" : red > 200 && blue < 50 ? "red" : blue > 200 && red < 50 ? "blue" : red > 70 && red < 180 && Math.abs(red - green) < 20 ? "gray" : "other";
		};
		return { size: `${width} × ${height}`, colors: [colorAt(0.25, 0.25), colorAt(0.75, 0.25), colorAt(0.25, 0.75), colorAt(0.75, 0.75)].join(" ") };
	}, address);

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

/** Deletes the files that something has added. */
async function removeNewFiles(app: App, add: () => Promise<unknown>) {
	const before = await app.files(folder);
	await add();
	const added = (await app.files(folder)).filter((name) => !before.includes(name));
	expect(added).toHaveLength(1);
	await app.remove(`${folder}/${added[0]}`);
}

test("a thumbnail is made again after its file was deleted", async ({ app, openTab, complaints }) => {
	const page = await openTab();
	await createJournal(page);
	const entry = await addImage(page, await draw(page, 1000, 500, "image/png"));
	const expected = { size: "480 × 240", colors: "red blue red gray" };
	await useFiles(page);
	await removeNewFiles(app, async () => {
		const image = await imageOf(page, entry);
		expect(image).toMatchObject({ image: true });
		expect(image.thumbnail).toBeUndefined();
		expect(await look(page, (await thumbnailOf(page, image))!)).toEqual(expected);
	});

	await useFiles(page);
	const image = await imageOf(page, entry);
	expect(image.thumbnail).toBe(true);
	const failed = (await thumbnailOf(page, image))!;
	expect(await look(page, failed)).toBeUndefined();
	await removeNewFiles(app, async () => expect(await look(page, (await thumbnailOf(page, image, failed))!)).toEqual(expected));

	await lock(page);
	await unlock(page);
	await expectOpen(page);
	await useFiles(page);
	expect((await imageOf(page, entry)).thumbnail).toBeUndefined();
	await addEntry(page, "The journal is open for writing.");
	expect((await ask(page, "/api/entries/list")).total).toBe(2);
	expect(await look(page, (await thumbnailOf(page, await imageOf(page, entry)))!)).toEqual(expected);
	expect((await imageOf(page, entry)).thumbnail).toBe(true);
	complaints.length = 0; // browsers report the missing file
});

test("a thumbnail looks like its original", async ({ openTab }) => {
	const page = await openTab();
	await createJournal(page);
	const images = [
		{ content: await draw(page, 2000, 1000, "image/jpeg"), size: "480 × 240", colors: "red blue red gray" },
		{ content: turned(await draw(page, 2000, 1000, "image/jpeg")), size: "240 × 480", colors: "red red gray blue" },
		{ content: await draw(page, 1000, 500, "image/png", true), size: "480 × 240", colors: "red blue red clear" },
		{ content: await draw(page, 40, 20, "image/png", true), size: "40 × 20", colors: "red blue red clear" },
	];
	const entries = [];
	for (const { content } of images) entries.push(await addImage(page, content));
	await useFiles(page);
	for (const [i, { size, colors }] of images.entries()) {
		const image = await imageOf(page, entries[i]!);
		const address = (await thumbnailOf(page, image))!;
		expect(address).toMatch(/thumbnail/);
		expect(await look(page, address)).toEqual({ size, colors });
	}
});

test("an image that the browser cannot show is tried only once", async ({ openTab }) => {
	const page = await openTab();
	await createJournal(page);
	const broken = await addImage(page, Buffer.from("ffd8ffe000104a46494600", "hex"));
	expect((await imageOf(page, broken)).image).toBe(true);
	await useFiles(page);
	const loads: string[] = [];
	page.on("request", (request) => {
		if (request.method() === "GET" && request.url().includes("/files/")) loads.push(request.url());
	});
	for (let i = 0; i < 3; i++) expect(await thumbnailOf(page, await imageOf(page, broken))).toBeUndefined();
	expect(loads).toHaveLength(1);
	await expectOpen(page);
});

test("originals are shown if thumbnails cannot be stored, and few thumbnails are made at once", async ({ app, openTab }) => {
	const page = await openTab();
	await createJournal(page);
	const content = await draw(page, 1000, 500, "image/png");
	const entries: string[] = [];
	for (let i = 0; i < 6; i++) entries.push(await addImage(page, content));
	await useFiles(page);
	const held: Route[] = [];
	await page.route("**/api/attachments/*/thumbnail", (route) => void held.push(route));
	const asked = recordRequests(page, "/api/attachments/addresses");
	const show = async () => {
		const images = await Promise.all(entries.map((entry) => imageOf(page, entry)));
		return page.evaluate((images) => Promise.all(images.map((image) => (window as any).thumbnailOf(image))) as Promise<string[]>, images);
	};
	const showing = show();
	for (let i = 0; i < 3; i++) {
		await expect.poll(() => held.length).toBe(2);
		await page.waitForTimeout(200); // for a third one, which must not come
		expect(held).toHaveLength(2);
		for (const route of held.splice(0)) await route.fulfill({ status: 507, json: { error: "disk_full" } });
	}
	const addresses = await showing;
	expect(new Set(addresses).size).toBe(6);
	for (const address of addresses) expect(address).toMatch(/^[/]files[/][\w-]+$/);
	expect(await look(page, addresses[0]!)).toMatchObject({ size: "1000 × 500" });
	expect(asked).toHaveLength(1);

	await removeNewFiles(app, () => addAttachment(page, "a.txt", "a"));
	await lock(page);
	await unlock(page);
	await expectOpen(page);
	await useFiles(page);
	for (const address of await show()) expect(address).toMatch(/^[/]files[/][\w-]+$/);
	expect(held).toHaveLength(0); // the journal is damaged, so the page does not even try
});
