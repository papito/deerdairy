import { readFile } from "node:fs/promises";
import path from "node:path";
import type { Page } from "@playwright/test";
import { m } from "../src/paraglide/messages.js";
import { controlsFolder, expectScreen, test as base } from "./app.ts";

/** The page with every control is not part of the app, so the tests serve it from the app's address, with the same headers, language and theme. */
export const test = base.extend<{ controls: Page }>({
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
