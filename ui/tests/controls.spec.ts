import type { Page } from "@playwright/test";
import { m } from "../src/paraglide/messages.js";
import { checkScreen, expect, looks } from "./app.ts";
import { test } from "./controls.ts";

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
				"--ink-soft": ["--page", "--paper", "--hover", "--accent-soft"],
				"--ink-faint": ["--page", "--paper", "--hover", "--accent-soft"],
				"--accent": ["--page", "--paper", "--hover", "--accent-soft"],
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
						expect(await contrast(controls, `var(${front})`, `var(${back})`), `${front} on ${back}`).toBeGreaterThanOrEqual(needed);
					}
				}
			}
			const tags = await controls.evaluate(() =>
				[...document.styleSheets].flatMap((sheet) => [...sheet.cssRules].flatMap((rule) => rule.cssText.match(/--tag-\w+(?=:)/g) ?? [])),
			);
			expect(tags).toHaveLength(12);
			for (const tag of tags) {
				for (const back of ["--page", "--paper", "--hover", "--accent-soft"]) {
					expect(await contrast(controls, `var(${tag})`, `var(${back})`), `${tag} on ${back}`).toBeGreaterThanOrEqual(3);
				}
			}
			const pills = controls.locator(".tag");
			await expect(pills).toHaveCount(13); // each color, and none
			for (const pill of await pills.all()) {
				const [front, back] = await pill.evaluate((element) => [getComputedStyle(element).color, getComputedStyle(element).backgroundColor] as const);
				expect(await contrast(controls, front, back), await pill.textContent() ?? "").toBeGreaterThanOrEqual(4.5);
			}
		});
	});
}

function contrast(page: Page, front: string, back: string) {
	return page.evaluate((colors) => {
		const canvas = document.createElement("canvas").getContext("2d", { willReadFrequently: true })!;
		const [lighter, darker] = colors.map((color) => {
			const probe = document.body.appendChild(document.createElement("i"));
			probe.style.color = color;
			canvas.fillStyle = getComputedStyle(probe).color;
			canvas.fillRect(0, 0, 1, 1);
			probe.remove();
			const [red, green, blue] = [...canvas.getImageData(0, 0, 1, 1).data].map((part) => {
				const value = part / 255;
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
