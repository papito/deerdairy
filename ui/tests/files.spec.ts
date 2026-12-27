import { readFile } from "node:fs/promises";
import type { Page } from "@playwright/test";
import { addFile, createJournal, expect, expectLocked, expectOpen, isCovered, lock, test } from "./app.ts";

/** Opens a file as a link in the page does. With the download attribute, WebKit would leave out Sec-Fetch-Site. */
const follow = (page: Page, address: string, target = "") =>
	page.evaluate(([address, target]) => {
		const link = document.createElement("a");
		[link.href, link.target] = [address, target];
		link.click();
	}, [address, target] as const);

const addImage = (page: Page, address: string) =>
	page.evaluate(async (address) => {
		const image = new Image();
		image.src = address;
		document.body.append(image);
		await image.decode().catch(() => {});
		return image.naturalWidth;
	}, address);

/** The policy of the page allows scripts from its own address, so it does not stop these. */
const script = "/script-has-run";
for (const [name, type, content] of [
	["a.html", "text/html", `<!DOCTYPE html><title>a</title><script src="${script}"></script>`],
	["a.svg", "image/svg+xml", `<svg xmlns="http://www.w3.org/2000/svg" width="9" height="9"><script href="${script}"/></svg>`],
] as const) {
	test(`${name} cannot run its script`, async ({ openTab, context, complaints }) => {
		const page = await openTab();
		await createJournal(page);
		const address = await addFile(page, name, content, type);
		let runs = 0;
		await context.route(`**${script}`, (route) => (runs++, route.abort()));

		for (const path of [address, `${address}/save`]) {
			const answered = context.waitForEvent("response", (response) => response.url().endsWith(path));
			await follow(page, path, "_blank");
			expect((await answered).status()).toBe(200);
			expect(await addImage(page, path)).toBe(0);
			for (const tag of ["iframe", "object", "embed"]) {
				await page.evaluate(([tag, path]) => {
					const element = document.createElement(tag);
					element.setAttribute(tag === "object" ? "data" : "src", path);
					document.body.append(element);
				}, [tag, path] as const);
			}
		}
		await page.waitForTimeout(500);
		expect(runs).toBe(0);
		complaints.length = 0; // the page's own policy also stops the frames

		// The same file runs its script if it comes without the protection.
		await context.route(`**${address}`, (route) => route.fulfill({ contentType: type, body: content }));
		await follow(page, address, "_blank");
		await expect.poll(() => runs).toBe(1);
		complaints.length = 0;
	});
}

test("a saved file keeps its name and content", async ({ openTab }) => {
	const page = await openTab();
	await createJournal(page);
	for (const [name, content, saved = name] of [
		["湖 🏔 ;='é'.txt", "lake\r\n\0"],
		["a.html", "<script></script>"],
		["no extension", "<!DOCTYPE html>"],
		["a/\"b\"\r\n\u202Egpj.png", "\x89PNG", "a__b____gpj.png"],
	] as const) {
		const downloading = page.waitForEvent("download");
		await follow(page, `${await addFile(page, name, content, "text/html")}/save`);
		const download = await downloading;
		expect(await download.failure()).toBeNull();
		// WebKit replaces spaces on Linux and splits accents on macOS.
		expect(download.suggestedFilename().normalize().replaceAll("_", " ")).toBe(saved.replaceAll("_", " "));
		expect(await readFile(await download.path(), "utf8")).toBe(content);
	}
	await expectOpen(page);
	await expect.poll(() => isCovered(page)).toBe(false);
});

test("an image is shown until the journal is locked", async ({ openTab, complaints }) => {
	const page = await openTab();
	await createJournal(page);
	const address = await addFile(page, "a", Buffer.from("R0lGODlhAQABAIAAAAAAAP///yH5BAEAAAAALAAAAAABAAEAAAIBRAA7", "base64"));
	expect(await addImage(page, address)).toBe(1);
	await lock(page);
	await expectLocked(page);
	expect(await page.evaluate(async (address) => (await fetch(address)).status, address)).toBe(401);
	complaints.length = 0; // browsers report the refused request
});
