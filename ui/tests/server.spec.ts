import { createServer, type ServerResponse } from "node:http";
import { text } from "node:stream/consumers";
import type { Page } from "@playwright/test";
import { m } from "../src/paraglide/messages.js";
import {
	choosePassphrase, click, createJournal, expect, expectGone, expectLocked, expectOpen, expectScreen, field, openAddress, passphrase,
	setVisibility, test, unlock,
} from "./app.ts";

function recordRequests(page: Page, path: string) {
	const bodies: (string | null)[] = [];
	page.on("request", (request) => {
		if (new URL(request.url()).pathname === path) bodies.push(request.postData());
	});
	return bodies;
}

const lock = (page: Page) => click(page, m.lock());
const quit = (page: Page) => click(page, m.quit());

const isCovered = (page: Page) =>
	page.getByRole("main").evaluate((main) => getComputedStyle(main.parentElement!).opacity === "0");

test("an open tab stays open after a reload and in a copy, and locking it locks all", async ({ openTab, context }) => {
	const first = await openTab();
	const second = await openTab();
	await expectScreen(second, m.setup_title());
	await createJournal(first);
	await second.reload();
	await expectLocked(second);
	await unlock(second);
	await expectOpen(second);

	await second.reload();
	await expectOpen(second);
	const copied = context.waitForEvent("page");
	await second.evaluate(() => void open("/"));
	const copy = await copied;
	await expectOpen(copy);

	await lock(copy);
	await expectLocked(first);
	await expectLocked(second);
	await expectLocked(copy);
	await unlock(first);
	await expectOpen(first);
	await expectLocked(second);
	await quit(second);
	for (const page of [first, second, copy]) await expectGone(page);
});

test("another tab has created the journal in the meantime", async ({ openTab }) => {
	const first = await openTab();
	const second = await openTab();
	await expectScreen(second, m.setup_title());
	await createJournal(first);
	await choosePassphrase(second, "another passphrase");
	await click(second, m.continue());
	await click(second, m.key_skip());
	await click(second, m.key_skip_confirm());
	await expectLocked(second);
});

test("a new address in a tab without a session starts one", async ({ app, openTab, context }) => {
	await openTab();
	const page = await context.newPage();
	await openAddress(page, app.lastAddress);
	await expectScreen(page, m.no_session_title());
	await app.startAgain();
	await openAddress(page, await app.nextAddress());
	await expectScreen(page, m.setup_title());
	expect(new URL(page.url()).hash).toBe("");
});

test("a hidden tab shows nothing until the server confirms that the journal is open", async ({ openTab }) => {
	const page = await openTab();
	await createJournal(page);
	await expect.poll(() => isCovered(page)).toBe(false);
	await setVisibility(page, "hidden");
	await expect.poll(() => isCovered(page)).toBe(true);

	let answer = () => {};
	await page.route("**/api/events", async (route) => {
		await new Promise<void>((resolve) => (answer = resolve));
		await route.continue();
	});
	const asked = page.waitForRequest("**/api/events");
	await setVisibility(page, "visible");
	await asked;
	expect(await isCovered(page)).toBe(true);
	await expect.poll(async () => (answer(), isCovered(page))).toBe(false);
	await expectOpen(page);
});

for (const [when, notice] of Object.entries({
	"within a minute": (page: Page) => page.clock.fastForward("01:00"),
	"when it is shown": (page: Page) => setVisibility(page, "visible"),
})) {
	test(`a hidden tab notices ${when} that the journal was locked`, async ({ openTab }) => {
		const [hidden, other] = [await openTab(), await openTab()];
		await hidden.clock.install();
		await hidden.reload();
		await createJournal(hidden);
		await other.reload();
		await unlock(other);
		await expectOpen(other);
		const contact = hidden.waitForResponse("**/api/contact");
		await setVisibility(hidden, "hidden");
		expect((await contact).status()).toBe(200);

		await lock(other);
		await expectLocked(other);
		await expectOpen(hidden);
		await notice(hidden);
		await expectLocked(hidden);
	});
}

type Answer = (path: string, response: ServerResponse) => void;

/** Another program that takes the port after the app has ended. It keeps what it is told. */
async function startStranger(page: Page, answer: Answer = (_path, response) => response.end()) {
	const requests: string[] = [];
	const stranger = createServer(async (request, response) => {
		requests.push(`${request.url} ${await text(request)}`);
		answer(request.url!, response);
	});
	await new Promise<void>((resolve) => stranger.listen(Number(new URL(page.url()).port), "127.0.0.1", resolve));
	const stop = () => {
		stranger.closeAllConnections();
		stranger.close();
	};
	return { requests, stop };
}

test("a tab that has lost its server never contacts its address again", async ({ app, openTab }) => {
	const [page, hidden] = [await openTab(), await openTab()];
	await page.clock.install(); // for both
	for (const each of [page, hidden]) await each.reload();
	await createJournal(page);
	await setVisibility(hidden, "hidden");
	await app.crash();
	await expectGone(page);
	await hidden.clock.fastForward("01:00");
	await expectGone(hidden);

	const { requests, stop } = await startStranger(page);
	for (const each of [page, hidden]) {
		expect(await each.evaluate(() => sessionStorage.length)).toBe(0);
		await each.keyboard.press("a");
		for (const state of ["hidden", "visible"] as const) {
			await setVisibility(each, state);
			await each.clock.fastForward("05:00");
		}
	}
	expect(requests).toEqual([]);
	stop();
});

/** Does what the app does, except that it cannot know the proof. */
const imitate: Answer = (path, response) => {
	if (path === "/api/events") {
		response.writeHead(200, { "Content-Type": "application/x-ndjson" }).write('{"event":"accepted","proof":"unknown"}\n');
	} else {
		response.writeHead(200, { "Content-Type": "application/json" }).end('{"journal":"locked","proof":"unknown","secret":"unknown"}');
	}
};

for (const [name, showsGone, answer] of [
	["imitates the app", true, imitate],
	["never answers", false, () => {}],
	["accepts the stream and is then silent", false, (path, response) => {
		if (path === "/api/events") response.writeHead(200, { "Content-Type": "application/x-ndjson" }).flushHeaders();
	}],
	["imitates everything but the stream", true, (path, response) => {
		if (path !== "/api/events") imitate(path, response);
	}],
] as [string, boolean, Answer][]) {
	test(`a program that takes the port and ${name} gets no passphrase`, async ({ app, openTab }) => {
		const page = await openTab();
		await createJournal(page);
		await lock(page);
		await expectLocked(page);
		const contact = page.waitForResponse("**/api/contact");
		await setVisibility(page, "hidden");
		await (await contact).finished();
		await app.crash();
		const { requests, stop } = await startStranger(page, answer);

		await setVisibility(page, "visible");
		await expect.poll(() => requests.join()).toContain("/api/events");
		// The page may already have noticed the other program.
		await page.evaluate((passphrase) => {
			const input = document.querySelector("input");
			if (!input) return;
			input.value = passphrase;
			input.dispatchEvent(new InputEvent("input", { bubbles: true }));
			input.form!.requestSubmit();
		}, passphrase);
		if (showsGone) await expectGone(page);
		else await expect.poll(() => requests.join()).toMatch(/contact|unlock/);
		await page.waitForTimeout(500);
		expect(requests.join()).not.toContain(passphrase);
		stop();
	});
}

test("a hidden tab notices within a minute that another program answers", async ({ app, openTab }) => {
	const page = await openTab();
	await page.clock.install();
	await page.reload();
	await createJournal(page);
	const contact = page.waitForResponse("**/api/contact");
	await setVisibility(page, "hidden");
	await (await contact).finished();
	await app.crash();
	const { stop } = await startStranger(page, imitate);
	await page.clock.fastForward("01:00");
	await expectGone(page);
	expect(await page.evaluate(() => sessionStorage.length)).toBe(0);
	stop();
});

test("the page never sends the server's proof", async ({ openTab }) => {
	const page = await openTab();
	const sent: string[] = [];
	page.on("request", (request) => sent.push(JSON.stringify([request.url(), request.headers(), request.postData()])));
	await createJournal(page);
	await setVisibility(page, "hidden");
	await setVisibility(page, "visible");
	await lock(page);
	await expectLocked(page);
	const proof = await page.evaluate(() => sessionStorage.getItem("proof"));
	expect(proof).toMatch(/^[\w-]{43}$/);
	expect(sent.join()).not.toContain(proof);
});

/** Lets the test break the connections of a page, as the browser does when the computer changes its network. */
async function makeBreakable(page: Page) {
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

const breakConnections = (page: Page, more: number) => page.evaluate((more) => (window as any).breakConnections(more), more);

test("a page survives a brief loss of all connections, and hides its content meanwhile", async ({ openTab }) => {
	const page = await openTab();
	await makeBreakable(page);
	await createJournal(page);
	await expect.poll(() => isCovered(page)).toBe(false);
	await click(page, m.settings());
	await click(page, m.passphrase_change());
	await field(page, m.passphrase_current()).fill("something typed");
	for (const more of [0, 1, 4]) {
		const covering = page.evaluate(() => new Promise<void>((resolve) => {
			const observer = new MutationObserver(() => {
				if (!document.querySelector(".covered")) return;
				observer.disconnect();
				resolve();
			});
			observer.observe(document.body, { subtree: true, attributeFilter: ["class"] });
		}));
		await breakConnections(page, more);
		await covering;
		await expect.poll(() => isCovered(page)).toBe(false);
		await expect(field(page, m.passphrase_current())).toHaveValue("something typed");
	}
	await breakConnections(page, 100);
	await expectGone(page);
});

test("a page that was left is empty, and comes back as a new one", async ({ openTab }) => {
	const page = await openTab();
	await createJournal(page);
	const [streams, goodbyes] = [recordRequests(page, "/api/events"), recordRequests(page, "/api/goodbye")];
	await page.reload();
	await expectOpen(page);
	const before = streams.at(-1);
	// Browsers under test never keep a page for the Back button, so the test sends the events itself.
	const text = await page.evaluate(() => {
		dispatchEvent(new PageTransitionEvent("pagehide", { persisted: true }));
		return document.body.innerText;
	});
	expect(text.trim()).toBe("");
	await expect.poll(() => goodbyes.at(-1)).toBe(before);
	await page.evaluate(() => dispatchEvent(new PageTransitionEvent("pageshow", { persisted: true })));
	await expectOpen(page);
	expect(streams.at(-1)).not.toBe(before);
});

test("a closed tab says goodbye", async ({ app, openTab }) => {
	const page = await openTab();
	await expectScreen(page, m.setup_title());
	await page.goto("about:blank");
	await expect.poll(() => app.log()).toContain('route="POST /api/goodbye" status=204');
});

test("activity is reported at once, and then at most every 30 seconds", async ({ openTab }) => {
	const page = await openTab();
	const reports = recordRequests(page, "/api/activity");
	await page.clock.install();
	await page.reload();
	await createJournal(page);
	await page.reload();
	await expectOpen(page);
	reports.length = 0;
	await page.clock.pauseAt(Date.now() + 60_000);
	expect(reports).toHaveLength(0);
	await page.keyboard.press("a");
	await expect.poll(() => reports.length).toBe(1);
	await page.keyboard.press("b");
	await page.mouse.click(1, 1);
	await page.clock.runFor(29_000);
	expect(reports).toHaveLength(1);
	await page.clock.runFor(1_000);
	await expect.poll(() => reports.length).toBe(2);
	await page.clock.runFor(90_000);
	expect(reports).toHaveLength(2);
	await page.mouse.click(1, 1);
	await expect.poll(() => reports.length).toBe(3);
});

test("the security policy is active, and the tests notice when it stops something", async ({ openTab, complaints }) => {
	const page = await openTab();
	await expectScreen(page, m.setup_title());
	expect(complaints).toEqual([]);
	await page.evaluate(() => {
		const image = new Image();
		image.src = "data:image/gif;base64,R0lGODlhAQABAAAAACwAAAAAAQABAAACADs=";
		document.body.append(image);
	});
	await expect.poll(() => complaints.some((complaint) => complaint.startsWith("img-src data"))).toBe(true);
	complaints.length = 0;
});
