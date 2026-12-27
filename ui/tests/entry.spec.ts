import type { Locator, Page } from "@playwright/test";
import { m } from "../src/paraglide/messages.js";
import {
	addEntry, alert, allTags, ask, bring, checkScreen, click, createJournal, editor, entries, expect, expectLocked, expectOpen, expectSaved, field, goBack, lock, looks,
	openEntry, setVisibility, showAll, startEntry, staysInHistory, storedTexts, tabTo, tagField, test,
} from "./app.ts";

const toolbar = (page: Page) => page.getByRole("toolbar", { name: m.format_title() });
const savePath = "**/api/entries/save";
const linkButton = (page: Page) => toolbar(page).getByRole("button", { name: m.format_link() });

async function open(openTab: () => Promise<Page>) {
	const page = await openTab();
	await createJournal(page);
	await startEntry(page);
	return page;
}

const everyFormat = [
	"# One", "## Two", "### Three", "#### Four", "**bold** *italic* ~~old~~ `code` [link](https://example.com) and a_very_long_word_".padEnd(200, "x"),
	"- a\n  - b\n- c", "1. a\n2. b", "- [ ] open\n- [x] done", "> quote", "```\ncode\n```", "***", "<b>HTML</b>", "| a | b |\n|---|---|\n| 1 | 2 |", "<div>\nblock\n</div>",
].join("\n\n");

for (const look of looks) {
	test.describe(`${look.language}, ${look.theme}`, () => {
		test.use({ settings: look });

		test("the entry view is easy to see, read and click in every state", async ({ openTab }) => {
			test.slow();
			const page = await openTab();
			await createJournal(page);
			const [red] = [await ask(page, "/api/entries/save", { entry: "a".repeat(32), session: "b".repeat(32), number: 1, date: "2026-12-24", text: everyFormat, newTags: ["Red", "A tag with a name of fifty characters, as they say"] })];
			await ask(page, "/api/tags/change", { id: red.tags[0], color: "red", emoji: "🦌" });
			await page.reload();
			await showAll(page);
			await expect(entries(page)).toHaveCount(1);
			await checkScreen(page);
			await openEntry(page, "One");
			await expect(page.getByText(m.entry_written({ date: "" }).replace(/\W+$/, ""))).toBeVisible();
			await checkScreen(page);

			await tagField(page).fill("n");
			await checkScreen(page);
			await page.keyboard.press("Escape");
			await click(page, m.format_link());
			await field(page, m.link_address()).fill("not an address");
			await page.keyboard.press("Enter");
			await expect(field(page, m.link_address())).toHaveAttribute("aria-invalid", "true");
			await checkScreen(page);
			await page.keyboard.press("Escape");
			await page.getByRole("heading", { level: 1 }).first().getByRole("button").click();
			await checkScreen(page);

			await page.route(savePath, (route) => route.fulfill({ status: 507, json: { error: "disk_full" } }));
			await editor(page).click();
			await page.keyboard.type("x");
			await expect(alert(page)).toBeVisible();
			await checkScreen(page);
			await goBack(page);
			await expect(page.getByRole("dialog")).toBeVisible();
			await checkScreen(page);
			await click(page, m.leave_stay());
			await page.unroute(savePath);
			await page.route(savePath, (route) => route.fulfill({ json: { revision: 0, outOfDate: true, kept: { entry: "a".repeat(32), pastVersion: "c".repeat(32) } } }));
			await expect(alert(page)).toContainText(m.out_of_date_version());
			await checkScreen(page);
		});
	});
}

test("an entry can be written, formatted, linked, dated and tagged by keyboard alone", async ({ openTab, browserName }) => {
	const page = await openTab();
	await createJournal(page);
	await addEntry(page, "Older", { newTags: ["Garden", "Reading"] });
	await page.reload();
	await expect(entries(page)).toHaveCount(1);
	await tabTo(page, page.getByRole("button", { name: m.entry_new() }).last());
	await page.keyboard.press("Enter");
	await expect(editor(page)).toBeFocused();
	await page.keyboard.type("Sunset over the ridge");

	// The toolbar is one stop, and the arrow keys move within it.
	await tabTo(page, toolbar(page).getByRole("button").first(), "Shift+Tab");
	for (let i = 0; i < 3; i++) await page.keyboard.press("ArrowRight");
	await expect(toolbar(page).getByRole("button", { name: m.format_bold() })).toBeFocused();
	await page.keyboard.press("Enter");
	await expect(editor(page)).toBeFocused();
	await page.keyboard.type(" was red");
	await page.keyboard.press("ControlOrMeta+b");
	await page.keyboard.type(". ");
	await expectSaved(page);
	expect(await storedTexts(page)).toEqual(["Older", "Sunset over the ridge **was red**. \n"]);

	await page.keyboard.press("ControlOrMeta+k");
	await page.keyboard.type("example.com/red");
	await page.keyboard.press("Enter");
	await expect(page.locator("dialog")).toHaveCount(0);
	await expect(editor(page)).toBeFocused();
	const link = editor(page).getByRole("link");
	await expect(link).toHaveAttribute("data-href", "https://example.com/red");
	await page.keyboard.press("ArrowLeft");
	await expect(linkButton(page)).toBeVisible();
	await page.keyboard.press("ControlOrMeta+k");
	await expect(field(page, m.link_address())).toHaveValue("https://example.com/red");
	const openLink = page.getByRole("link", { name: m.link_open() });
	await expect(openLink).toHaveAttribute("href", "https://example.com/red");
	await expect(openLink).toHaveAttribute("rel", "noopener noreferrer");
	if (browserName === "webkit" && process.platform === "win32") await openLink.focus(); // there, WebKit skips links, but no browser uses it
	else await tabTo(page, openLink);
	await tabTo(page, field(page, m.link_address()), "Shift+Tab");
	await field(page, m.link_address()).fill("me@example.com");
	await page.keyboard.press("Enter");
	await expect(link).toHaveAttribute("data-href", "mailto:me@example.com");
	await expect(page.locator("dialog")).toHaveCount(0);
	await page.keyboard.press("ControlOrMeta+k");
	await tabTo(page, page.getByRole("button", { name: m.link_remove() }));
	await page.keyboard.press("Enter");
	await expect(link).toHaveCount(0);
	await expect(page.locator("dialog")).toHaveCount(0);
	await expect(editor(page)).toContainText("https://example.com/red");

	// Escape leaves the text, and Tab too.
	await page.keyboard.press("Escape");
	await expect(editor(page)).not.toBeFocused();
	const date = page.getByRole("heading", { level: 1 }).first().getByRole("button");
	await tabTo(page, date);
	await page.keyboard.press("Enter");
	const dateField = page.getByLabel(m.entry_date(), { exact: true });
	await expect(dateField).toBeFocused();
	await dateField.fill("2026-02-28");
	await page.keyboard.press("Enter");
	await expect(date).toBeFocused();
	await expect(date).toContainText("Saturday, February 28, 2026");
	await expect(page.getByText(/^Written on /)).toBeVisible();

	await tabTo(page, tagField(page));
	await page.keyboard.type("garden");
	await page.keyboard.press("Enter");
	await page.keyboard.type("r");
	await page.keyboard.press("ArrowDown");
	await expect(page.getByRole("option", { selected: true })).toHaveText("Reading");
	await page.keyboard.press("Enter");
	await page.keyboard.type("Winter");
	await page.keyboard.press("Enter");
	const tags = page.getByRole("group", { name: m.tags() });
	await expect(tags.getByRole("button")).toHaveCount(3);
	await tabTo(page, page.getByRole("button", { name: m.tag_remove({ name: "Garden" }) }), "Shift+Tab");
	await page.keyboard.press("Enter");
	await expect(tagField(page)).toBeFocused();
	await expect(tags.getByRole("button")).toHaveCount(2);
	await expectSaved(page);
	const { tags: all } = await page.evaluate(async () => (await fetch("/api/tags", { headers: { Authorization: `Bearer ${sessionStorage.getItem("journal")}` } })).json());
	const entry = (await ask(page, "/api/day", { date: "2026-02-28" })).entries[0];
	expect(entry.tags.map((id: string) => all.find((tag: { id: string }) => tag.id === id).name).sort()).toEqual(["Reading", "Winter"]);
	expect(all).toHaveLength(3);

	await editor(page).focus();
	const boxes = editor(page).getByRole("checkbox");
	await page.keyboard.press("ControlOrMeta+Alt+9");
	await expect(boxes).toHaveCount(1);
	await page.keyboard.press("ControlOrMeta+Enter");
	await expect(boxes).toBeChecked();
	await page.keyboard.press("Tab");
	expect(await editor(page).evaluate((root) => root.contains(document.activeElement))).toBe(false);
});

test("typing Markdown formats the text, and every button does what it says", async ({ openTab }) => {
	const page = await openTab();
	await page.clock.install();
	await page.reload();
	await createJournal(page);
	await startEntry(page);
	const expectStored = async (text: string) => {
		await page.clock.runFor(1000);
		await expect.poll(() => storedTexts(page)).toEqual([text]);
	};
	const all = "ControlOrMeta+a";
	await page.keyboard.type("## Title\nSome *kind* of __text__\n- one\n[x] two\n\n\n---Last");
	await expectStored("## Title\n\nSome *kind* of __text__\n\n- one\n- [x] two\n\n***\n\nLast\n");
	for (const [name, expected] of [
		[m.format_heading_1(), "# Words\n"], [m.format_heading_2(), "## Words\n"], [m.format_heading_3(), "### Words\n"], [m.format_bold(), "**Words**\n"],
		[m.format_italic(), "*Words*\n"], [m.format_strikethrough(), "~~Words~~\n"], [m.format_code(), "`Words`\n"], [m.format_bullet_list(), "- Words\n"],
		[m.format_ordered_list(), "1. Words\n"], [m.format_task_list(), "- [ ] Words\n"], [m.format_quote(), "> Words\n"],
		[m.format_code_block(), "```\nWords\n```\n"],
	] as const) {
		await page.keyboard.press(all);
		await page.keyboard.press("Backspace");
		await page.keyboard.press("Backspace");
		await page.keyboard.type("Words");
		await page.keyboard.press(all);
		const button = toolbar(page).getByRole("button", { name, exact: true });
		await button.click();
		await expect(button).toHaveAttribute("aria-pressed", "true");
		await expect(editor(page)).toBeFocused();
		await expectStored(expected);
		await page.keyboard.press(all);
		await button.click();
		await expect(button).toHaveAttribute("aria-pressed", "false");
		await expectStored("Words\n");
	}
	await click(page, m.format_divider());
	await page.keyboard.type("More ");
	await expectStored("Words\n\n***\n\nMore \n");
	await click(page, m.format_bold());
	await click(page, m.format_italic());
	await page.keyboard.type("words");
	await expectStored("Words\n\n***\n\nMore ***words***\n");
	await page.keyboard.press(all);
	await page.keyboard.press("ControlOrMeta+Alt+7");
	await expect(editor(page).getByRole("listitem")).toHaveCount(2);
});

test("empty lines and blocks are not saved as content", async ({ openTab }) => {
	const page = await open(openTab);
	for (const name of [m.format_heading_1(), m.format_bullet_list(), m.format_quote(), m.format_task_list()]) {
		await click(page, name);
		await page.keyboard.type(" ");
		await page.keyboard.press("Shift+Enter");
	}
	await bring(page, "paste", { text: "  \n\n\t\n" });
	await page.waitForTimeout(1500);
	expect(await storedTexts(page)).toEqual([]);
	await goBack(page);
	await startEntry(page);
	await page.keyboard.type("One\n\n\n\nTwo\n\n");
	await expectSaved(page);
	expect(await storedTexts(page)).toEqual(["One\n\nTwo\n"]);
});

/** The text with its line breaks, as the writer sees it. */
const linesIn = (text: Locator) =>
	text.evaluate((root) => {
		const textOf = (node: Node): string =>
			node.nodeName === "BR" ? ((node as Element).className ? "" : "\n") : (node.nodeValue ?? [...node.childNodes].map(textOf).join(""));
		return [...root.children].map(textOf).join("\n\n");
	});

const plainTexts: Record<string, string> = {
	"symbols inside words": "  5*3*2 = 30, snake_case_name, __init__, ~~x~~ and C:\\_new\\*x on \\\\server\\share",
	"lines that look like headings, lists and quotes": "# not a heading\n1. not a list\n- 2\n+ 3\n* 4\n1. 5\n2) 6\n> 7\n[ ] 8\n- [x] 9",
	"a table": "| a | b |\n|---|---|\n| 1 | 2 |",
	"brackets that look like links": "[1](https://example.com/) [2](javascript:x) ![3](https://tracker.example/x.png) <me@example.com> [4]\n\n[4]: https://example.com/",
	"several paragraphs": "Dear Ana,\n\nline one\nline two\n\n\n\nafter three empty lines",
	"spaces and tabs": "one\n    indented\n\ttab\ntwo  spaces  \nend",
	"white space at the end of paragraphs": "one \n\ntwo\t \n\n   \n\n\t\n\nthree  \n  \n\n",
	"HTML, code and dividers": "<b>x</b> &amp; &lt;\n```\ncode `x`\n```\n***\nTitle\n=====\nend\\",
};

for (const [name, text] of Object.entries(plainTexts)) {
	test(`plain text with ${name} keeps every character`, async ({ openTab }) => {
		const page = await open(openTab);
		const shown = entries(page).locator(".text:not(.raw)");
		const ways: Record<string, () => Promise<void>> = {
			paste: () => bring(page, "paste", { text: text.replaceAll("\n", "\r\n") }),
			"paste with Shift": async () => {
				await page.keyboard.down("Shift");
				await bring(page, "paste", { text, html: "<b>formatted</b>" });
				await page.keyboard.up("Shift");
			},
			"paste from VS Code": () => bring(page, "paste", { text, html: "<div>formatted</div>", code: { mode: "plaintext" } }),
			drop: () => bring(page, "drop", { text }),
		};
		for (const [way, bringText] of Object.entries(ways)) {
			await bringText();
			expect(await linesIn(editor(page)), way).toBe(text);
			await expectSaved(page);
			await goBack(page);
			await expect(shown).toHaveCount(1);
			expect(await linesIn(shown), way).toBe(text);
			await entries(page).getByRole("button").click();
			await expect(editor(page)).toBeVisible();
			expect(await linesIn(editor(page)), way).toBe(text);
			await click(page, m.entry_delete());
			await expectOpen(page);
			await startEntry(page);
		}
	});
}

test("pasted plain text fits into the text around it", async ({ openTab }) => {
	const page = await open(openTab);
	for (const [before, text, stored] of [
		["Before  after", "*one*\ntwo", "Before \\*one\\*\\\ntwo! after\n"],
		["### Title  end", "*one*\ntwo", "### Title \\*one\\*\n\ntwo! end\n"],
		["### Title  end", "one\n\n\n\ntwo\nthree", "### Title one\n\n\\\n\\\ntwo\\\nthree! end\n"],
		["- item  end", "- one\n\ntwo", "- item - one\n\n  two! end\n"],
		["``` code  end", "*one*\n\n# two", "```\ncode *one*\n\n# two! end\n```\n"],
	] as const) {
		await page.keyboard.type(before);
		for (let i = 0; i < (before.endsWith("after") ? 6 : 4); i++) await page.keyboard.press("ArrowLeft");
		await page.waitForTimeout(100); // the editor reads the cursor position a moment later
		await bring(page, "paste", { text });
		await page.keyboard.type("!");
		await expectSaved(page);
		expect(await storedTexts(page)).toEqual([stored]);
		await click(page, m.entry_delete());
		await expectOpen(page);
		await startEntry(page);
	}
});

test("white space at the end of a paragraph is stored as character references only if it was pasted", async ({ openTab }) => {
	const page = await open(openTab);
	await bring(page, "paste", { text: "*one*  \n\ntwo\t\n" });
	await expectSaved(page);
	expect(await storedTexts(page)).toEqual(["\\*one\\*&#x20;&#x20;\n\ntwo&#x9;&#xA;\n"]);
	await goBack(page);
	await openEntry(page, "one");
	await editor(page).focus();
	await page.keyboard.press("ControlOrMeta+a");
	await page.keyboard.press("ArrowLeft");
	await page.keyboard.type("So ");
	await expect.poll(() => storedTexts(page)).toEqual(["So \\*one\\*&#x20;&#x20;\n\ntwo&#x9;&#xA;\n"]);
	await page.keyboard.press("ControlOrMeta+a");
	await page.keyboard.press("ArrowRight");
	await page.keyboard.type("three  ");
	await expect.poll(() => storedTexts(page)).toEqual(["So \\*one\\*&#x20;&#x20;\n\ntwo\t\\\nthree  \n"]);
});

const webPage = `<meta charset="utf-8"><h1 id="session" onclick="x()">Title</h1><script>window.ran = 1</script><style>p { color: red }</style>
	<p style="background: url(https://tracker.example/style.png)">Hello <span style="color: red; font-weight:700">bold</span> <img src="https://tracker.example/1.png" srcset="https://tracker.example/2.png 2x" onerror="window.ran = 1" alt="cat">
	<a href="https://example.com/page">good</a> <a href="javascript:window.ran=1">bad</a> <a href="/relative">relative</a> <a href="file:///etc/passwd">file</a>
	<a href=" java&#10;script:alert(1)">odd</a> <a href="data:text/html,x">data</a> <a href="mailto:me@example.com">mail</a></p>
	<iframe src="https://tracker.example/frame"></iframe><video src="https://tracker.example/v.mp4" poster="https://tracker.example/v.png"></video>
	<svg><image href="https://tracker.example/svg.png"/></svg><link rel="stylesheet" href="https://tracker.example/a.css"><object data="https://tracker.example/o"></object>
	<table><tr><td>cell 1</td><td>cell 2</td></tr><tr><td>row 2</td></tr></table><ul><li><input type="checkbox" checked> task</li></ul>`;
const webText = "Hello **bold** [good](https://example.com/page) bad relative file odd data [mail](mailto:me@example.com)";

for (const kind of ["paste", "drop"] as const) {
	test(`what a writer ${kind}s cannot contact a server, run a script or become a dangerous link`, async ({ openTab }) => {
		const page = await open(openTab);
		const outside: string[] = [];
		const origin = new URL(page.url()).origin;
		page.context().on("request", (request) => request.url().startsWith(origin) || outside.push(request.url()));
		await page.keyboard.type("Start [typed](javascript:x)");
		await bring(page, kind, { html: webPage, text: "ignored" });
		await expectSaved(page);
		const [text] = await storedTexts(page);
		expect(text!.replaceAll(/\s+/g, " ")).toContain(webText);
		expect(text).toContain("- [x] task");
		expect(text).toMatch(/cell 1 cell 2 \\\nrow 2/);
		expect(text).toContain("Start \\[typed]\\(javascript:x)"); // only text, not a link
		expect(text).not.toMatch(/tracker|javascript:(?!x)|passwd|cat|ran/);
		await page.keyboard.press("ControlOrMeta+z");
		await page.keyboard.press("ControlOrMeta+Shift+z");
		await page.keyboard.type(".");
		await expectSaved(page);

		// Nothing in plain text is formatted.
		await goBack(page);
		await startEntry(page);
		await bring(page, kind, { text: "# Plain\n\n- *item*\n\n![cat](https://tracker.example/3.png) [bad](javascript:alert(1)) [ref] <b>tag</b> <file:///x>\n\n[ref]: vbscript:x\n\n<div>\nblock</div>" });
		await expectSaved(page);
		await expect(editor(page).locator("a, h1, ul, em")).toHaveCount(0);
		for (const visible of ["# Plain", "- *item*", "![cat](https://tracker.example/3.png)", "[bad](javascript:alert(1))", "<b>tag</b>", "[ref]: vbscript:x", "<div>"]) await expect(editor(page)).toContainText(visible);

		await page.keyboard.press("ControlOrMeta+a");
		for (const useless of [{ html: '<img src="https://tracker.example/4.png">' }, { picture: true }]) {
			await bring(page, kind, useless);
		}
		await expect(editor(page).getByText("a.gif")).toBeVisible();
		await expect(editor(page)).toContainText("Plain");
		expect(await page.evaluate(() => (window as any).ran)).toBeUndefined();
		await expect(editor(page).locator(":is([style], img:not([class^=ProseMirror]), iframe, video, svg, object, link, style, script):not(.image *)")).toHaveCount(0);
		expect(outside).toEqual([]);
	});
}

test("text that was copied from an entry comes back with its formatting", async ({ openTab }) => {
	const page = await open(openTab);
	await page.keyboard.type("# Title\nSome **bold** text");
	await page.keyboard.press("ControlOrMeta+a");
	const copied = await editor(page).evaluate((root) => {
		const data = new DataTransfer();
		const event = new ClipboardEvent("copy", { bubbles: true, cancelable: true });
		Object.defineProperty(event, "clipboardData", { value: data });
		root.dispatchEvent(event);
		return { html: data.getData("text/html"), text: data.getData("text/plain") };
	});
	expect(copied.text.trim()).toBe("# Title\n\nSome **bold** text");
	await expectSaved(page);
	await goBack(page);
	await startEntry(page);
	await bring(page, "paste", copied);
	await expectSaved(page);
	expect((await storedTexts(page)).map((text) => text.trim())).toEqual(Array(2).fill("# Title\n\nSome **bold** text"));
});

test("a name that cannot be a tag is explained, and does not hold back the text", async ({ openTab }) => {
	const page = await open(openTab);
	await page.keyboard.type("Words");
	const name = "x".repeat(51);
	await tagField(page).fill(name);
	await page.keyboard.press("Enter");
	await expect(alert(page)).toHaveText(m.error_tag_name_too_long());
	await expect(tagField(page)).toHaveValue(name);
	await expectSaved(page);
	expect(await storedTexts(page)).toEqual(["Words\n"]);
	await tagField(page).fill("fine");
	await expect(alert(page)).toHaveCount(0);
	await page.keyboard.press("Enter");
	await expect(page.getByRole("button", { name: m.tag_remove({ name: "fine" }) })).toBeVisible();
	await expectSaved(page);
	// If "fine" was really made, "FINE" is the same tag, so there is nothing to offer.
	await tagField(page).fill("FINE");
	await expect(page.getByRole("option")).toHaveCount(0);
});

const tagsOf = (page: Page) => page.getByRole("group", { name: m.tags() }).getByRole("button");

test("a tag name that was typed but not confirmed is added when its field loses the focus", async ({ openTab }) => {
	const page = await openTab();
	await createJournal(page);
	await addEntry(page, "Older", { newTags: ["Garden", "Reading"] });
	await page.reload();
	await startEntry(page);
	await tagField(page).fill("Family");
	await page.keyboard.press("Tab");
	await expect(tagsOf(page)).toHaveAccessibleName(m.tag_remove({ name: "Family" }));
	await tagField(page).fill(" garden");
	await editor(page).click();
	await expect(tagsOf(page)).toHaveCount(2);
	await expect(tagField(page)).toHaveValue("");

	// A click on a suggestion chooses only that one.
	await tagField(page).fill("rea");
	await page.getByRole("option", { name: "Reading" }).click();
	await expect(tagsOf(page)).toHaveCount(3);
	await page.getByRole("button", { name: m.tag_remove({ name: "Garden" }) }).click();
	await tagField(page).fill("gar");
	await page.keyboard.press("ArrowDown");
	await page.keyboard.press("Tab");
	await expect(tagsOf(page)).toHaveCount(3);

	// After Escape, nothing is added until the writer types again.
	await tagField(page).fill("Nothing");
	await page.keyboard.press("Escape");
	await page.keyboard.press("Tab");
	await expect(tagField(page)).toHaveValue("Nothing");
	await tagField(page).focus();
	await page.keyboard.press("Escape");
	await expect(tagField(page)).toHaveValue("");
	await page.keyboard.press("Tab");
	// When the writer looks at another window, the field gets the focus back later.
	await tagField(page).fill("Half");
	await tagField(page).evaluate((input) => input.dispatchEvent(new FocusEvent("blur")));
	await expect(tagField(page)).toHaveValue("Half");
	await tagField(page).fill("");
	await expectSaved(page);
	await expect(tagsOf(page)).toHaveCount(3);
	expect((await allTags(page)).tags.map(({ name }) => name).sort()).toEqual(["Family", "Garden", "Reading"]);
});

test("a writer who leaves right after typing a name that cannot be a tag learns why", async ({ openTab }) => {
	const page = await open(openTab);
	await page.keyboard.type("Words");
	await tagField(page).fill("x".repeat(51));
	await staysInHistory(page, async () => {
		await page.evaluate(() => history.back());
		await expect(alert(page)).toHaveText(m.error_tag_name_too_long());
	});
	await goBack(page);
	await expectOpen(page);
	expect(await storedTexts(page)).toEqual(["Words\n"]);
});

test("a tag name is not cut off while an input method composes it", async ({ openTab, browserName }) => {
	test.skip(browserName !== "chromium", "only Chromium lets a test use an input method");
	const page = await open(openTab);
	const session = await page.context().newCDPSession(page);
	await page.keyboard.type("Words");
	await tagField(page).focus();
	for (const text of ["n", "に", "にほ", "にほん"]) {
		await session.send("Input.imeSetComposition", { text, selectionStart: text.length, selectionEnd: text.length });
		await page.waitForTimeout(600);
	}
	await expectSaved(page);
	await expect(tagsOf(page)).toHaveCount(0);
	await editor(page).click();
	await expect(tagsOf(page)).toHaveAccessibleName(m.tag_remove({ name: "にほん" }));
	await expectSaved(page);
	expect((await allTags(page)).tags.map(({ name }) => name)).toEqual(["にほん"]);
});

test("a save does not disturb a character that is still being composed", async ({ openTab }) => {
	const page = await open(openTab);
	await page.keyboard.type("Today ");
	await expectSaved(page);
	await editor(page).evaluate((root) => {
		const text = root.querySelector("p")!.firstChild as globalThis.Text;
		Object.assign(window, { composed: text });
		root.dispatchEvent(new CompositionEvent("compositionstart", { bubbles: true }));
		text.appendData("に");
		getSelection()!.collapse(text, text.length);
		root.dispatchEvent(new CompositionEvent("compositionupdate", { data: "に", bubbles: true }));
	});
	await page.waitForTimeout(1500);
	await setVisibility(page, "hidden");
	await setVisibility(page, "visible");
	await page.waitForTimeout(1500);
	const state = await editor(page).evaluate((root) => {
		const { composed } = window as unknown as { composed: globalThis.Text };
		return { isSame: root.querySelector("p")!.firstChild === composed, text: composed.data, focus: document.activeElement === root, cursor: getSelection()!.anchorNode === composed };
	});
	expect(state).toEqual({ isSame: true, text: expect.stringMatching(/^Today\s+に$/), focus: true, cursor: true });
	await editor(page).evaluate((root) => {
		const { composed } = window as unknown as { composed: globalThis.Text };
		composed.replaceData(composed.length - 1, 1, "日記");
		getSelection()!.collapse(composed, composed.length);
		root.dispatchEvent(new CompositionEvent("compositionend", { data: "日記", bubbles: true }));
	});
	await expectSaved(page);
	await expect.poll(async () => (await storedTexts(page))[0]).toMatch(/^Today\s+日記\n$/);
});

test("a link stays a link when the browser changes its text by itself", async ({ openTab }) => {
	const page = await openTab();
	await createJournal(page);
	const link = '[some link](https://example.com/ "Title")';
	await addEntry(page, `Before ${link} after`);
	await page.reload();
	await openEntry(page, "Before");
	await editor(page).evaluate((root) => {
		const link = root.querySelector("a")!;
		root.focus();
		getSelection()!.collapse(link.firstChild, 4);
		// The new link is unknown to the editor, as after an input method or a spelling correction.
		link.replaceWith(Object.assign(link.cloneNode(true), { textContent: "some new link" }));
	});
	await expectSaved(page);
	await expect.poll(() => storedTexts(page)).toEqual([`Before ${link.replace("some", "some new")} after\n`]);
});

test("a link stays a link when an input method composes text in it", async ({ openTab, browserName }) => {
	test.skip(browserName !== "chromium", "only Chromium lets a test use an input method");
	const page = await openTab();
	await createJournal(page);
	await addEntry(page, "Before [some link](https://example.com/) after");
	await page.reload();
	await openEntry(page, "Before");
	await editor(page).focus();
	await editor(page).evaluate((root) => getSelection()!.collapse(root.querySelector("a")!.firstChild, 4));
	const session = await page.context().newCDPSession(page);
	await session.send("Input.imeSetComposition", { text: "´", selectionStart: 1, selectionEnd: 1 });
	await page.waitForTimeout(200);
	await session.send("Input.insertText", { text: "é" });
	await expect.poll(() => storedTexts(page)).toEqual(["Before [someé link](https://example.com/) after\n"]);
});

test("a real input method can compose text while the entry is saved", async ({ openTab, browserName }) => {
	test.skip(browserName !== "chromium", "only Chromium lets a test use an input method");
	const page = await open(openTab);
	const session = await page.context().newCDPSession(page);
	await page.keyboard.type("- ");
	for (const text of ["n", "に", "にh", "にほ", "にほん"]) {
		await session.send("Input.imeSetComposition", { text, selectionStart: text.length, selectionEnd: text.length });
		await page.waitForTimeout(700);
	}
	await expect(editor(page)).toHaveText("にほん");
	await session.send("Input.insertText", { text: "日本" });
	await expectSaved(page);
	expect(await storedTexts(page)).toEqual(["- 日本\n"]);
});

test("the browser remembers nothing of an entry", async ({ openTab }) => {
	const page = await open(openTab);
	await page.keyboard.type("Secretword");
	await tagField(page).fill("Secrettag");
	await page.keyboard.press("Enter");
	await tagField(page).fill("Secretunfinished");
	await expectSaved(page);
	await page.keyboard.press("Escape");
	await click(page, m.format_link());
	await field(page, m.link_address()).fill("Secretaddress");
	const checkFields = async () => {
		for (const input of await page.locator("input, textarea").all()) await expect(input).toHaveAttribute("autocomplete", "off");
	};
	await checkFields();
	await page.keyboard.press("Escape");
	await page.getByRole("heading", { level: 1 }).first().getByRole("button").click();
	await checkFields();
	const kept = await page.evaluate(async () => JSON.stringify([
		location.href, document.title, typeof history.state, history.length, { ...localStorage }, { ...sessionStorage }, document.cookie,
		(await indexedDB.databases()).length, (await caches.keys()).length, (await navigator.serviceWorker.getRegistrations()).length,
	]));
	expect(kept).not.toMatch(/secret(word|tag|unfinished|address)|2026-/i);
	expect(kept).toMatch(/,0,0,0\]$/);
	await expect(editor(page)).toHaveAttribute("spellcheck", "false");
	await lock(page);
	await expectLocked(page);
	expect(await page.content()).not.toMatch(/secret(word|tag|unfinished|address)/i);
});

test("every paragraph finds its own direction", async ({ openTab }) => {
	const page = await openTab();
	await createJournal(page);
	await addEntry(page, "English text\n\nاليوم كان جميلاً\n\n- עברית");
	await page.reload();
	await openEntry(page, "English text");
	const gaps = await editor(page).locator("p").evaluateAll((paragraphs) =>
		paragraphs.map((paragraph) => {
			const range = document.createRange();
			range.selectNodeContents(paragraph);
			const [text, box] = [range.getBoundingClientRect(), paragraph.getBoundingClientRect()];
			return text.left - box.left < box.right - text.right ? "left" : "right";
		}),
	);
	expect(gaps).toEqual(["left", "right", "right"]);
});

test("a task can be finished with the mouse, and the next one starts unfinished", async ({ openTab }) => {
	const page = await open(openTab);
	await page.keyboard.type("- [ ] first");
	const boxes = editor(page).getByRole("checkbox");
	await boxes.first().click();
	await expect(boxes.first()).toBeChecked();
	await expect(editor(page)).toBeFocused();
	await page.keyboard.press("End");
	await page.keyboard.type("\nsecond");
	await expectSaved(page);
	expect(await storedTexts(page)).toEqual(["- [x] first\n- [ ] second\n"]);
});

test("a deleted entry can still be restored with its last words", async ({ openTab }) => {
	const page = await open(openTab);
	await page.keyboard.type("Last words");
	await click(page, m.entry_delete());
	await expectOpen(page);
	await expect(entries(page)).toHaveCount(0);
	expect((await ask(page, "/api/recently-deleted")).entries[0].firstLine).toBe("Last words");
	await startEntry(page);
	await click(page, m.entry_delete());
	await expectOpen(page);
	expect((await ask(page, "/api/recently-deleted")).total).toBe(1);
});

test("the day of a new entry is the writer's day", async ({ openTab }) => {
	const page = await openTab();
	await page.clock.install({ time: new Date("2026-12-31T23:30:00Z") });
	await page.reload();
	await createJournal(page);
	await startEntry(page);
	await expect(page.getByRole("heading", { level: 1 }).first()).toContainText("Thursday, December 31, 2026");
});
