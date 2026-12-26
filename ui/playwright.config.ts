import { mkdirSync } from "node:fs";
import { join } from "node:path";
import { defineConfig, devices } from "@playwright/test";

const firefoxHome = join(import.meta.dirname, ".build/firefox-home");
mkdirSync(firefoxHome, { recursive: true });

export default defineConfig({
	testDir: "tests",
	outputDir: ".build/results",
	globalSetup: "./tests/build.ts",
	fullyParallel: true,
	forbidOnly: !!process.env.CI,
	workers: process.env.CI ? 2 : undefined,
	reporter: "list",
	// Making keys from passphrases takes seconds on a busy computer.
	timeout: 120_000,
	expect: { timeout: 20_000 },
	use: {
		locale: "en-US",
		timezoneId: "UTC",
		contextOptions: { reducedMotion: "reduce" },
	},
	projects: [
		{ name: "chromium", use: devices["Desktop Chrome"] },
		{
			name: "firefox",
			use: {
				...devices["Desktop Firefox"],
				// Firefox exits with "Could not find profile folder" if it can't write to the home folder, e.g. in a sandbox.
				launchOptions: process.platform === "darwin" ? { env: { ...process.env, HOME: firefoxHome, CFFIXED_USER_HOME: firefoxHome } } : {},
			},
		},
		{ name: "webkit", use: devices["Desktop Safari"] },
	],
});
