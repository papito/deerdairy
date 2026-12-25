import { execFileSync } from "node:child_process";
import { build } from "vite";
import { controlsFolder, program } from "./app.ts";

/** Builds the program with the UI that is in dist, and the page with every control, which is not part of the app. */
export default async function () {
	execFileSync("go", ["build", "-o", program, "../cmd/deerdairy"], { stdio: "inherit" });
	await build({
		configFile: "vite.config.ts",
		root: "tests/controls",
		base: "./",
		logLevel: "warn",
		build: { outDir: controlsFolder, emptyOutDir: true },
	});
}
