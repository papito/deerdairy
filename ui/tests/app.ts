import { spawn, type ChildProcess } from "node:child_process";
import { once } from "node:events";
import { mkdir, mkdtemp, readdir, readFile, rm, writeFile } from "node:fs/promises";
import { tmpdir } from "node:os";
import path from "node:path";
import { createInterface } from "node:readline";
import { type APIResponse, test as base, expect, type Locator, type Page, type Route } from "@playwright/test";
import axe from "axe-core";
import { m } from "../src/paraglide/messages.js";
import { overwriteGetLocale, type Locale } from "../src/paraglide/runtime.js";

const build = path.resolve(".build");
export const program = path.join(build, process.platform === "win32" ? "deerdairy.exe" : "deerdairy");
export const controlsFolder = path.join(build, "controls");

export const passphrase = "seven quiet deer cross the road";

type Settings = { language?: Locale; theme?: "light" | "dark" };

/** Together, these cover both themes, and texts that are longer than English. */
export const looks = [
	{ language: "en", theme: "light" },
	{ language: "en-XA", theme: "dark" },
] as const;

/** App is the real program with an empty data folder of its own. */
export class App {
	readonly #folder: string;
	#process!: ChildProcess;
	#addresses!: AsyncIterator<string>;
	lastAddress = "";

	constructor(folder: string) {
		this.#folder = folder;
		this.start();
	}

	/** Starts the app, for the first time or after it has ended. */
	start() {
		this.#process = this.#run("inherit");
		this.#addresses = createInterface(this.#process.stdout!)[Symbol.asyncIterator]();
	}

	/** Returns the address of the next tab. The first call returns the one from the start. */
	async nextAddress(): Promise<string> {
		this.lastAddress = (await this.#addresses.next()).value;
		return this.lastAddress;
	}

	/** Waits until the app has ended. */
	async ended() {
		if (this.#process.exitCode === null && this.#process.signalCode === null) await once(this.#process, "exit");
	}

	/** Starts the app a second time, which makes the running copy open another tab. */
	async startAgain() {
		await once(this.#run("ignore"), "exit");
	}

	async crash() {
		this.#process.kill("SIGKILL");
		await this.ended();
	}

	log() {
		return readFile(path.join(this.#folder, "logs", "000001.log"), "utf8");
	}

	/** Replaces a file in the data folder. */
	write(name: string, content: Buffer) {
		return writeFile(path.join(this.#folder, name), content);
	}

	remove(name: string) {
		return rm(path.join(this.#folder, name));
	}

	/** The names of the files and folders directly in the data folder, or in a folder there. */
	files(folder = "") {
		return readdir(path.join(this.#folder, folder));
	}

	#run(stderr: "inherit" | "ignore") {
		return spawn(program, ["--no-browser", "--log-level", "debug", "--data-dir", this.#folder], { stdio: ["ignore", "pipe", stderr] });
	}
}

type Fixtures = {
	settings: Settings;
	/** Files to put in the data folder before the app starts, by path. */
	files: Record<string, string | Buffer>;
	app: App;
	/** Opens a tab as the app would, with a new session. */
	openTab: () => Promise<Page>;
	/** What the browser complained about. The test fails if this is not empty at the end. */
	complaints: string[];
};

export const test = base.extend<Fixtures>({
	settings: [{}, { option: true }],
	files: [{}, { option: true }],

	app: async ({ settings, files }, use, testInfo) => {
		overwriteGetLocale(() => settings.language ?? "en");
		const folder = await mkdtemp(path.join(tmpdir(), "deerdairy-"));
		for (const [name, content] of Object.entries({ "settings.json": JSON.stringify(settings), ...files })) {
			await mkdir(path.dirname(path.join(folder, name)), { recursive: true });
			await writeFile(path.join(folder, name), content);
		}
		const app = new App(folder);
		await use(app);
		await app.crash();
		if (testInfo.status !== testInfo.expectedStatus) console.log(`The app's log for "${testInfo.title}":\n${await app.log().catch(String)}`);
		await rm(folder, { recursive: true, maxRetries: 10 });
	},

	complaints: async ({ context }, use) => {
		const complaints: string[] = [];
		context.on("weberror", (error) => complaints.push(String(error.error())));
		context.on("console", (message) => {
			const [text, { url }] = [message.text(), message.location()];
			// Browsers also log every error response and every lost connection. When the page itself is lost, openAddress opens it again.
			const expected = /^http:[/][/][^/]+[/]api[/]/.test(url) || (text.startsWith("Failed to load resource") && /^http:[/][/][^/]+[/](#|$)/.test(url));
			if (message.type() === "error" && !expected) complaints.push(`${text} ${url}`);
		});
		await context.exposeFunction("reportViolation", (violation: string) => complaints.push(violation));
		await context.addInitScript(() => {
			addEventListener("securitypolicyviolation", (event) => {
				(window as any).reportViolation(`${event.violatedDirective} ${event.blockedURI} ${event.sample}`);
			});
		});
		await use(complaints);
		expect(complaints).toEqual([]);
	},

	openTab: async ({ app, context, complaints: _ }, use) => {
		let isFirst = true;
		await use(async () => {
			if (!isFirst) await app.startAgain();
			isFirst = false;
			const page = await context.newPage();
			await openAddress(page, await app.nextAddress());
			// Earlier, a reload would lose the session, because the token in the address works only once.
			await expect(page.getByRole("heading", { level: 1 })).toBeVisible();
			return page;
		});
	},
});

/** Under load, WebKit sometimes stays on the old page although the app has answered. The token is then still unused. */
export async function openAddress(page: Page, address: string) {
	const open = () => page.goto(address, { waitUntil: "commit", timeout: 10_000 });
	await open().catch(open);
}

export const click = (page: Page, name: string) => page.getByRole("button", { name, exact: true }).click();
export const lock = (page: Page) => click(page, m.lock());
/** Locks the journal, and waits until nothing uses its files or its backups anymore. The page shows the locked screen a moment earlier. */
export async function lockAndClose(page: Page) {
	const closed = page.waitForResponse("**/api/lock");
	await lock(page);
	await closed;
	await expectLocked(page);
}
export const field = (page: Page, label: string) => page.getByLabel(label, { exact: true });

export async function choosePassphrase(page: Page, text = passphrase, repeated = text) {
	await field(page, m.passphrase_new()).fill(text);
	await field(page, m.passphrase_repeat()).fill(repeated);
}

export async function createJournal(page: Page) {
	await choosePassphrase(page);
	await click(page, m.continue());
	await click(page, m.key_skip());
	await click(page, m.key_skip_confirm());
	await click(page, m.backups_later());
	await click(page, m.continue());
	await expectOpen(page);
}

/** Returns the recovery key. */
export async function createJournalWithKey(page: Page): Promise<string> {
	await choosePassphrase(page);
	await click(page, m.continue());
	const key = await shownKey(page);
	await click(page, m.continue());
	await typeGroup(page, key);
	await click(page, m.setup_create());
	await click(page, m.backups_later());
	await click(page, m.continue());
	await expectOpen(page);
	return key;
}

export async function shownKey(page: Page): Promise<string> {
	const key = page.locator(".key");
	await expect(key).toHaveText(/^\s*(\w{4}-){6}\w{4}\s*$/);
	return (await key.textContent())!.trim();
}

const groupField = (page: Page) => page.getByRole("textbox").first();

/** Types the group that the screen asks for. */
export async function typeGroup(page: Page, key: string, change = (group: string) => group) {
	const label = await groupField(page).evaluate((input: HTMLInputElement) => input.labels![0]!.textContent);
	const number = key.split("-").findIndex((_, i) => label === m.key_type_group({ number: i + 1 }));
	await groupField(page).fill(change(key.split("-")[number]!));
}

export async function unlock(page: Page, text = passphrase) {
	await field(page, m.passphrase()).fill(text);
	await click(page, m.locked_unlock());
}

export async function unlockWithKey(page: Page, key: string) {
	await field(page, m.key()).fill(key);
	await click(page, m.locked_unlock());
}

/** An error is attached to its field, which then has the focus. */
export async function expectError(page: Page, label: string, error: string) {
	await expect(field(page, label)).toHaveAccessibleDescription(new RegExp(`${error.replace(/[.*+?^${}()|[\]\\]/g, "\\$&")}$`));
	await expect(field(page, label)).toHaveAttribute("aria-invalid", "true");
	await expect(field(page, label)).toBeFocused();
}

/** Moves the focus with the keyboard. */
export async function tabTo(page: Page, target: Locator, key: "Tab" | "Shift+Tab" = "Tab") {
	// On macOS, Safari reaches buttons only with the Option key.
	const isSafari = page.context().browser()!.browserType().name() === "webkit" && process.platform === "darwin";
	for (let count = 0; count < 30; count++) {
		if (await target.evaluate((element) => element === document.activeElement)) return;
		await page.keyboard.press(isSafari ? `Alt+${key}` : key);
	}
	throw new Error("the keyboard does not reach this");
}

/** Asks the server directly, with the secret of an unlocked page. */
export function ask(page: Page, path: string, body: object = {}): Promise<any> {
	return page.evaluate(async ([path, body]) => {
		const response = await fetch(path, {
			method: "POST",
			headers: { Authorization: `Bearer ${sessionStorage.getItem("journal")}`, "Content-Type": "application/json" },
			body: JSON.stringify(body),
		});
		return response.status === 204 ? undefined : response.json();
	}, [path, body] as const);
}

/** The first backup slows down the disk, and until it has finished, there are no older backups. */
export const awaitBackup = (page: Page) =>
	expect.poll(() => page.evaluate(async () => {
		const response = await fetch("/api/backups", { headers: { Authorization: `Bearer ${sessionStorage.getItem("journal")}` } });
		const { last, running } = await response.json();
		return !!last && !running;
	})).toBe(true);

/** Puts a file into the journal without the page. Returns its identifier. */
export async function addAttachment(page: Page, name: string, content: string | Buffer, type = ""): Promise<string> {
	const { id } = await page.evaluate(async ({ name, content, type }) => {
		const response = await fetch("/api/attachments/add", {
			method: "POST",
			headers: { Authorization: `Bearer ${sessionStorage.getItem("journal")}`, "X-File-Name": encodeURIComponent(name), "Content-Type": type },
			body: Uint8Array.from(content),
		});
		return response.json();
	}, { name, content: [...Buffer.from(content)], type });
	return id;
}

/** Like addAttachment, and also returns the path of the file in the data folder. */
export async function addStored(app: App, page: Page, name: string, content: string | Buffer) {
	const folder = "journal/attachments";
	const before = await app.files(folder);
	const id = await addAttachment(page, name, content);
	return { id, path: `${folder}/${(await app.files(folder)).find((file) => !before.includes(file))}` };
}

/** Only Safari shows this kind of image, and it cannot show this one either. */
export const heic = Buffer.from("0000001c667479706865696300000000", "hex");

/** Puts a file into the journal without the page. Returns its address. */
export async function addFile(page: Page, name: string, content: string | Buffer, type = ""): Promise<string> {
	const id = await addAttachment(page, name, content, type);
	return (await ask(page, "/api/attachments/addresses", { ids: [id] }))[0];
}

type Tag = { id: string; name: string; color?: string; emoji?: string; entries: number };
export type Tags = { tags: Tag[]; deleted: Tag[] };

export const allTags = (page: Page): Promise<Tags> =>
	page.evaluate(async () => (await fetch("/api/tags", { headers: { Authorization: `Bearer ${sessionStorage.getItem("journal")}` } })).json());

/** Returns the identifier of a tag that is not deleted. */
export const tagNamed = async (page: Page, name: string) => (await allTags(page)).tags.find((tag) => tag.name === name)!.id;

/** Lets the server answer a request that the test holds back. Chromium leaves out a header that the server needs. */
export async function answerOf(route: Route): Promise<APIResponse> {
	const response = await route.fetch({ headers: { ...route.request().headers(), "sec-fetch-site": "same-origin" } });
	expect(response.ok()).toBe(true);
	return response;
}

let lastId = 0;
/** Another identifier each time. */
export const newId = () => (++lastId).toString(16).padStart(32, "0");

/** The day that the browser and the server have during a test. */
export const today = () => new Date().toISOString().slice(0, 10);

/** Puts an entry into the journal without the page. Returns its identifier. */
export async function addEntry(page: Page, text: string, more: object = {}): Promise<string> {
	const entry = newId();
	await ask(page, "/api/entries/save", { entry, session: newId(), number: 1, date: today(), text, ...more });
	return entry;
}

export const editor = (page: Page) => page.getByRole("textbox", { name: m.editor_label() });

/** The attachments of the open entry. */
export const attached = (page: Page) => page.getByRole("region", { name: m.attachments() });

export const tagField = (page: Page) => page.getByRole("combobox", { name: m.tag_add() });
/** A message that the page shows by itself. */
export const alert = (page: Page) => page.getByRole("alert").filter({ hasText: /\S/ });
export const expectSaved = (page: Page) => expect(page.getByText(m.entry_saved(), { exact: true })).toBeVisible();

export type Clipboard = { html?: string; text?: string; picture?: boolean; code?: { mode: string } };

/** Pastes or drops as the browser does, but without the real clipboard, which belongs to the person at this computer. */
export const bring = (page: Page, kind: "paste" | "drop", content: Clipboard) =>
	editor(page).evaluate(async (root, { kind, content }) => {
		const data = new DataTransfer();
		if (content.html) data.setData("text/html", content.html);
		if (content.text) data.setData("text/plain", content.text);
		if (content.code) data.setData("vscode-editor-data", JSON.stringify(content.code));
		if (content.picture) data.items.add(new File(["GIF89a"], "a.gif", { type: "image/gif" }));
		const { x, y, height } = root.lastElementChild!.getBoundingClientRect();
		const more = { bubbles: true, cancelable: true };
		const event = kind === "paste" ? new ClipboardEvent("paste", more) : new DragEvent("drop", { dataTransfer: data, clientX: x + 1, clientY: y + height / 2, ...more });
		if (kind === "paste") Object.defineProperty(event, "clipboardData", { value: data }); // Firefox ignores it in the constructor
		root.dispatchEvent(event);
		if (!event.defaultPrevented) throw new Error("the browser would handle this by itself");
	}, { kind, content });

/** The entries that the right side shows. */
export const entries = (page: Page) => page.getByRole("main").locator("[data-entry]");

export const sidebar = (page: Page) => page.getByRole("complementary", { name: m.sidebar() });

/** Shows the list of all entries. */
export async function showAll(page: Page) {
	await click(page, m.range());
	await click(page, m.range_all());
}

/** Goes back from an entry to the list. */
export const goBack = (page: Page) => page.getByRole("button", { name: m.back_to({ place: "" }).slice(0, -1) }).click();

/** When Back does not leave a place, the browser returns to it a moment later. Until then, it would mix up another Back. */
export async function staysInHistory(page: Page, action: () => Promise<unknown>) {
	const step = () => page.evaluate(() => history.state);
	const before = await step();
	await action();
	await expect.poll(step).toBe(before);
}

export async function startEntry(page: Page) {
	await page.getByRole("button", { name: m.entry_new() }).first().click();
	await expect(editor(page)).toBeFocused();
}

/** Opens the entry with this first line from a day or a list. */
export async function openEntry(page: Page, firstLine: string) {
	await entries(page).getByRole("button", { name: firstLine }).first().click();
	await expect(editor(page)).toBeVisible();
}

/** The texts of all entries, as they are stored. */
export async function storedTexts(page: Page): Promise<string[]> {
	const { entries } = await ask(page, "/api/entries/list");
	const texts = await Promise.all(entries.map(async ({ id }: { id: string }) => (await ask(page, "/api/entries/read", { id })).text));
	return texts.sort();
}

/** The journal is open, and no entry is. */
export async function expectOpen(page: Page) {
	await expect(sidebar(page)).toBeVisible();
	await expect(editor(page)).toHaveCount(0);
}
export const expectLocked = (page: Page) => expectScreen(page, m.locked_title());
export const expectGone = (page: Page) => expectScreen(page, m.gone_title());

export async function expectScreen(page: Page, title: string) {
	// Playwright ignores that a heading in the text of an entry is on a lower level.
	await expect(page.getByRole("heading", { level: 1 }).first()).toHaveText(title);
}

/** Browsers under test treat every tab as visible, so this only tells the page that it is hidden. */
export async function setVisibility(page: Page, state: DocumentVisibilityState) {
	await page.evaluate((state) => {
		Object.defineProperty(document, "visibilityState", { value: state, configurable: true });
		document.dispatchEvent(new Event("visibilitychange"));
	}, state);
}

export const isCovered = (page: Page) =>
	page.getByRole("main").evaluate((main) => {
		for (let element: Element | null = main; element; element = element.parentElement) if (getComputedStyle(element).opacity === "0") return true;
		return false;
	});

/** Collects the bodies of all requests to a path. */
export function recordRequests(page: Page, path: string) {
	const bodies: (string | null)[] = [];
	page.on("request", (request) => {
		if (new URL(request.url()).pathname === path) bodies.push(request.postData());
	});
	return bodies;
}

/** Lets the test break the connections of a page, as the browser does when the computer changes its network. */
export async function makeBreakable(page: Page) {
	await page.addInitScript(() => {
		const original = window.fetch;
		const running = new Set<AbortController>();
		let failing = 0;
		window.fetch = async (path, options) => {
			if (failing > 0) {
				failing--;
				throw new TypeError("broken by the test");
			}
			const controller = new AbortController();
			running.add(controller);
			options?.signal?.addEventListener("abort", () => controller.abort());
			return original(path, { ...options, signal: controller.signal });
		};
		Object.assign(window, {
			breakConnections(more: number) {
				failing = more;
				for (const controller of running) controller.abort();
				running.clear();
			},
		});
	});
	await page.reload();
}

export const breakConnections = (page: Page, more: number) => page.evaluate((more) => (window as any).breakConnections(more), more);

/** Checks the rules that every screen must meet. Call it for each new screen, and for each state that looks different. */
export async function checkScreen(page: Page) {
	const size = page.viewportSize()!;
	for (const width of [size.width, 320]) {
		await page.setViewportSize({ width, height: size.height });
		expect(await page.evaluate(findProblems), `at a width of ${width} px`).toEqual([]);
	}
	await page.setViewportSize(size);

	await page.evaluate(axe.source);
	const { violations } = await page.evaluate(() => (window as any).axe.run() as Promise<axe.AxeResults>);
	expect(violations.map(({ id, nodes }) => [id, ...nodes.map((node) => `${node.html} ${node.failureSummary}`)])).toEqual([]);
}

function findProblems(): string[] {
	const problems: string[] = [];
	if (document.documentElement.scrollWidth > innerWidth) problems.push("the page scrolls sideways");
	if (document.getAnimations().length > 0) problems.push("something moves although the system asks for less motion");
	// Links in a text are as small as the text.
	for (const element of document.querySelectorAll<HTMLElement>("a:not(.text a), button, input, select, summary, textarea, [role=button], [tabindex='0']")) {
		const { width, height } = element.getBoundingClientRect();
		if (width === 0 && height === 0) continue; // not shown
		if (width < 24 || height < 24) problems.push(`${width} by ${height} px is too small to click: ${element.outerHTML}`);
		if (element.matches("button") && element.scrollWidth > element.clientWidth) problems.push(`cut off: ${element.outerHTML}`);
	}
	if (document.documentElement.lang === "en-XA") {
		// In the test language, all texts from the message file are in brackets.
		const body = document.body.cloneNode(true) as HTMLElement;
		for (const element of body.querySelectorAll("[translate=no]")) element.remove();
		const texts = [body.textContent];
		for (const name of ["alt", "aria-label", "placeholder", "title"]) {
			for (const element of document.querySelectorAll(`body [${name}]:not([translate=no], [translate=no] *)`)) texts.push(element.getAttribute(name)!);
		}
		for (const text of texts) {
			let rest = text;
			while (/\[[^[\]]*\]/.test(rest)) rest = rest.replace(/\[[^[\]]*\]/g, ""); // a text can have another one in it
			if (rest.trim()) problems.push(`not in the message file: ${rest.trim()}`);
		}
	}
	return problems;
}

/** Requests to an address reach the server only when the test lets them. */
export async function hold(page: Page, url: string | RegExp, options?: { times: number }) {
	const [started, released] = [Promise.withResolvers<void>(), Promise.withResolvers<void>()];
	await page.route(url, async (route) => {
		started.resolve();
		await released.promise;
		await route.continue().catch(() => {}); // the page may have stopped it
	}, options);
	return { started: started.promise, release: released.resolve };
}

export const holdNextSave = (page: Page) => hold(page, "**/api/entries/save", { times: 1 });

export { expect };
