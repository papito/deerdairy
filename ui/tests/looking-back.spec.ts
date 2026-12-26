import type { Page } from "@playwright/test";
import { day } from "../src/dates.ts";
import { m } from "../src/paraglide/messages.js";
import {
	addEntry, alert, allTags, answerOf, ask, checkScreen, click, createJournal, editor, entries, expect, expectOpen, expectSaved, goBack, holdNextSave, looks, newId, openEntry,
	recordRequests, sidebar, startEntry, storedTexts, tabTo, tagField, tagNamed, test, today, unlock,
} from "./app.ts";

const main = (page: Page) => page.getByRole("main");
const title = (page: Page) => main(page).getByRole("heading", { level: 1 }).first();
const dialog = (page: Page) => page.getByRole("dialog");
const noDialog = (page: Page) => expect(page.locator("dialog")).toHaveCount(0);
const confirm = (page: Page, name: string) => dialog(page).getByRole("button", { name, exact: true }).click();
/** A button that belongs to one entry, tag or past version. */
const on = (page: Page, action: string, name: string) => main(page).getByRole("button", { name: m.action_on({ action, name }) });
const deletedTags = (page: Page) => main(page).locator("section li");
const versions = (page: Page) => main(page).locator("details li");
const openVersions = (page: Page) => main(page).locator("details summary").click();

async function showDeleted(page: Page) {
	await click(page, m.deleted_title());
	await expect(title(page)).toHaveText(m.deleted_title());
}

/** Changes an entry in an editing session of its own, which makes a past version. */
async function rewrite(page: Page, id: string, text: string, more: object = {}) {
	const { revision, date } = await ask(page, "/api/entries/read", { id });
	return ask(page, "/api/entries/save", { entry: id, session: newId(), number: 1, base: revision, date, text, ...more });
}

const deleteTag = async (page: Page, name: string) => ask(page, "/api/tags/delete", { id: await tagNamed(page, name) });

for (const look of looks) {
	test.describe(`${look.language}, ${look.theme}`, () => {
		test.use({ settings: look });

		test("Recently deleted and past versions are easy to see, read and click in every state", async ({ openTab }) => {
			test.slow();
			const page = await openTab();
			await createJournal(page);
			await showDeleted(page);
			await expect(page.getByText(m.deleted_empty())).toBeVisible();
			await checkScreen(page);

			const long = "A tag with a name of fifty characters, as they say";
			const id = await addEntry(page, "# Text\n\nand *more*", { newTags: [long] });
			await rewrite(page, id, "Changed");
			await addEntry(page, "", { newTags: ["Work"] });
			await deleteTag(page, "Work");
			await addEntry(page, "", { newTags: ["work"] });
			await ask(page, "/api/entries/delete", { id });
			await page.reload();
			await showDeleted(page);
			await expect(entries(page)).toHaveCount(2);
			await expect(deletedTags(page)).toHaveCount(1);
			await checkScreen(page);
			await on(page, m.restore(), "Work").first().click();
			await expect(dialog(page)).toContainText(m.restore_tag_replaced({ name: "work" }));
			await checkScreen(page);
			await confirm(page, m.cancel());
			await noDialog(page);
			await on(page, m.delete_for_good(), "Work").last().click();
			await expect(dialog(page)).toContainText(m.delete_tag_entries({ number: 1 }));
			await checkScreen(page);
			await confirm(page, m.cancel());
			await noDialog(page);
			await on(page, m.delete_for_good(), "Changed").click();
			await expect(dialog(page)).toContainText(m.delete_past_versions({ number: 1 }));
			await checkScreen(page);
			await confirm(page, m.cancel());
			await noDialog(page);

			await openEntry(page, "Changed");
			await expect(page.getByText(m.entry_deleted())).toBeVisible();
			await openVersions(page);
			await expect(versions(page)).toHaveCount(1);
			await checkScreen(page);
			await click(page, m.restore());
			await expect(page.getByText(m.restored_entry({ date: day(today()) }))).toBeVisible();
			await openVersions(page);
			await expect(page.getByRole("button", { name: m.versions_clear() })).toBeVisible();
			await checkScreen(page);
			await versions(page).getByRole("button").click();
			await expect(dialog(page).getByRole("heading", { name: "Text" })).toBeVisible();
			await checkScreen(page);
			await confirm(page, m.close());
			await noDialog(page);
			await click(page, m.versions_clear());
			await checkScreen(page);
		});
	});
}

test("a deleted entry can be looked at and returns to its day", async ({ openTab }) => {
	const page = await openTab();
	await createJournal(page);
	const texts = ["First", "Second"];
	for (const text of texts) await ask(page, "/api/entries/delete", { id: await addEntry(page, text, { date: "2026-12-03", newTags: ["Work"] }) });
	await page.reload();
	await showDeleted(page);
	await expect(entries(page)).toHaveText([/Second.*Work.*December 3, 2026/s, /First/]);

	await on(page, m.restore(), "First").click();
	await expect(entries(page)).toHaveCount(1);
	await expect(main(page).getByRole("status").filter({ hasText: m.restored_entry({ date: "December 3, 2026" }) })).toBeVisible();
	await expect(title(page)).toBeFocused();
	await click(page, m.kept_open());
	await expect(editor(page)).toHaveText("First");
	await expect(editor(page)).toHaveAttribute("contenteditable", "true");
	await goBack(page);

	await openEntry(page, "Second");
	await expect(editor(page)).toHaveAttribute("contenteditable", "false");
	await click(page, m.restore());
	await expect(editor(page)).toHaveAttribute("contenteditable", "true");
	await expect(title(page)).toContainText("December 3, 2026");
	await expect(title(page)).toBeFocused();
	await goBack(page);
	await expect(page.getByText(m.deleted_empty())).toBeVisible();
	expect(await storedTexts(page)).toEqual(texts);
});

test("a writer who goes somewhere else while an entry is being deleted stays there", async ({ openTab }) => {
	const page = await openTab();
	await createJournal(page);
	await addEntry(page, "Entry");
	await page.reload();
	await openEntry(page, "Entry");
	const released = Promise.withResolvers<void>();
	await page.route("**/api/entries/delete", async (route) => {
		await released.promise;
		await route.continue();
	});
	const answer = page.waitForResponse("**/api/entries/delete");
	await click(page, m.entry_delete());
	await showDeleted(page);
	released.resolve();
	await answer;
	await expect(entries(page)).toHaveText([/Entry/]);
	await expect(title(page)).toHaveText(m.deleted_title());
});

test("a writer who goes somewhere else while the browser is still going back gets there", async ({ openTab }) => {
	const page = await openTab();
	await createJournal(page);
	await addEntry(page, "Entry");
	await page.reload();
	await openEntry(page, "Entry");
	await page.evaluate(() => {
		const back = history.back.bind(history);
		history.back = () => Object.assign(window, { goBack: back });
	});
	await click(page, m.entry_delete());
	await page.waitForFunction(() => "goBack" in window);
	await click(page, m.deleted_title());
	await page.evaluate(() => (window as any).goBack());
	await expect(entries(page)).toHaveText([/Entry/]);
	await expect(title(page)).toHaveText(m.deleted_title());
	await page.goBack();
	await expect(page.getByText(m.journal_empty())).toBeVisible();
});

test("restoring an entry with nothing but a deleted tag says first what else returns", async ({ openTab }) => {
	const page = await openTab();
	await createJournal(page);
	await addEntry(page, "Text", { newTags: ["Work"] });
	for (const date of ["2026-12-01", "2026-12-02"]) await addEntry(page, "", { date, newTags: ["Work"] });
	const alone = await addEntry(page, "", { date: "2026-12-03", newTags: ["Work"] });
	await ask(page, "/api/entries/delete", { id: alone }); // before the tag, so it does not return with it
	await deleteTag(page, "Work");
	await page.reload();
	await showDeleted(page);
	await expect(entries(page)).toHaveCount(3);

	const item = (date: string) => entries(page).filter({ hasText: date });
	await item("December 1, 2026").getByRole("button", { name: m.restore() }).click();
	await expect(dialog(page)).toContainText(m.restore_needs_tag({ name: "Work" }));
	await expect(dialog(page)).toContainText(m.restore_tag_other_entries({ number: 2 }));
	await expect(dialog(page)).toContainText(m.restore_tag_returning({ number: 1 }));
	await confirm(page, m.cancel());
	await noDialog(page);
	await item("December 3, 2026").getByRole("button", { name: m.restore() }).click();
	await expect(dialog(page)).toContainText(m.restore_tag_other_entries({ number: 3 }));
	await expect(dialog(page)).toContainText(m.restore_tag_returning({ number: 2 }));
	await confirm(page, m.restore());
	await noDialog(page);
	await expect(page.getByText(m.deleted_empty())).toBeVisible();
	expect(await allTags(page)).toEqual({ tags: [expect.objectContaining({ name: "Work", entries: 4 })], deleted: [] });
});

test("restoring a tag says first which entries get it back, and which tag takes its place", async ({ openTab }) => {
	const page = await openTab();
	await createJournal(page);
	await addEntry(page, "Text", { newTags: ["Work", "Unused"] });
	await addEntry(page, "", { newTags: ["Work"] });
	for (const name of ["Work", "Unused"]) await deleteTag(page, name);
	await page.reload();
	await showDeleted(page);
	await expect(deletedTags(page)).toHaveText([/Unused/, /Work/]);

	await deletedTags(page).last().getByRole("button", { name: m.restore() }).click();
	await expect(dialog(page)).toContainText(m.restore_tag_entries({ number: 2 }));
	await expect(dialog(page)).toContainText(m.restore_tag_returning({ number: 1 }));
	await confirm(page, m.cancel());
	await noDialog(page);

	// The numbers and the name in use are not those from when the page was loaded.
	await addEntry(page, "Newer", { newTags: ["WORK"] });
	await deletedTags(page).last().getByRole("button", { name: m.restore() }).click();
	await expect(dialog(page)).toContainText(m.restore_tag_replaced({ name: "WORK" }));
	await confirm(page, m.restore());
	await noDialog(page);
	await expect(main(page).getByRole("status").filter({ hasText: m.restored_tag({ name: "WORK" }) })).toBeVisible();
	await expect(deletedTags(page)).toHaveText([/Unused/]);
	await expect(sidebar(page).getByRole("listitem")).toHaveText([/WORK\s*3/]);
	expect(await allTags(page)).toMatchObject({ tags: [{ name: "WORK", entries: 3 }], deleted: [{ name: "Unused" }] });
});

test("deleting for good says first what goes too, and cannot be undone", async ({ openTab }) => {
	const page = await openTab();
	await createJournal(page);
	const id = await addEntry(page, "One");
	for (const text of ["Two", "Three"]) await rewrite(page, id, text);
	await ask(page, "/api/entries/delete", { id });
	const kept = await addEntry(page, "", { newTags: ["Work"] });
	await rewrite(page, kept, "With words");
	await addEntry(page, "", { newTags: ["Work"] });
	await deleteTag(page, "Work");
	await page.reload();
	await showDeleted(page);

	await on(page, m.delete_for_good(), "Three").click();
	await expect(dialog(page)).toContainText(m.delete_past_versions({ number: 2 }));
	await confirm(page, m.delete_for_good());
	await noDialog(page);
	await expect(entries(page)).toHaveCount(1);
	await expect(title(page)).toBeFocused();

	await deletedTags(page).getByRole("button", { name: m.delete_for_good() }).click();
	await expect(dialog(page)).toContainText(m.delete_tag_entries({ number: 1 }));
	await expect(dialog(page)).toContainText(m.delete_past_versions({ number: 1 }));
	await confirm(page, m.delete_for_good());
	await noDialog(page);
	await expect(page.getByText(m.deleted_empty())).toBeVisible();
	expect(await storedTexts(page)).toEqual(["With words"]);
	expect(await ask(page, "/api/past-versions/list", { id: kept })).toEqual([]);
	expect(await allTags(page)).toEqual({ tags: [], deleted: [] });

	// From the entry itself, there is no way back to it either.
	const last = await addEntry(page, "Last");
	await ask(page, "/api/entries/delete", { id: last });
	await page.reload();
	await showDeleted(page);
	await openEntry(page, "Last");
	await click(page, m.delete_for_good());
	await confirm(page, m.delete_for_good());
	await expect(page.getByText(m.deleted_empty())).toBeVisible();
	await page.goForward();
	await expect(title(page)).toHaveText(m.deleted_title());
	expect(await ask(page, "/api/entries/read", { id: last })).toEqual({ error: "gone" });
});

test("what is deleted for good can be removed from backups too", async ({ openTab }) => {
	const page = await openTab();
	await createJournal(page);
	const id = await addEntry(page, "Two", { newTags: ["Work"] });
	await rewrite(page, id, "Three");
	await ask(page, "/api/entries/delete", { id: await addEntry(page, "One") });
	await deleteTag(page, "Work");
	const requests = recordRequests(page, "/api/backups/delete-older");
	const deleteForGood = async (fromBackups: boolean) => {
		if (fromBackups) await dialog(page).getByLabel(m.delete_from_backups()).check();
		await confirm(page, m.delete_for_good());
	};
	const deleteOlder = async () => {
		await expect(dialog(page)).toContainText(m.older_backups({ number: 1 }));
		await confirm(page, m.older_delete());
		await expect(dialog(page)).toContainText(m.older_done_text());
		await confirm(page, m.close());
		await noDialog(page);
		await expect(title(page)).toBeFocused();
	};

	await page.reload();
	await showDeleted(page);
	await on(page, m.delete_for_good(), "One").click();
	await deleteForGood(true);
	await expect(entries(page)).toHaveCount(0); // the question stays when its entry is gone
	await deleteOlder();
	await deletedTags(page).getByRole("button", { name: m.delete_for_good() }).click();
	await deleteForGood(true);
	await expect(page.getByText(m.deleted_empty())).toBeVisible();
	await deleteOlder();
	expect(requests).toHaveLength(2);

	await click(page, m.list_close());
	await openEntry(page, "Three");
	await openVersions(page);
	await click(page, m.versions_clear());
	await deleteForGood(true);
	await expect(main(page).locator("details")).toHaveCount(0);
	await deleteOlder();
	expect(requests).toHaveLength(3);

	await rewrite(page, id, "Four");
	await page.reload();
	await openEntry(page, "Four");
	await openVersions(page);
	await click(page, m.versions_clear());
	await deleteForGood(false);
	await noDialog(page);
	expect(requests).toHaveLength(3);
});

for (const timezoneId of ["UTC", "Pacific/Kiritimati", "America/St_Johns"]) {
	test.describe(() => {
		test.use({ timezoneId });

		test(`how long something is kept never sounds longer than it is, in the time zone ${timezoneId}`, async ({ openTab }) => {
			const page = await openTab();
			await createJournal(page);
			const id = await addEntry(page, "One", { newTags: ["Work"] });
			await rewrite(page, id, "Two");
			await deleteTag(page, "Work");
			const [{ until }] = await ask(page, "/api/past-versions/list", { id });
			await ask(page, "/api/entries/delete", { id });
			const [hour, day] = [3_600_000, 86_400_000];
			await page.clock.install({ time: new Date() });
			for (const [before, left] of [
				[30 * day, m.left_days({ number: 30 })], [30 * day - 1, m.left_days({ number: 29 })], [day, m.left_days({ number: 1 })],
				[day - 1, m.left_hours({ number: 23 })], [hour, m.left_hours({ number: 1 })], [hour - 1, m.left_none()], [0, m.left_none()], [-day, m.left_none()],
			] as const) {
				await page.clock.setFixedTime(new Date(Date.parse(until) - before));
				await page.reload();
				await showDeleted(page);
				await openEntry(page, "Two");
				await openVersions(page);
				await expect(versions(page), `${before} ms before`).toContainText(left);
			}
			await showDeleted(page);
			await expect(entries(page)).toContainText(m.left_none());
			await expect(deletedTags(page)).toContainText(m.left_none());
			await on(page, m.restore(), "Two").click(); // the time is over, but the entry is still there
			await expect(entries(page)).toHaveCount(0);
			expect(await storedTexts(page)).toEqual(["Two"]);
		});
	});
}

test("the time that is left counts down while the page is open", async ({ openTab }) => {
	const page = await openTab();
	await createJournal(page);
	await ask(page, "/api/entries/delete", { id: await addEntry(page, "Entry") });
	await page.clock.install({ time: new Date(Date.now() + 60_000) });
	await page.reload();
	await showDeleted(page);
	await expect(entries(page)).toContainText(m.left_days({ number: 29 }));
	await page.clock.fastForward("24:00:00");
	await expect(entries(page)).toContainText(m.left_days({ number: 28 }));
});

const versionsOf = async (page: Page, id: string): Promise<string[]> => {
	const list = await ask(page, "/api/past-versions/list", { id });
	return Promise.all(list.map(async ({ id }: { id: string }) => (await ask(page, "/api/past-versions/read", { id })).text));
};

/** Opens an entry with one past version, whose text is "Before". */
async function openChanged(page: Page) {
	const id = await addEntry(page, "Before");
	await rewrite(page, id, "Now");
	await page.reload();
	await openEntry(page, "Now");
	return id;
}

async function viewVersion(page: Page, text: string) {
	if (!(await versions(page).first().isVisible())) await openVersions(page);
	await versions(page).getByRole("button").last().click();
	await expect(dialog(page)).toContainText(text);
}

test("a past version is restored after the open entry is saved, also while a save is running", async ({ openTab }) => {
	const page = await openTab();
	await createJournal(page);
	const id = await openChanged(page);
	const save = await holdNextSave(page);
	await editor(page).click();
	await page.keyboard.press("End");
	await page.keyboard.type(", and more");
	await save.started;
	await page.keyboard.type(", to the last word");
	await viewVersion(page, "Before");
	const restores: string[] = [];
	page.on("request", (request) => request.url().endsWith("/past-versions/restore") && restores.push(request.url()));
	await confirm(page, m.version_restore());
	await expect(dialog(page).getByRole("status")).toHaveText(m.working());
	await page.keyboard.press("Escape");
	await expect(dialog(page)).toBeVisible();
	expect(restores).toEqual([]);
	save.release();
	await noDialog(page);
	await expect(editor(page)).toHaveText("Before");
	await expect(main(page).getByRole("status").filter({ hasText: m.version_restored() })).toBeVisible();
	await expect(title(page)).toBeFocused();
	expect(await versionsOf(page, id)).toEqual(["Now, and more, to the last word\n", "Now", "Before"]);

	await editor(page).click();
	await page.keyboard.press("End");
	await page.keyboard.type(" and after");
	await expectSaved(page);
	await goBack(page);
	await expectOpen(page);
	expect(await storedTexts(page)).toEqual(["Before and after\n"]);
});

test("a past version is not restored while the last changes cannot be saved", async ({ openTab }) => {
	const page = await openTab();
	await createJournal(page);
	await openChanged(page);
	await page.route("**/api/entries/save", (route) => route.fulfill({ status: 507, json: { error: "disk_full" } }));
	await editor(page).click();
	await page.keyboard.type("Precious ");
	await viewVersion(page, "Before");
	await confirm(page, m.version_restore());
	await expect(dialog(page).getByRole("alert")).toContainText(m.error_disk_full());
	await confirm(page, m.close());
	await expect(editor(page)).toContainText("Precious");
	await page.unroute("**/api/entries/save");
	await expectSaved(page);
	expect((await storedTexts(page))[0]).toContain("Precious");
});

test("restoring in one tab never loses what another tab has written, and that text can be recognized", async ({ openTab }) => {
	const page = await openTab();
	await createJournal(page);
	const id = await openChanged(page);
	const other = await openTab();
	await unlock(other);
	await openEntry(other, "Now");
	await viewVersion(page, "Before");
	await confirm(page, m.version_restore());
	await noDialog(page);
	await expect(editor(page)).toHaveText("Before");

	await editor(other).click();
	await other.keyboard.press("End");
	await other.keyboard.type(" from the other tab");
	await expect(alert(other)).toContainText(m.out_of_date_version());
	expect(await storedTexts(page)).toEqual(["Before"]);

	// The tab that is out of date does not restore anything before its writer knows that.
	await click(other, m.out_of_date_load());
	await expect(editor(other)).toHaveText("Before");
	await openVersions(other);
	await expect(versions(other).filter({ hasText: m.version_from_tab() })).toHaveCount(1);
	await versions(other).filter({ hasText: m.version_from_tab() }).getByRole("button").click();
	await expect(dialog(other)).toContainText("Now from the other tab");
	await expect(dialog(other)).toContainText(m.version_from_tab());
	await confirm(other, m.version_restore());
	await expect(editor(other)).toHaveText("Now from the other tab");
	expect(await versionsOf(page, id)).toEqual(["Before", "Now from the other tab\n", "Now", "Before"]);
});

test("a tab that turns out to be out of date says so instead of restoring", async ({ openTab }) => {
	const page = await openTab();
	await createJournal(page);
	const id = await openChanged(page);
	await rewrite(page, id, "Theirs");
	const save = await holdNextSave(page);
	await editor(page).click();
	await page.keyboard.type("Mine ");
	await save.started;
	await viewVersion(page, "Before");
	await confirm(page, m.version_restore());
	save.release();
	await noDialog(page);
	await expect(alert(page)).toContainText(m.out_of_date_version());
	expect(await storedTexts(page)).toEqual(["Theirs"]);
});

test("a past version is not restored before the writer has seen that a tag name was refused", async ({ openTab }) => {
	const page = await openTab();
	await createJournal(page);
	await openChanged(page);
	const save = await holdNextSave(page);
	await editor(page).click();
	await page.keyboard.press("End");
	await page.keyboard.type("!");
	await save.started;
	const name = "x".repeat(51);
	await tagField(page).fill(name);
	await viewVersion(page, "Before");
	await confirm(page, m.version_restore());
	save.release();
	await noDialog(page);
	await expect(alert(page)).toHaveText(m.error_tag_name_too_long());
	await expect(tagField(page)).toHaveValue(name);
	expect(await storedTexts(page)).toEqual(["Now!\n"]);

	await viewVersion(page, "Before");
	await confirm(page, m.version_restore());
	await expect(editor(page)).toHaveText("Before");
});

test("nothing is overwritten if the answer to restoring a past version is lost", async ({ openTab }) => {
	const page = await openTab();
	await createJournal(page);
	const id = await openChanged(page);
	await page.route("**/api/past-versions/restore", async (route) => {
		await answerOf(route);
		await route.abort();
	}, { times: 1 });
	await viewVersion(page, "Before");
	await confirm(page, m.version_restore());
	await expect(editor(page)).toHaveText("Before");
	await noDialog(page);
	await editor(page).click();
	await page.keyboard.press("End");
	await page.keyboard.type("!");
	await expectSaved(page);
	expect(await storedTexts(page)).toEqual(["Before!\n"]);
	expect(await versionsOf(page, id)).toEqual(["Before", "Now", "Before"]);
});

test("a past version can be restored after the writer has emptied the entry", async ({ openTab }) => {
	const page = await openTab();
	await createJournal(page);
	const id = await openChanged(page);
	await editor(page).click();
	await page.keyboard.press("ControlOrMeta+a");
	await page.keyboard.press("Backspace");
	await expect.poll(async () => (await ask(page, "/api/entries/read", { id })).deleted).toBeTruthy();
	await viewVersion(page, "Before");
	await confirm(page, m.version_restore());
	await expect(editor(page)).toHaveText("Before");
	expect(await storedTexts(page)).toEqual(["Before"]);
	expect(await versionsOf(page, id)).toEqual(["Now", "Before"]);
});

test("a past version with nothing but a deleted tag says first that the tag returns", async ({ openTab }) => {
	const page = await openTab();
	await createJournal(page);
	const id = await addEntry(page, "", { newTags: ["Work"] });
	await addEntry(page, "Other", { newTags: ["Work"] });
	await rewrite(page, id, "Now", { removeTags: [await tagNamed(page, "Work")] });
	await deleteTag(page, "Work");
	await page.reload();
	await openEntry(page, "Now");
	await viewVersion(page, "Work");
	await expect(dialog(page)).toContainText(m.restore_needs_tag({ name: "Work" }));
	await expect(dialog(page)).toContainText(m.restore_tag_entries({ number: 1 }));
	await confirm(page, m.version_restore());
	await noDialog(page);
	await expect(editor(page)).toHaveText("");
	await expect(main(page).getByRole("group", { name: m.tags() })).toContainText("Work");
	expect((await allTags(page)).tags).toMatchObject([{ name: "Work", entries: 2 }]);
});

test("all past versions of an entry can be deleted, and the entry stays", async ({ openTab }) => {
	const page = await openTab();
	await createJournal(page);
	const id = await openChanged(page);
	await editor(page).click();
	await page.keyboard.press("End");
	await page.keyboard.type("!");
	await openVersions(page);
	await click(page, m.versions_clear());
	await confirm(page, m.delete_for_good());
	await noDialog(page);
	await expect(main(page).locator("details")).toHaveCount(0);
	await expect(title(page)).toBeFocused();
	expect(await versionsOf(page, id)).toEqual([]);
	expect(await storedTexts(page)).toEqual(["Now!\n"]);
	await startEntry(page);
	await expect(main(page).locator("details")).toHaveCount(0);
});

test("Recently deleted and past versions can be used with the keyboard alone", async ({ openTab }) => {
	const page = await openTab();
	await createJournal(page);
	const id = await addEntry(page, "Before", { date: today() });
	await rewrite(page, id, "Now");
	await ask(page, "/api/entries/delete", { id });
	await page.reload();
	await tabTo(page, sidebar(page).getByRole("button", { name: m.deleted_title() }));
	await page.keyboard.press("Enter");
	await expect(entries(page)).toHaveCount(1);
	await tabTo(page, on(page, m.restore(), "Now"));
	await page.keyboard.press("Enter");
	await expect(title(page)).toBeFocused();
	await tabTo(page, main(page).getByRole("button", { name: m.kept_open() }));
	await page.keyboard.press("Enter");
	await expect(title(page)).toBeFocused();
	await tabTo(page, main(page).locator("summary"));
	await page.keyboard.press("Enter");
	await tabTo(page, versions(page).getByRole("button"));
	await page.keyboard.press("Enter");
	await tabTo(page, dialog(page).getByRole("button", { name: m.version_restore() }));
	await page.keyboard.press("Enter");
	await expect(editor(page)).toHaveText("Before");
});
