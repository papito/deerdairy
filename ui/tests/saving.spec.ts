import type { BrowserContext, Page, Route } from "@playwright/test";
import { m } from "../src/paraglide/messages.js";
import {
	addEntry, alert, answerOf, type App, ask, breakConnections, click, createJournal, editor, entries, expect, expectGone, expectLocked, expectOpen, expectSaved,
	goBack, isCovered, lock, makeBreakable, openAddress, openEntry, recordRequests, setVisibility, startEntry, storedTexts, tagField, test, today, unlock,
} from "./app.ts";

const savePath = "**/api/entries/save";
const type = (page: Page, text: string) => page.keyboard.type(text);

/** Two unlocked tabs. */
async function openTwo(openTab: () => Promise<Page>) {
	const page = await openTab();
	await createJournal(page);
	const other = await openTab();
	await unlock(other);
	await expectOpen(other);
	return [page, other] as const;
}

async function openAfterLock(page: Page) {
	await expectLocked(page);
	await unlock(page);
	await expectOpen(page);
}

test("an entry is saved one second after a pause, and every five seconds while the writer goes on", async ({ openTab }) => {
	const page = await openTab();
	await page.clock.install();
	await page.reload();
	await createJournal(page);
	const saves = recordRequests(page, "/api/entries/save");
	await startEntry(page);
	await page.clock.pauseAt(Date.now() + 60_000);
	await type(page, "a");
	await page.clock.runFor(900);
	expect(saves).toHaveLength(0);
	await page.clock.runFor(100);
	await expect.poll(() => saves.length).toBe(1);
	await expectSaved(page);
	await page.clock.runFor(60_000);
	expect(saves).toHaveLength(1);

	for (const count of [10, 20]) {
		for (let i = 0; i < 10; i++) {
			await type(page, "b");
			await page.clock.runFor(500);
		}
		await expectSaved(page); // the server does not follow the clock of the page
		expect(JSON.parse(saves.at(-1)!).text).toBe(`a${"b".repeat(count)}\n`);
	}
	expect(saves).toHaveLength(3);
});

test("an entry that was only opened is never sent", async ({ openTab }) => {
	const page = await openTab();
	await page.clock.install();
	await page.reload();
	await createJournal(page);
	const texts = ["* a\n* b\n\n\n__x__ <b>\n\n[l]: https://example.com\n", "| a |\r\n|---|\r\n\r\n&nbsp;\r\n", "```\nopen", "- [ ] &#x20;\n1) one\n3) two", "\\\n<!-- -->"];
	for (const text of texts) await addEntry(page, text);
	const saves = recordRequests(page, "/api/entries/save");
	await page.reload();
	const buttons = entries(page).getByRole("button");
	await expect(buttons).toHaveCount(texts.length);
	for (let i = 0; i < texts.length; i++) {
		await buttons.nth(i).click();
		await editor(page).click();
		await page.keyboard.press("ArrowDown");
		await page.clock.runFor(10_000);
		await setVisibility(page, "hidden");
		await setVisibility(page, "visible");
		await goBack(page);
		await expectOpen(page);
	}
	expect(saves).toEqual([]);
	expect(await storedTexts(page)).toEqual(texts.sort());
});

/** The test cannot do this from outside, because WebKit then drops the last request of a closed page. */
const delayNextSave = (page: Page) =>
	page.evaluate(() => {
		const original = window.fetch;
		window.fetch = async (path, options) => {
			if (!String(path).includes("/save")) return original(path, options);
			window.fetch = original;
			(window as any).isDelaying = true;
			await new Promise((resolve) => setTimeout(resolve, 300));
			return original(path, options);
		};
	});

const endings: Record<string, (page: Page, other: Page, app: App) => Promise<unknown>> = {
	"the page is hidden": (page) => setVisibility(page, "hidden"),
	"the page is left": (page) => page.goto("about:blank"),
	"the tab is closed": (page) => page.close({ runBeforeUnload: true }),
	"the page is loaded again": (page) => page.reload(),
	"the writer goes back": (page) => goBack(page),
	"the writer locks the journal": (page) => lock(page),
	"another tab locks the journal": (_page, other) => lock(other),
	"the writer quits": (page) => click(page, m.quit()),
	"another tab quits": (_page, other) => click(other, m.quit()),
};

for (const [name, end] of Object.entries(endings)) {
	for (const isBusy of [false, true]) {
		test(`nothing is lost if ${name} right after the last key${isBusy ? " and while a save runs" : ""}`, async ({ openTab, app, context }) => {
			const [page, other] = await openTwo(openTab);
			await startEntry(page);
			if (isBusy) {
				await delayNextSave(page);
				await type(page, "First.");
				await page.waitForFunction(() => (window as any).isDelaying);
			}
			await type(page, isBusy ? " Last words." : "Last words.");
			await end(page, other, app);
			const text = isBusy ? "First. Last words.\n" : "Last words.\n";
			if (name.includes("quits")) await expectReopened(app, context, [text]);
			else {
				if (name.includes("locks")) await openAfterLock(other);
				await expect.poll(() => storedTexts(other)).toEqual([text]);
			}
		});
	}
}

for (const [name, end] of [["locks the journal", (other: Page) => lock(other)], ["quits", (other: Page) => click(other, m.quit())]] as const) {
	test(`nothing is lost if another tab ${name} while the page is connecting again`, async ({ openTab, app, context }) => {
		const page = await openTab();
		await makeBreakable(page);
		await page.reload();
		await createJournal(page);
		const other = await openTab();
		await unlock(other);
		await expectOpen(other);
		await startEntry(page);
		await type(page, "Last words.");
		await breakConnections(page, 2);
		await end(other);
		if (name === "quits") return expectReopened(app, context, ["Last words.\n"]);
		await openAfterLock(other);
		expect(await storedTexts(other)).toEqual(["Last words.\n"]);
	});
}

/** Starts the app again and checks what it has kept. */
async function expectReopened(app: App, context: BrowserContext, texts: string[]) {
	await app.ended();
	app.start();
	const page = await context.newPage();
	await openAddress(page, await app.nextAddress());
	await openAfterLock(page);
	expect(await storedTexts(page)).toEqual(texts);
}

test("a killed app loses only what was typed after the last save, and the page says so", async ({ openTab, app, context }) => {
	const page = await openTab();
	await createJournal(page);
	await startEntry(page);
	await type(page, "Saved.");
	await expectSaved(page);
	await type(page, " Lost.");
	await app.crash();
	await expectGone(page);
	await expect(page.getByText(m.notice_text_unsaved())).toBeVisible();
	await expect(page.getByText("Lost.")).toHaveCount(0);
	await expectReopened(app, context, ["Saved.\n"]);
});

test("a text that is too long for a closing page is not given up without a question", async ({ openTab }) => {
	const [page, other] = await openTwo(openTab);
	const long = "A long story. ".repeat(6000);
	await addEntry(page, long);
	await page.reload();
	await openEntry(page, "A long story.");
	await editor(page).click();
	await page.keyboard.press("Home");
	await type(page, "New. ");
	const asked = page.waitForEvent("dialog");
	const leaving = page.close({ runBeforeUnload: true });
	const dialog = await asked;
	expect(dialog.type()).toBe("beforeunload");
	await dialog.dismiss();
	await leaving;
	await expect.poll(async () => (await storedTexts(other))[0]).toContain("New.");
	await expectSaved(page);
	await page.close({ runBeforeUnload: true }); // now without a question
	await expect.poll(() => page.isClosed()).toBe(true);
});

const lostAnswer = async (route: Route) => {
	await answerOf(route);
	await route.abort();
};
const unsureAnswer = async (route: Route) => {
	await answerOf(route);
	await route.fulfill({ status: 500, json: { error: "internal" } });
};

for (const [name, lose] of Object.entries({
	"the connection breaks": (route: Route) => route.abort(),
	"the answer is lost": lostAnswer,
	"the server does not know whether it saved": unsureAnswer,
})) {
	test(`a save is repeated without a warning if ${name}`, async ({ openTab }) => {
		const page = await openTab();
		await createJournal(page);
		await startEntry(page);
		await type(page, "One");
		await page.route(savePath, lose, { times: 2 });
		await tagField(page).fill("Work");
		await page.keyboard.press("Enter");
		await editor(page).click();
		await page.keyboard.press("End");
		await type(page, ", two");
		const warned = alert(page).waitFor().then(() => "warned", () => "quiet");
		await expectSaved(page);
		await expect.poll(() => storedTexts(page)).toEqual(["One, two\n"]);
		const { entries } = await ask(page, "/api/entries/list");
		expect(entries[0].tags).toHaveLength(1);
		expect(await ask(page, "/api/past-versions/list", { id: entries[0].id })).toEqual([]);
		await expect(alert(page)).toHaveCount(0);
		await page.close();
		expect(await warned).toBe("quiet");
	});
}

test("a page that loses all connections while the writer goes on saves everything afterwards", async ({ openTab }) => {
	const page = await openTab();
	await makeBreakable(page);
	await createJournal(page);
	await startEntry(page);
	for (const more of [0, 1, 4]) {
		await type(page, `${more} `);
		await breakConnections(page, more);
		await type(page, "and ");
		await expect.poll(() => isCovered(page)).toBe(false);
	}
	await type(page, "more");
	await expectSaved(page);
	expect(await storedTexts(page)).toEqual(["0 and 1 and 4 and more\n"]);
	await expect(editor(page)).toBeFocused();
});

test("only one save runs at a time, and the newest text follows", async ({ openTab }) => {
	const page = await openTab();
	await createJournal(page);
	await startEntry(page);
	let [running, most] = [0, 0];
	await page.route(savePath, async (route) => {
		most = Math.max(most, ++running);
		await new Promise((resolve) => setTimeout(resolve, 1500));
		running--;
		await route.continue();
	});
	for (let i = 0; i < 40; i++) {
		await type(page, String(i % 10));
		await page.waitForTimeout(i === 10 ? 1200 : 60);
	}
	await expectSaved(page);
	expect(most).toBe(1);
	expect(await storedTexts(page)).toEqual([`${"0123456789".repeat(4)}\n`]);
});

/** Browsers under test do not all let a page use the clipboard, and it belongs to the person at this computer. */
const watchClipboard = (page: Page) =>
	page.evaluate(() => {
		Object.defineProperty(navigator.clipboard, "writeText", { value: (text: string) => Promise.resolve(void ((window as any).copied = text)) });
	});

test("a full disk is explained at once, and the text can be copied until there is space again", async ({ openTab }) => {
	const page = await openTab();
	await createJournal(page);
	await startEntry(page);
	await page.route(savePath, (route) => route.fulfill({ status: 507, json: { error: "disk_full" } }));
	await type(page, "# Precious words");
	await expect(alert(page)).toContainText(m.error_disk_full());
	await expect(page.getByText(m.entry_saved(), { exact: true })).toHaveCount(0);
	await watchClipboard(page);
	await page.context().setOffline(true);
	await click(page, m.entry_copy());
	await expect(page.getByText(m.entry_copied())).toBeVisible();
	expect(await page.evaluate(() => (window as any).copied)).toBe("# Precious words\n");
	await page.context().setOffline(false);

	await goBack(page);
	const dialog = page.getByRole("dialog", { name: m.leave_title() });
	await dialog.getByRole("button", { name: m.leave_stay() }).click();
	await lock(page);
	await expect(dialog).toBeVisible();
	await page.keyboard.press("Escape");
	await expect(dialog).toHaveCount(0);
	await expect(editor(page)).toContainText("Precious words");

	await page.unroute(savePath);
	await expectSaved(page);
	await expect(alert(page)).toHaveCount(0);
	expect(await storedTexts(page)).toEqual(["# Precious words\n"]);
});

test("a writer who gives up a text that cannot be saved can lock the journal", async ({ openTab }) => {
	const page = await openTab();
	await createJournal(page);
	await startEntry(page);
	await page.route(savePath, (route) => route.fulfill({ status: 507, json: { error: "disk_full" } }));
	await type(page, "Lost");
	await lock(page);
	await click(page, m.leave_confirm());
	await expectLocked(page);
	await expect(page.getByText(m.notice_text_unsaved())).toBeVisible();
	await unlock(page);
	await expectOpen(page);
	expect(await storedTexts(page)).toEqual([]);
	await lock(page);
	await expectLocked(page);
	await expect(page.getByText(m.notice_text_unsaved())).toHaveCount(0);
});

test("an entry can be deleted although its last change cannot be saved", async ({ openTab }) => {
	const page = await openTab();
	await createJournal(page);
	await startEntry(page);
	await type(page, "Saved");
	await expectSaved(page);
	await page.route(savePath, (route) => route.fulfill({ status: 507, json: { error: "disk_full" } }));
	await type(page, " and lost");
	await click(page, m.entry_delete());
	await click(page, m.leave_confirm());
	await expectOpen(page);
	expect(await storedTexts(page)).toEqual([]);
});

test("a text that the server refuses is explained, and saved after it was changed", async ({ openTab }) => {
	const page = await openTab();
	await createJournal(page);
	await startEntry(page);
	const address = `javascript:${"x".repeat(5000)}`;
	await page.route(savePath, (route) => route.fulfill({ status: 400, json: { error: "link_not_allowed", address } }), { times: 1 });
	const saves = recordRequests(page, "/api/entries/save");
	await type(page, "Words");
	await expect(alert(page)).toContainText("javascript:xxx");
	expect((await alert(page).innerText()).length).toBeLessThan(500);
	await page.waitForTimeout(6000);
	expect(saves).toHaveLength(1); // trying the same text again would be useless
	await type(page, "!");
	await expectSaved(page);
	await expect(alert(page)).toHaveCount(0);
});

test("two tabs with one entry never overwrite each other", async ({ openTab }) => {
	const [page, other] = await openTwo(openTab);
	await addEntry(page, "Original");
	for (const each of [page, other]) {
		await each.reload();
		await openEntry(each, "Original");
		await editor(each).click();
		await each.keyboard.press("End");
	}
	await type(page, " first");
	await expectSaved(page);
	await type(other, " second");
	await expect(alert(other)).toContainText(m.out_of_date_version());
	await expect(editor(other)).toContainText("Original second");
	await expect(editor(other)).toHaveAttribute("contenteditable", "false");
	await click(other, m.out_of_date_load());
	await expect(editor(other)).toHaveText("Original first");
	await expect(alert(other)).toHaveCount(0);
	const [{ id }] = (await ask(page, "/api/entries/list")).entries;
	const versions = await ask(page, "/api/past-versions/list", { id });
	const texts = await Promise.all(versions.map(async ({ id }: { id: string }) => (await ask(page, "/api/past-versions/read", { id })).text));
	expect(texts.sort()).toEqual(["Original", "Original second\n"]);

	// The writer has seen this, so the app does not mention it again.
	await lock(page);
	await openAfterLock(page);
	await expect(entries(page)).toHaveCount(1);
	await expect(page.getByText(m.kept_version())).toHaveCount(0);
});

test("a writer who goes back at once still learns that the text was kept elsewhere", async ({ openTab }) => {
	const [page, other] = await openTwo(openTab);
	const id = await addEntry(page, "Original");
	await page.reload();
	await openEntry(page, "Original");
	await editor(page).click();
	await ask(other, "/api/entries/save", { entry: id, session: "f".repeat(32), number: 1, base: (await ask(other, "/api/entries/read", { id })).revision, date: today(), text: "Newer" });
	await type(page, "Mine");
	await goBack(page);
	await expect(alert(page)).toContainText(m.out_of_date_version());
	await goBack(page);
	await expectOpen(page);
	await page.reload();
	await expectOpen(page);
	await expect.poll(() => page.evaluate(async () => (await fetch("/api/kept", { headers: { Authorization: `Bearer ${sessionStorage.getItem("journal")}` } })).json())).toEqual([]);
});

test("the text of an entry that was deleted in another tab becomes a new entry", async ({ openTab }) => {
	const [page, other] = await openTwo(openTab);
	const id = await addEntry(page, "Original");
	await page.reload();
	await openEntry(page, "Original");
	await editor(page).click();
	await ask(other, "/api/entries/delete", { id });
	await page.keyboard.press("End");
	await type(page, " and more");
	await expect(alert(page)).toContainText(m.out_of_date_deleted());
	await click(page, m.out_of_date_open_new());
	await expect(editor(page)).toHaveText("Original and more");
	await expect(editor(page)).toHaveAttribute("contenteditable", "true");
	expect(await storedTexts(page)).toEqual(["Original and more\n"]);
});

test("after the next unlock, the app tells the writer about a text that was kept elsewhere", async ({ openTab }) => {
	const [page, other] = await openTwo(openTab);
	const id = await addEntry(page, "Original");
	await page.reload();
	await openEntry(page, "Original");
	await editor(page).click();
	await ask(other, "/api/entries/save", { entry: id, session: "f".repeat(32), number: 1, base: (await ask(other, "/api/entries/read", { id })).revision, date: today(), text: "Newer" });
	await type(page, "Mine");
	await lock(other);
	await expectLocked(page);
	await openAfterLock(other);
	await expect(other.getByText(m.kept_version())).toBeVisible();
	await other.reload();
	await click(other, m.kept_open());
	await expect(editor(other)).toHaveText("Newer");
	await goBack(other);
	await expect(entries(other)).toHaveCount(1);
	await other.reload();
	await expect(entries(other)).toHaveCount(1);
	await expect(other.getByText(m.kept_version())).toHaveCount(0);
});

test("a page that is shown again has the newer version, or says that the entry was deleted", async ({ openTab }) => {
	const [page, other] = await openTwo(openTab);
	const id = await addEntry(page, "Original");
	await page.reload();
	await openEntry(page, "Original");
	await setVisibility(page, "hidden");
	const { revision } = await ask(other, "/api/entries/read", { id });
	await ask(other, "/api/entries/save", { entry: id, session: "f".repeat(32), number: 1, base: revision, date: today(), text: "Newer" });
	await setVisibility(page, "visible");
	await expect(editor(page)).toHaveText("Newer");
	await setVisibility(page, "hidden");
	await ask(other, "/api/entries/delete", { id });
	await setVisibility(page, "visible");
	await expect(alert(page)).toContainText(m.entry_gone());
	await goBack(page);
	await expectOpen(page);
});

test("an emptied entry goes to Recently deleted, and comes back when the writer goes on", async ({ openTab }) => {
	const page = await openTab();
	await createJournal(page);
	await addEntry(page, "Original");
	await page.reload();
	await openEntry(page, "Original");
	await editor(page).click();
	await page.keyboard.press("ControlOrMeta+a");
	await page.keyboard.press("Backspace");
	await expect.poll(() => storedTexts(page)).toEqual([]);
	expect((await ask(page, "/api/recently-deleted")).entries[0].firstLine).toBe("Original");
	await expect(page.getByText(m.entry_saved(), { exact: true })).toHaveCount(0);
	await type(page, "Back");
	await expectSaved(page);
	expect(await storedTexts(page)).toEqual(["Back\n"]);
	expect((await ask(page, "/api/recently-deleted")).entries).toEqual([]);
});

test("a page that cannot see whether the journal is still open saves before it is locked", async ({ openTab }) => {
	const [page, other] = await openTwo(openTab);
	const holding = await openTab();
	await unlock(holding);
	await expectOpen(holding);
	// While this tab waits for its last save, the server still accepts changes.
	await holding.route(savePath, (route) => setTimeout(() => void route.continue().catch(() => {}), 1600));
	await startEntry(holding);
	await type(holding, "Slow");
	await startEntry(page);
	await page.route("**/api/events", () => {});
	await setVisibility(page, "hidden");
	await setVisibility(page, "visible");
	await editor(page).focus();
	await type(page, "Hidden words");
	await lock(other);
	await openAfterLock(other);
	expect(await storedTexts(other)).toContain("Hidden words\n");
});

test("a page that learns of the lock while all connections break does not stay blank", async ({ openTab }) => {
	const [page, other] = await openTwo(openTab);
	await page.route("**/api/contact", async (route) => {
		await lock(other); // the computer was asleep, and the journal is locked when it wakes up
		await expectLocked(other);
		await route.continue();
	}, { times: 1 });
	await page.route("**/api/state", (route) => route.abort(), { times: 1 });
	await setVisibility(page, "hidden");
	await expectLocked(page);
});
