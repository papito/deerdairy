import type { BrowserContext, Page, Route } from "@playwright/test";
import { m } from "../src/paraglide/messages.js";
import {
	addEntry, alert, allTags, answerOf, type App, ask, awaitBackup, breakConnections, bring, click, type Clipboard, createJournal, editor, entries, expect, expectGone, expectLocked,
	expectOpen, expectSaved, goBack, holdNextSave, isCovered, lock, makeBreakable, openAddress, openEntry, recordRequests, setVisibility, startEntry, staysInHistory, storedTexts, tagField, test, today, unlock,
} from "./app.ts";

const savePath = "**/api/entries/save";
const diskFull = (route: Route) => route.fulfill({ status: 507, json: { error: "disk_full" } });
const type = (page: Page, text: string) => page.keyboard.type(text);

/** Two unlocked tabs. */
async function openTwo(openTab: () => Promise<Page>) {
	const page = await openTab();
	await createJournal(page);
	const other = await openTab();
	await unlock(other);
	await expectOpen(other);
	await awaitBackup(other);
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
	const texts = ["* a\n* b\n\n\n__x__ <b>\n\n[l]: https://example.com\n", "| a |\r\n|---|\r\n\r\n&nbsp;\r\n", "```\nopen", "- [ ] &#x20;\n1) one\n3) two", "\\\n<!-- -->", "a&#x20;&#x9;&#xA;\n\n&#x20;\n\n__b__&#32;"];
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

for (const [name, end] of Object.entries(endings)) {
	if (name === "the page is hidden") continue; // the writer may come back to the field
	test(`a tag name that was typed but not confirmed is not lost if ${name}`, async ({ openTab, app, context }) => {
		const [page, other] = await openTwo(openTab);
		await startEntry(page);
		await type(page, "Words");
		await expectSaved(page);
		await tagField(page).pressSequentially("Family");
		await end(page, other, app);
		if (name.includes("quits")) return expectReopened(app, context, ["Words\n"], ["Family"]);
		if (name.includes("locks")) await openAfterLock(other);
		await expect.poll(async () => (await allTags(other)).tags.map(({ name, entries }) => [name, entries])).toEqual([["Family", 1]]);
	});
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

for (const [name, end] of [["locks the journal", (other: Page) => lock(other)], ["quits", (other: Page) => click(other, m.quit())]] as const) {
	test(`nothing is lost if another tab ${name} and the first attempt at the last save fails`, async ({ openTab, app, context }) => {
		const [page, other] = await openTwo(openTab);
		await startEntry(page);
		await page.route(savePath, (route) => route.abort(), { times: 1 });
		await type(page, "Last words.");
		await end(other);
		if (name === "quits") return expectReopened(app, context, ["Last words.\n"]);
		await openAfterLock(other);
		expect(await storedTexts(other)).toEqual(["Last words.\n"]);
	});
}

test("the last words are saved before the journal is locked, even if an earlier save is slow", async ({ openTab }) => {
	const [page, other] = await openTwo(openTab);
	await startEntry(page);
	const held = page.waitForRequest(savePath);
	await page.route(savePath, (route) => setTimeout(() => void route.continue().catch(() => {}), 4000), { times: 1 });
	await type(page, "First.");
	await held;
	await type(page, " Last words.");
	await lock(other);
	await openAfterLock(other);
	expect(await storedTexts(other)).toEqual(["First. Last words.\n"]);
});

/** Starts the app again and checks what it has kept. */
async function expectReopened(app: App, context: BrowserContext, texts: string[], tags: string[] = []) {
	await app.ended();
	app.start();
	const page = await context.newPage();
	await openAddress(page, await app.nextAddress());
	await openAfterLock(page);
	expect(await storedTexts(page)).toEqual(texts);
	expect((await allTags(page)).tags.map(({ name }) => name)).toEqual(tags);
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
	"half of the answer is lost": async (route: Route) => {
		await answerOf(route);
		await route.fulfill({ body: '{"revi' });
	},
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
const watchClipboard = (page: Page, refusesHTML = false) =>
	page.evaluate((refusesHTML) => {
		const window = globalThis as any;
		window.ClipboardItem = class {
			forms: Record<string, Blob>;
			constructor(forms: Record<string, Blob>) {
				this.forms = forms;
			}
		};
		Object.defineProperties(navigator.clipboard, {
			write: {
				configurable: true,
				value: async ([{ forms }]: [{ forms: Record<string, Blob> }]) => {
					if (refusesHTML) throw new Error("refused by the test");
					window.copied = { html: await forms["text/html"]!.text(), text: await forms["text/plain"]!.text() };
				},
			},
			writeText: { configurable: true, value: async (text: string) => void (window.copied = { text }) },
		});
	}, refusesHTML);

const copied = (page: Page): Promise<Clipboard> => page.evaluate(() => (window as any).copied);

/** What Safari puts on the clipboard for this HTML: only what a page would show. */
async function asShown(context: BrowserContext, html: string): Promise<string> {
	const page = await context.newPage();
	await page.setContent(html);
	const shown = await page.evaluate(() => {
		const texts = document.createTreeWalker(document.body, NodeFilter.SHOW_TEXT);
		while (texts.nextNode()) {
			const text = texts.currentNode as Text;
			if (getComputedStyle(text.parentElement!).whiteSpace === "normal") text.data = text.data.replace(/[ \t\n]+/g, " ");
		}
		return document.body.innerHTML;
	});
	await page.close();
	return shown;
}

test("a text that was copied because it cannot be saved keeps its formatting in a new entry", async ({ openTab }) => {
	const page = await openTab();
	await createJournal(page);
	const text = [
		"## Heading", "**Bold**, *italic*, ~~old~~ and `code` with [a link](https://example.com/ \"Title\")", "- [ ] open\n- [x] done", "> quote", "- one\n  - two",
		"### Lower", "1. first\n2. second", "5\\*3\\*2 = 30 and \\_\\_init\\_\\_", "line one\\\nline two", "two  spaces", "&#x20;  indented\\\n&#x9;tab  x",
		"```\ncode  x\n\n  y\n```", "***", "The end",
	].join("\n\n");
	await addEntry(page, text);
	await page.reload();
	await openEntry(page, "Heading");
	await page.route(savePath, diskFull);
	await editor(page).focus();
	await page.keyboard.press("ControlOrMeta+a");
	await page.keyboard.press("ArrowRight");
	await type(page, "!");
	for (const refusesHTML of [true, false]) {
		await watchClipboard(page, refusesHTML);
		await alert(page).getByRole("button", { name: m.entry_copy() }).click();
		await expect(page.getByText(m.entry_copied())).toBeVisible();
		await expect.poll(async () => !!(await copied(page)).html).toBe(!refusesHTML);
		expect((await copied(page)).text!.trim()).toBe(`${text}!`);
	}
	const content = await copied(page);
	await goBack(page);
	await click(page, m.leave_confirm());
	await expectOpen(page);
	await page.unroute(savePath);
	await startEntry(page);
	await bring(page, "paste", { ...content, html: await asShown(page.context(), content.html!) });
	await expectSaved(page);
	expect((await storedTexts(page)).map((text) => text.trim()).sort()).toEqual([`${text}!`, text].sort());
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
	expect((await copied(page)).text).toBe("# Precious words\n");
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

test("Back leads to an entry whose last change was given up, but not to one that was deleted in another tab", async ({ openTab }) => {
	const page = await openTab();
	await createJournal(page);
	const id = await addEntry(page, "Saved");
	await page.reload();
	await openEntry(page, "Saved");
	await page.route(savePath, diskFull);
	await editor(page).click();
	await type(page, "Lost");
	await expect(alert(page)).toBeVisible();
	await click(page, m.deleted_title());
	await click(page, m.leave_confirm());
	await expectOpen(page);
	await page.goBack();
	await expect(editor(page)).toHaveText("Saved");

	await setVisibility(page, "hidden");
	await ask(page, "/api/entries/delete", { id });
	await setVisibility(page, "visible");
	await expect(alert(page)).toContainText(m.entry_gone());
	await click(page, m.deleted_title());
	await expect(entries(page)).toHaveCount(1);
	await page.goBack();
	await expect(page.getByText(m.journal_empty())).toBeVisible();
	await expectOpen(page);
});

test("a date that was changed back while it was being saved is not lost if the writer leaves at once", async ({ openTab }) => {
	const page = await openTab();
	await createJournal(page);
	await addEntry(page, "Dated");
	await page.reload();
	await openEntry(page, "Dated");
	const [{ date }] = (await ask(page, "/api/entries/list")).entries;
	const save = await holdNextSave(page);
	await page.getByTitle(m.entry_change_date()).click();
	const dateField = page.getByLabel(m.entry_date(), { exact: true });
	await dateField.fill("2025-01-31");
	await save.started;
	await dateField.press("Escape");
	await click(page, m.deleted_title());
	const saved = page.waitForResponse(savePath);
	save.release();
	await saved;
	await expect.poll(async () => (await ask(page, "/api/entries/list")).entries[0].date).toBe(date);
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
	await staysInHistory(page, async () => {
		await goBack(page);
		await expect(alert(page)).toContainText(m.out_of_date_version());
	});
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

test("an unfinished tag name stays in its field when the page shows a newer version", async ({ openTab }) => {
	const [page, other] = await openTwo(openTab);
	const id = await addEntry(page, "Original");
	await page.reload();
	await openEntry(page, "Original");
	await tagField(page).pressSequentially("Fam");
	await setVisibility(page, "hidden");
	const { revision } = await ask(other, "/api/entries/read", { id });
	await ask(other, "/api/entries/save", { entry: id, session: "f".repeat(32), number: 1, base: revision, date: today(), text: "Newer" });
	await setVisibility(page, "visible");
	await expect(editor(page)).toHaveText("Newer");
	await expect(tagField(page)).toBeFocused();
	await page.keyboard.type("ily");
	await page.keyboard.press("Tab");
	await expectSaved(page);
	expect((await allTags(page)).tags.map(({ name, entries }) => [name, entries])).toEqual([["Family", 1]]);
	expect(await storedTexts(page)).toEqual(["Newer"]);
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

/** Fails if something on the page covers the cursor, or if the cursor is outside the window. */
const expectCursorVisible = (page: Page) =>
	expect(async () => {
		const seen = await editor(page).evaluate((root) => {
			const { left, top, bottom } = getSelection()!.getRangeAt(0).getClientRects()[0] ?? getSelection()!.anchorNode!.parentElement!.getBoundingClientRect();
			return [top + 1, bottom - 1].map((y) => root.contains(document.elementFromPoint(Math.max(left - 1, root.getBoundingClientRect().left + 1), y)));
		});
		expect(seen).toEqual([true, true]);
	}).toPass();

const problems: Record<string, { cause: (page: Page, id: string) => Promise<unknown>; text: () => string; goesOn?: boolean }> = {
	"nothing can be saved": {
		cause: async (page) => {
			await page.route(savePath, diskFull);
			await type(page, " and on");
		},
		text: m.error_disk_full,
		goesOn: true,
	},
	"the server refuses the text": {
		cause: async (page) => {
			await page.route(savePath, (route) => route.fulfill({ status: 400, json: { error: "link_not_allowed", address: `javascript:${"x".repeat(200)}` } }));
			await type(page, " and on");
		},
		text: () => "javascript:",
	},
	"the tab is out of date": {
		cause: async (page, id) => {
			const { revision } = await ask(page, "/api/entries/read", { id });
			await ask(page, "/api/entries/save", { entry: id, session: "f".repeat(32), number: 1, base: revision, date: today(), text: "Newer" });
			await type(page, " and on");
		},
		text: m.out_of_date_version,
	},
	"the entry was deleted elsewhere": {
		cause: async (page, id) => {
			await ask(page, "/api/entries/delete", { id });
			await setVisibility(page, "hidden");
			await setVisibility(page, "visible");
		},
		text: m.entry_gone,
	},
};

for (const [name, { cause, text, goesOn }] of Object.entries(problems)) {
	for (const [size, textSize] of [[{ width: 1280, height: 720 }, "normal"], [{ width: 320, height: 568 }, "very large"], [{ width: 640, height: 300 }, "large"]] as const) {
		test(`a writer at the end of a long entry sees that ${name}, in a window ${size.width} px wide`, async ({ openTab }) => {
			const page = await openTab();
			await createJournal(page);
			const paragraphs = Array.from({ length: 40 }, (_, i) => `Paragraph ${i} of an ordinary evening`);
			const id = await addEntry(page, paragraphs.join("\n\n"));
			await ask(page, "/api/settings", { interfaceTextSize: textSize, writingTextSize: textSize });
			await page.setViewportSize(size);
			await page.reload();
			await openEntry(page, "Paragraph 0");
			await editor(page).focus();
			await page.keyboard.press("ControlOrMeta+a");
			await page.keyboard.press("ArrowRight");
			await type(page, " I went on");
			await expectSaved(page);
			await expect(page.getByText(m.entry_saved(), { exact: true })).toBeInViewport({ ratio: 1 });
			await expectCursorVisible(page);

			await cause(page, id);
			await expect(alert(page)).toContainText(text());
			await expect(page.getByRole("button", { name: m.entry_copy() })).toBeInViewport({ ratio: 1 });
			await expect(alert(page)).toBeInViewport();
			const coveredBy = await page.evaluate(() => {
				const isWarning = (y: number) => !!document.elementFromPoint(innerWidth - 60, y)?.closest("[role=alert]");
				return [isWarning(20), isWarning(innerHeight / 2 + 1)];
			});
			expect(coveredBy).toEqual([true, false]);
			if (!goesOn) return;
			await expectCursorVisible(page);
			for (let i = 0; i < 25; i++) {
				await page.keyboard.press("ArrowUp");
				await expectCursorVisible(page);
			}
			await page.unroute(savePath);
			await expectSaved(page);
			await expect(page.getByText(m.entry_saved(), { exact: true })).toBeInViewport({ ratio: 1 });
			await expect(alert(page)).toHaveCount(0);
			await page.evaluate(() => scrollBy(0, getSelection()!.getRangeAt(0).getBoundingClientRect().top - 60)); // where the warning will be
			await cause(page, id);
			await expect(alert(page)).toBeInViewport();
			await expectCursorVisible(page);
		});
	}
}

const deletePath = "**/api/entries/delete";

for (const [name, fail, text] of [
	["never arrives", (route: Route) => route.abort(), m.error_unknown],
	["is refused", diskFull, m.error_disk_full],
] as const) {
	test(`a deletion that ${name} is not called a failed save, and can be tried again`, async ({ openTab }) => {
		const page = await openTab();
		await createJournal(page);
		await startEntry(page);
		await type(page, "Unwanted");
		await expectSaved(page);
		await page.route(deletePath, fail, { times: 1 });
		await click(page, m.entry_delete());
		await expect(alert(page)).toContainText(m.entry_not_deleted());
		await expect(alert(page)).toContainText(text());
		await expect(alert(page)).not.toContainText(m.entry_failed());
		await expectSaved(page);
		expect(await storedTexts(page)).toEqual(["Unwanted\n"]);
		await click(page, m.entry_delete());
		await expectOpen(page);
		expect(await storedTexts(page)).toEqual([]);
	});
}

for (const [name, lose] of [["is lost", lostAnswer], ["is not clear", unsureAnswer]] as const) {
	test(`a deletion whose answer ${name} ends like any other`, async ({ openTab }) => {
		const page = await openTab();
		await createJournal(page);
		await addEntry(page, "Stays");
		await page.reload();
		await startEntry(page);
		await type(page, "Unwanted");
		await expectSaved(page);
		await page.route(deletePath, lose, { times: 1 });
		const warned = alert(page).waitFor().then(() => "warned", () => "quiet");
		await click(page, m.entry_delete());
		await expectOpen(page);
		await expect(entries(page)).toHaveCount(1);
		expect((await ask(page, "/api/recently-deleted")).total).toBe(1);
		await page.waitForTimeout(500); // going back twice would show another screen
		await expectOpen(page);
		await page.close();
		expect(await warned).toBe("quiet");
	});
}

const exits: Record<string, (page: Page) => Promise<unknown>> = {
	"goes back": (page) => goBack(page),
	locks: (page) => lock(page),
	quits: (page) => click(page, m.quit()),
};

for (const [name, leave] of Object.entries(exits)) {
	const expectLeft = async (page: Page, app: App, context: BrowserContext, text: string) => {
		if (name === "quits") return expectReopened(app, context, [text]);
		if (name === "locks") {
			await expectLocked(page);
			await expect(page.getByText(m.notice_text_unsaved())).toHaveCount(0);
			await unlock(page);
		}
		await expectOpen(page);
		expect(await storedTexts(page)).toEqual([text]);
	};

	test(`one lost request does not bother a writer who ${name}`, async ({ openTab, app, context }) => {
		const page = await openTab();
		await createJournal(page);
		await startEntry(page);
		await page.route(savePath, (route) => route.abort(), { times: 1 });
		await type(page, "Last words");
		const asked = page.getByRole("dialog", { name: m.leave_title() }).waitFor().then(() => "asked", () => "quiet");
		await leave(page);
		await expectLeft(page, app, context, "Last words\n");
		await page.close();
		expect(await asked).toBe("quiet");
	});

	test(`a writer who ${name} is no longer asked once the text is saved`, async ({ openTab, app, context }) => {
		const page = await openTab();
		await createJournal(page);
		await startEntry(page);
		await page.route(savePath, diskFull);
		await type(page, "Last words");
		await leave(page);
		await expect(page.getByRole("dialog", { name: m.leave_title() })).toBeVisible({ timeout: 3000 });
		await page.unroute(savePath);
		await expectLeft(page, app, context, "Last words\n");
	});
}

test("a writer who chooses another way out while being asked is asked again", async ({ openTab }) => {
	const page = await openTab();
	await createJournal(page);
	await startEntry(page);
	await page.route(savePath, diskFull);
	await type(page, "Lost");
	await expect(alert(page)).toBeVisible();
	await click(page, m.entry_delete());
	const dialog = page.getByRole("dialog", { name: m.leave_title() });
	await expect(dialog).toBeVisible();
	await page.evaluate(() => history.back());
	await page.waitForTimeout(500);
	await expect(dialog).toBeVisible();
	await click(page, m.leave_confirm());
	await expectOpen(page);
});
