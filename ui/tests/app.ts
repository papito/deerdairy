import { spawn, type ChildProcess } from "node:child_process";
import { once } from "node:events";
import { mkdir, mkdtemp, readFile, rm, writeFile } from "node:fs/promises";
import { tmpdir } from "node:os";
import path from "node:path";
import { createInterface } from "node:readline";
import { test as base, expect, type Page } from "@playwright/test";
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
class App {
	readonly #folder: string;
	readonly #process: ChildProcess;
	readonly #addresses: AsyncIterator<string>;
	lastAddress = "";

	constructor(folder: string) {
		this.#folder = folder;
		this.#process = this.#run("inherit");
		this.#addresses = createInterface(this.#process.stdout!)[Symbol.asyncIterator]();
	}

	/** Returns the address of the next tab. The first call returns the one from the start. */
	async nextAddress(): Promise<string> {
		this.lastAddress = (await this.#addresses.next()).value;
		return this.lastAddress;
	}

	/** Starts the app a second time, which makes the running copy open another tab. */
	async startAgain() {
		await once(this.#run("ignore"), "exit");
	}

	async crash() {
		if (this.#process.exitCode === null && this.#process.signalCode === null) {
			this.#process.kill("SIGKILL");
			await once(this.#process, "exit");
		}
	}

	log() {
		return readFile(path.join(this.#folder, "logs", "000001.log"), "utf8");
	}

	#run(stderr: "inherit" | "ignore") {
		return spawn(program, ["--no-browser", "--log-level", "debug", "--data-dir", this.#folder], { stdio: ["ignore", "pipe", stderr] });
	}
}

type Fixtures = {
	settings: Settings;
	/** Files to put in the data folder before the app starts, by path. */
	files: Record<string, string>;
	app: App;
	/** Opens a tab as the app would, with a new session. */
	openTab: () => Promise<Page>;
	/** What the browser complained about. The test fails if this is not empty at the end. */
	complaints: string[];
};

export const test = base.extend<Fixtures>({
	settings: [{}, { option: true }],
	files: [{}, { option: true }],

	app: async ({ settings, files }, use) => {
		overwriteGetLocale(() => settings.language ?? "en");
		const folder = await mkdtemp(path.join(tmpdir(), "deerdairy-"));
		for (const [name, content] of Object.entries({ "settings.json": JSON.stringify(settings), ...files })) {
			await mkdir(path.dirname(path.join(folder, name)), { recursive: true });
			await writeFile(path.join(folder, name), content);
		}
		const app = new App(folder);
		await use(app);
		await app.crash();
		await rm(folder, { recursive: true, maxRetries: 10 });
	},

	complaints: async ({ context }, use) => {
		const complaints: string[] = [];
		context.on("weberror", (error) => complaints.push(String(error.error())));
		context.on("console", (message) => {
			// Browsers also log every error response and every lost connection.
			const expected = /^http:[/][/][^/]+[/]api[/]/.test(message.location().url);
			if (message.type() === "error" && !expected) complaints.push(message.text());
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
			await page.goto(await app.nextAddress());
			return page;
		});
	},
});

export async function createJournal(page: Page) {
	await page.getByLabel(m.passphrase()).fill(passphrase);
	await page.getByRole("button", { name: m.setup_create() }).click();
	await expectOpen(page);
}

export async function unlock(page: Page, text = passphrase) {
	await page.getByLabel(m.passphrase()).fill(text);
	await page.getByRole("button", { name: m.locked_unlock() }).click();
}

export const expectOpen = (page: Page) => expectScreen(page, m.open_title());
export const expectLocked = (page: Page) => expectScreen(page, m.locked_title());
export const expectGone = (page: Page) => expectScreen(page, m.gone_title());

export async function expectScreen(page: Page, title: string) {
	await expect(page.getByRole("heading", { level: 1 })).toHaveText(title);
}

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
	for (const element of document.querySelectorAll<HTMLElement>("a, button, input, select, summary, textarea, [role=button], [tabindex='0']")) {
		const { width, height } = element.getBoundingClientRect();
		if (width === 0 && height === 0) continue; // not shown
		if (width < 24 || height < 24) problems.push(`${width} by ${height} px is too small to click: ${element.outerHTML}`);
		if (element.matches("button") && element.scrollWidth > element.clientWidth) problems.push(`cut off: ${element.outerHTML}`);
	}
	if (document.documentElement.lang === "en-XA") {
		// In the test language, all texts from the message file are in brackets.
		const texts = [document.body.textContent];
		for (const name of ["alt", "aria-label", "placeholder", "title"]) {
			for (const element of document.querySelectorAll(`body [${name}]`)) texts.push(element.getAttribute(name)!);
		}
		for (const text of texts) {
			const rest = text.replace(/\[[^[\]]*\]/g, "").trim();
			if (rest) problems.push(`not in the message file: ${rest}`);
		}
	}
	return problems;
}

export { expect };
