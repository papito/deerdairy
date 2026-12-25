import { defineConfig, devices } from "@playwright/test";

export default defineConfig({
	testDir: "tests",
	outputDir: ".build/results",
	globalSetup: "./tests/build.ts",
	fullyParallel: true,
	forbidOnly: !!process.env.CI,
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
		{ name: "firefox", use: devices["Desktop Firefox"] },
		{ name: "webkit", use: devices["Desktop Safari"] },
	],
});
