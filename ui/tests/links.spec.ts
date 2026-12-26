import { readFile } from "node:fs/promises";
import { type AddressInfo, createServer } from "node:net";
import { m } from "../src/paraglide/messages.js";
import { addEntry, click, createJournal, editor, entries, expect, openEntry, test as base } from "./app.ts";

/** The file where the browser logs everything that it does on the network. */
const logOf = (folder: string) => `${folder}-network.json`;

/**
 * The browser as people use it. Chromium looks up and connects to sites in advance, but not with Playwright's default arguments,
 * in a private window, or in the build that cannot show a window.
 */
const test = base.extend({
	context: async ({ playwright, locale }, use, testInfo) => {
		const folder = testInfo.outputPath("profile");
		const context = await playwright.chromium.launchPersistentContext(folder, {
			channel: "chromium",
			locale,
			args: [`--log-net-log=${logOf(folder)}`],
			ignoreDefaultArgs: ["--disable-background-networking"],
		});
		await context.route("**/favicon.ico", (route) => route.fulfill({ status: 204 })); // the browser with a window asks for it
		await use(context);
		await context.close();
	},
});

test.skip(({ browserName }) => browserName !== "chromium", "only Chromium can log what it does on the network");

test("nothing about a link leaves the computer before the writer opens it", async ({ openTab, context }, testInfo) => {
	let connections = 0;
	const site = createServer((socket) => {
		connections++;
		socket.on("error", () => {}).end("HTTP/1.1 204 No Content\r\n\r\n");
	});
	await new Promise<void>((resolve) => site.listen(0, "127.0.0.1", resolve));
	const { port } = site.address() as AddressInfo;
	const text = `Before [pointed at](http://pointed-at.localhost:${port}/) and [pressed](http://pressed.localhost:${port}/) and [opened](http://opened.localhost:${port}/)`;

	const page = await openTab();
	await createJournal(page);
	await addEntry(page, text);
	await page.reload();
	const wait = () => page.waitForTimeout(700); // Chromium itself waits a moment before it looks up a name
	const [listed, written] = [entries(page).locator(".text a"), editor(page).getByRole("link")];
	await listed.nth(0).hover();
	await wait();
	await openEntry(page, "Before");
	await written.nth(0).hover();
	await wait();
	await written.nth(1).hover();
	await page.mouse.down();
	await wait();
	await page.mouse.up();
	await wait();
	await expect(editor(page)).toBeFocused();
	expect(context.pages()).toHaveLength(2); // Chromium starts with an empty tab
	await click(page, m.format_link());
	const inDialog = page.getByRole("link", { name: m.link_open(), exact: true });
	await expect(inDialog).toHaveAttribute("href", /pressed/);
	await inDialog.hover();
	await wait();
	expect(connections).toBe(0);
	await page.keyboard.press("Escape");

	await written.nth(2).click({ modifiers: ["ControlOrMeta"] });
	await expect.poll(() => connections).toBeGreaterThan(0);
	await context.close();
	site.close();
	const log = await readFile(logOf(testInfo.outputPath("profile")), "utf8");
	expect([...new Set(log.match(/[a-z-]+\.localhost/g))]).toEqual(["opened.localhost"]);
});
