import type { Page } from "@playwright/test";
import { m } from "../src/paraglide/messages.js";
import {
	addAttachment, addEntry, ask, checkScreen, click, createJournal, editor, entries, expect, expectLocked, expectOpen, goBack, lock, looks, openEntry,
	recordRequests, setVisibility, sidebar, tagNamed, test, unlock,
} from "./app.ts";

const list = "**/api/entries/list";
const field = (page: Page) => page.getByRole("combobox", { name: m.search(), exact: true });
const offered = (page: Page) => page.getByRole("search").getByRole("option");
const marked = (page: Page) => entries(page).locator("mark");
const title = (page: Page) => page.getByRole("main").getByRole("heading", { level: 1 }).first();
const announced = (page: Page) => page.getByRole("main").locator("header").getByRole("status");
const filter = (page: Page, name: string) => page.getByRole("main").getByRole("button", { name: m.tag_remove({ name }) }).first();

async function open(openTab: () => Promise<Page>) {
	const page = await openTab();
	await createJournal(page);
	return page;
}

for (const look of looks) {
	test.describe(`${look.language}, ${look.theme}`, () => {
		test.use({ settings: look });

		test("the search is easy to see, read and click in every state", async ({ openTab }) => {
			test.slow();
			const page = await open(openTab);
			const photo = await addAttachment(page, "running shoes.pdf", "%PDF-1.7 ");
			await addEntry(page, `Ran home\n\n${"Some words before it. ".repeat(20)}Then I was running again.`, { newTags: ["Running", "Rural"], addAttachments: [photo] });
			await page.reload();
			// The field is elsewhere in a narrow window, and the offered tags disappear when it moves.
			await page.setViewportSize({ width: 320, height: 700 });
			await expect(sidebar(page)).toHaveCount(0);
			await field(page).fill("ru");
			await expect(offered(page)).toHaveCount(2);
			await page.keyboard.press("ArrowDown");
			await checkScreen(page);
			await expect(offered(page).first()).toHaveAttribute("aria-selected", "true");
			await page.setViewportSize({ width: 1280, height: 720 });
			await expect(sidebar(page)).toBeVisible();
			await field(page).fill("running");
			await expect(marked(page)).toHaveText(["running", "running"]);
			await field(page).fill("ran running");
			await expect(marked(page).first()).toHaveText("Ran");
			await checkScreen(page);
			const maps = [];
			for (let i = 1; i <= 5; i++) maps.push(await addAttachment(page, `map ${i}.pdf`, "%PDF-1.7 "));
			await addEntry(page, "", { addAttachments: maps });
			await field(page).fill("ma");
			await expect(marked(page)).toHaveText(["map", "map", "map"]);
			await expect(entries(page).getByRole("button")).toHaveAccessibleDescription(`map 1.pdf map 2.pdf map 3.pdf ${m.search_other_names({ number: 2 })}`);
			await checkScreen(page);
			await field(page).fill("ran rural");
			await page.keyboard.press("ArrowDown");
			await page.keyboard.press("Enter");
			await expect(filter(page, "Rural")).toBeVisible();
			await field(page).fill("nowhere");
			await expect(page.getByRole("button", { name: m.search_unfiltered() })).toBeVisible();
			await checkScreen(page);
			await click(page, m.search_unfiltered());
			await expect(page.getByText(m.search_empty())).toBeVisible();
			await checkScreen(page);
		});
	});
}

test("only the newest text counts, and a screen reader hears the number once typing stops", async ({ openTab, browserName }) => {
	const page = await open(openTab);
	for (const [text, date] of [["Lake", "2026-12-01"], ["Lamp", "2026-12-01"], ["Land", "2026-12-03"], ["日本", "2026-12-04"], ["한국", "2026-12-05"]] as const) await addEntry(page, text, { date });
	await field(page).fill("la");
	await expect(entries(page)).toHaveText([/Land/, /Lake/, /Lamp/]);
	await expect(announced(page)).toHaveText(m.entries_on_days({ entries: 3, days: 2 }));
	await announced(page).evaluate((status) => {
		const heard: string[] = [];
		Object.assign(window, { heard });
		new MutationObserver(() => status.textContent && heard.push(status.textContent)).observe(status, { childList: true, characterData: true, subtree: true });
	});

	const release: (() => void)[] = [];
	await page.route(list, async (route) => {
		if (route.request().postDataJSON().text !== "lak") return route.continue();
		await new Promise<void>((resolve) => release.push(resolve));
		await route.continue().catch(() => {}); // the page has given it up
	});
	await page.keyboard.press("End");
	await page.keyboard.type("k");
	await expect.poll(() => release.length).toBe(1);
	await expect(entries(page)).toHaveCount(3); // what was found before stays until then
	await page.keyboard.press("Backspace");
	await page.keyboard.type("n");
	await expect(entries(page)).toHaveText([/Land/]);
	release[0]!();
	await page.keyboard.press("Backspace");
	await page.keyboard.type("m");
	await expect(entries(page)).toHaveText([/Lamp/]);
	await expect(announced(page)).toHaveText(m.entries_on_days({ entries: 1, days: 1 }));
	await expect(field(page)).toBeFocused();
	expect(await page.evaluate(() => (window as any).heard)).toEqual([m.entries_on_days({ entries: 1, days: 1 })]);

	await page.keyboard.type("x");
	await expect(announced(page)).toHaveText(m.entries_none());

	if (browserName !== "chromium") return; // only Chromium lets a test use an input method
	const requests = recordRequests(page, "/api/entries/list");
	const session = await page.context().newCDPSession(page);
	await field(page).fill("");
	await expect(entries(page)).toHaveCount(5);
	for (const text of ["n", "に", "にh", "にほ"]) await session.send("Input.imeSetComposition", { text, selectionStart: text.length, selectionEnd: text.length });
	await expect(field(page)).toHaveValue("にほ");
	await session.send("Input.insertText", { text: "日本" });
	await expect(marked(page)).toHaveText(["日本"]);
	expect(requests.map((body) => JSON.parse(body!).text)).toEqual(["", "日本"]);
	await field(page).fill("");
	await session.send("Input.imeSetComposition", { text: "한", selectionStart: 1, selectionEnd: 1 });
	await expect(marked(page)).toHaveText(["한"]);
});

test("the keyboard leads to the field, to the results and back, and the browser learns nothing", async ({ openTab }) => {
	const page = await open(openTab);
	const text = (i: number) => `Secretword ${i}\n\n${"More. ".repeat(100)}`;
	for (let i = 10; i < 40; i++) await addEntry(page, text(i), { date: `2026-11-${i % 30 < 9 ? "0" : ""}${(i % 30) + 1}` });
	await page.reload();
	await expect(title(page)).toBeFocused();
	await page.keyboard.press("/");
	await expect(field(page)).toBeFocused();
	await expect(field(page)).toHaveValue("");
	await page.keyboard.type("secretword/");
	await expect(field(page)).toHaveValue("secretword/");
	await expect(entries(page)).toHaveCount(30);
	await page.keyboard.press("Enter");
	await expect(entries(page).first().getByRole("button")).toBeFocused();

	const result = entries(page).filter({ hasText: "Secretword 25" });
	await result.scrollIntoViewIfNeeded();
	const before = await result.boundingBox();
	await openEntry(page, "Secretword 25");
	await expect(field(page)).toHaveValue("secretword/");
	await expect(page.getByRole("button", { name: m.back_to({ place: m.search_title() }) })).toBeVisible();
	await goBack(page);
	await expect(result.getByRole("button")).toBeFocused();
	expect((await result.boundingBox())!.y).toBeCloseTo(before!.y, 0);
	await expect(field(page)).toHaveValue("secretword/");
	expect(await page.evaluate(() => [location.href, document.title, history.state, localStorage.length])).toEqual([expect.not.stringMatching(/secret/i), "Deer Dairy", expect.any(Number), 0]);

	await page.keyboard.press("/");
	await page.keyboard.press("Escape");
	await expect(title(page)).toHaveText(m.range_all());
	await expect(field(page)).toHaveValue("");
	await expect(field(page)).toBeFocused();
	await page.keyboard.press("Escape");
	await expect(title(page)).toBeFocused();

	await page.setViewportSize({ width: 320, height: 600 });
	await click(page, m.sidebar_show());
	await page.getByRole("dialog").getByRole("button", { name: m.settings() }).click();
	await page.keyboard.press("/");
	await expect(field(page)).toBeFocused();
	await page.keyboard.type("secretword");
	await expect(entries(page)).toHaveCount(30);
	await lock(page);
	await expectLocked(page);
	await unlock(page);
	await expect(field(page)).toHaveValue("");
	expect(await page.content()).not.toMatch(/secretword/i);
});

test("tags and a date range narrow the results together, until they are removed or gone", async ({ openTab }) => {
	const page = await open(openTab);
	await addEntry(page, "Lake one", { date: "2026-12-01", newTags: ["Summer holiday", "Water"] });
	await addEntry(page, "Lake two", { date: "2026-11-02", newTags: ["Summer holiday", "Water"] });
	await addEntry(page, "Lake three", { date: "2026-12-03", newTags: ["Summer holiday"] });
	await addEntry(page, "Lake four", { date: "2026-12-04", newTags: ["Water"] });
	await page.reload();
	await field(page).fill("lake SUMMER h");
	await expect(offered(page)).toHaveText(["Summer holiday"]);
	await offered(page).click();
	await expect(field(page)).toHaveValue("lake ");
	await expect(field(page)).toBeFocused();
	await expect(entries(page)).toHaveCount(3);
	await page.keyboard.type("water");
	for (const key of ["ArrowDown", "Enter"]) await page.keyboard.press(key);
	await expect(entries(page)).toHaveText([/Lake one/, /Lake two/]);
	await expect(sidebar(page).getByRole("button", { pressed: true })).toHaveText([/Summer holiday/, /Water/]);
	await page.getByLabel(m.range_from(), { exact: true }).fill("2026-12-01");
	await expect(entries(page)).toHaveText([/Lake one/]);
	await expect(title(page)).toHaveText(m.search_title());

	await filter(page, "Water").click();
	await expect(entries(page)).toHaveText([/Lake three/, /Lake one/]);
	await expect(title(page)).toBeFocused();
	await ask(page, "/api/tags/delete", { id: await tagNamed(page, "Summer holiday") });
	await setVisibility(page, "hidden");
	await setVisibility(page, "visible");
	await expect(entries(page)).toHaveText([/Lake four/, /Lake three/, /Lake one/]);
	await field(page).fill("?!");
	await expect(title(page)).toHaveText(m.range_since({ date: "December 1, 2026" }));
	await expect(entries(page)).toHaveCount(3);
	await expect(marked(page)).toHaveCount(0);
});

test("a search says that it is not ready yet, and shows the results as soon as it is", async ({ openTab }) => {
	const page = await open(openTab);
	await addEntry(page, "Lake");
	// The page must not learn from the stream that the journal can be searched.
	await page.addInitScript(() => {
		const original = window.fetch;
		window.fetch = async (path, options) => {
			const response = await original(path, options);
			if (path !== "/api/events") return response;
			const { readable, writable } = new TransformStream<Uint8Array, Uint8Array>({
				transform(chunk, controller) {
					const lines = new TextDecoder().decode(chunk).split(/(?<=\n)/).filter((line) => !line.includes("searchable"));
					if (lines.length) controller.enqueue(new TextEncoder().encode(lines.join("")));
				},
			});
			response.body!.pipeTo(writable).catch(() => {});
			return new Response(readable, response);
		};
	});
	await page.reload();
	await expectOpen(page);
	await expect(entries(page)).toHaveCount(1);
	let isReady = false;
	await page.route(list, async (route) => {
		if (isReady) return route.continue();
		await new Promise((resolve) => setTimeout(resolve, 300));
		await route.fulfill({ status: 503, json: { error: "not_searchable" } }).catch(() => {});
	});
	await field(page).fill("lake");
	await expect(page.getByRole("main").getByText(m.search_preparing(), { exact: true }).last()).toBeVisible();
	await expect(announced(page)).toHaveText(m.search_preparing());
	await expect(entries(page)).toHaveCount(0);
	await expect(page.getByRole("alert").filter({ hasText: /\S/ })).toHaveCount(0);
	await page.keyboard.press("Enter");
	isReady = true;
	await expect(marked(page)).toHaveText(["Lake"]);
	await expect(entries(page).getByRole("button")).toBeFocused();
	await expect(announced(page)).toHaveText(m.entries_on_days({ entries: 1, days: 1 }));
	await openEntry(page, "Lake");
	await expect(editor(page)).toHaveText("Lake");
});
