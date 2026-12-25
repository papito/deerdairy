import { readFile } from "node:fs/promises";
import path from "node:path";
import type { Page } from "@playwright/test";
import { m } from "../src/paraglide/messages.js";
import { checkScreen, controlsFolder, expect, expectScreen, looks, test as base } from "./app.ts";

/** The page with every control is not part of the app, so the tests serve it from the app's address, with the same headers, language and theme. */
const test = base.extend<{ controls: Page }>({
	controls: async ({ openTab }, use) => {
		const page = await openTab();
		await page.route("**/controls/**", async (route) => {
			const { pathname, origin } = new URL(route.request().url());
			const real = await route.fetch({ url: `${origin}/` });
			const name = path.basename(pathname);
			const headers = { ...real.headers() };
			delete headers["content-length"];
			if (pathname.includes("/assets/")) {
				headers["content-type"] = name.endsWith(".js") ? "text/javascript" : "text/css";
				await route.fulfill({ headers, body: await readFile(path.join(controlsFolder, "assets", name)) });
				return;
			}
			const [tag] = /<html[^>]*>/.exec(await real.text())!;
			const page = await readFile(path.join(controlsFolder, "index.html"), "utf8");
			await route.fulfill({ headers, body: page.replace(/<html[^>]*>/, tag) });
		});
		await page.goto(new URL("/controls/", page.url()).href);
		await expectScreen(page, m.app_name());
		await use(page);
	},
});

const quit = (page: Page) => page.getByRole("button", { name: m.quit() }).last();
const dialog = (page: Page) => page.getByRole("dialog", { name: m.open_title() });

for (const look of looks) {
	test.describe(`${look.language}, ${look.theme}`, () => {
		test.use({ settings: look });

		test("every control is easy to see, read and click", async ({ controls }) => {
			await checkScreen(controls);
			await quit(controls).click();
			await expect(dialog(controls)).toBeVisible();
			await checkScreen(controls);
		});

		test("colors have enough contrast", async ({ controls }) => {
			const text = {
				"--ink": ["--page", "--paper", "--hover", "--button", "--button-hover", "--accent-soft", "--danger-soft", "--found"],
				"--ink-soft": ["--page", "--paper"],
				"--ink-faint": ["--page", "--paper"],
				"--accent": ["--page", "--paper"],
				"--accent-ink": ["--accent", "--accent-hover"],
				"--danger": ["--page", "--paper", "--button", "--button-hover"],
			};
			const shapes = {
				"--field": ["--page", "--paper"],
				"--accent": ["--accent-soft"],
				"--danger": ["--danger-soft"],
			};
			for (const [colors, needed] of [[text, 4.5], [shapes, 3]] as const) {
				for (const [front, backs] of Object.entries(colors)) {
					for (const back of backs) {
						expect(await contrast(controls, front, back), `${front} on ${back}`).toBeGreaterThanOrEqual(needed);
					}
				}
			}
			const tags = await controls.evaluate(() =>
				[...document.styleSheets].flatMap((sheet) => [...sheet.cssRules].flatMap((rule) => rule.cssText.match(/--tag-\w+(?=:)/g) ?? [])),
			);
			expect(tags).toHaveLength(12);
			for (const tag of tags) {
				for (const back of ["--page", "--paper"]) {
					expect(await contrast(controls, tag, back), `${tag} on ${back}`).toBeGreaterThanOrEqual(3);
				}
			}
		});
	});
}

function contrast(page: Page, front: string, back: string) {
	return page.evaluate((names) => {
		const [lighter, darker] = names.map((name) => {
			const probe = document.body.appendChild(document.createElement("i"));
			probe.style.color = `var(${name})`;
			const parts = getComputedStyle(probe).color.match(/^rgb\((\d+), (\d+), (\d+)\)$/)!.slice(1);
			probe.remove();
			const [red, green, blue] = parts.map((part) => {
				const value = Number(part) / 255;
				return value <= 0.04045 ? value / 12.92 : ((value + 0.055) / 1.055) ** 2.4;
			}) as [number, number, number];
			return 0.2126 * red + 0.7152 * green + 0.0722 * blue + 0.05;
		}).sort((a, b) => b - a) as [number, number];
		return lighter / darker;
	}, [front, back]);
}

test("a dialog takes the focus, keeps it and gives it back", async ({ controls }) => {
	const focusIsInside = () => dialog(controls).evaluate((element) => element.contains(document.activeElement));
	for (const close of [
		() => controls.keyboard.press("Escape"),
		() => controls.keyboard.press("Enter"), // on the first button
		() => dialog(controls).getByRole("button", { name: m.quit() }).click(),
	]) {
		await quit(controls).focus();
		await controls.keyboard.press("Enter");
		await expect(dialog(controls)).toBeVisible();
		expect(await focusIsInside()).toBe(true);
		await controls.evaluate(() => document.querySelector<HTMLElement>("main button")!.focus());
		expect(await focusIsInside()).toBe(true);
		await close();
		await expect(controls.locator("dialog")).toHaveCount(0); // also after its close event
		await expect(quit(controls)).toBeFocused();
	}
});

test("the focus is always visible", async ({ controls }) => {
	const all = controls.locator("button, input, select");
	await controls.keyboard.press("Tab");
	for (const element of await all.all()) {
		await element.focus();
		expect(await element.evaluate((element) => getComputedStyle(element).outline)).toMatch(/solid 2px|2px solid/);
	}
});

test("controls have edges when the system replaces all colors", async ({ controls, browserName }) => {
	test.skip(browserName === "webkit", "Safari does not know forced colors");
	await controls.emulateMedia({ forcedColors: "active" });
	await quit(controls).click();
	for (const element of await controls.locator("button, input, select, dialog, [role=status], [role=alert]:not(:empty)").all()) {
		expect(await element.evaluate((element) => getComputedStyle(element).borderColor)).not.toContain("rgba");
	}
});

test.describe(() => {
	test.use({ locale: "de-DE" });

	test("dates follow the browser's language and region", async ({ controls }) => {
		await controls.getByRole("button", { name: m.open_title() }).click();
		await expect(controls.getByRole("time")).toHaveText("Donnerstag, 24. Dezember 2026 um 18:05");
	});
});
