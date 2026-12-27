import { mkdtemp, rm } from "node:fs/promises";
import { tmpdir } from "node:os";
import path from "node:path";
import type { Page } from "@playwright/test";
import { m } from "../src/paraglide/messages.js";
import { test as base, click, expectScreen, field } from "./app.ts";

/** folder is an empty folder for exports. */
export const test = base.extend<{ folder: string }>({
	folder: async ({}, use) => {
		const folder = await mkdtemp(path.join(tmpdir(), "deerdairy-export-"));
		await use(folder);
		await rm(folder, { recursive: true, maxRetries: 10 });
	},
});

export async function openExport(page: Page) {
	await click(page, m.settings());
	await click(page, m.export_title());
	await expectScreen(page, m.export_title());
}

export async function exportTo(page: Page, folder: string) {
	await field(page, m.export_folder()).fill(folder);
	await click(page, m.export());
}
