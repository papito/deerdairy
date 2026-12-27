import { execFileSync } from "node:child_process";
import path from "node:path";
import { build } from "vite";
import { controlsFolder, journalFiles, program } from "./app.ts";

/** Builds the program with the UI that is in dist, and what is not part of the app: the page with every control, and journal-files.ts. */
export default async function () {
	execFileSync("go", ["build", "-o", program, "../cmd/deerdairy"], { stdio: "inherit" });
	await build({
		configFile: "vite.config.ts",
		root: "tests/controls",
		base: "./",
		logLevel: "warn",
		build: { outDir: controlsFolder, emptyOutDir: true },
	});
	await build({
		configFile: "vite.config.ts",
		logLevel: "warn",
		build: {
			outDir: path.dirname(journalFiles),
			rolldownOptions: { input: "tests/journal-files.ts", output: { entryFileNames: path.basename(journalFiles) } },
		},
	});
}
