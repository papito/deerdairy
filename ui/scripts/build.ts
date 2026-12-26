// Builds the page, and lists the licenses of everything that the app contains.
import { execFileSync } from "node:child_process";
import { readFileSync, readdirSync, writeFileSync } from "node:fs";
import path from "node:path";
import { build, type Rolldown } from "vite";

type Package = { name: string; folder: string };

function packageOf(module: string): string | undefined {
	const name = /.*\/node_modules\/((?:@[^/]+\/)?[^/]+)\//.exec(module)?.[1];
	if (name) return name;
	if (module.includes("/src/paraglide/")) return "@inlang/paraglide-js"; // it copies its own code there
	if (module.startsWith("\0rolldown/")) return "rolldown";
	if (module.startsWith("\0")) throw new Error(`${module} has an unknown license`);
}

function npmPackages(chunks: Rolldown.OutputChunk[]): Package[] {
	const names = new Set(chunks.flatMap((chunk) => chunk.moduleIds.map((id) => packageOf(id.replaceAll("\\", "/")))));
	return [...names].filter((name) => name !== undefined).map((name) => {
		const folder = path.join("node_modules", name);
		const { version } = JSON.parse(readFileSync(path.join(folder, "package.json"), "utf8"));
		return { name: `${name} ${version}`, folder };
	});
}

function goModules(): Package[] {
	const format = "{{with .Module}}{{if not .Main}}{{.Path}} {{.Version}}\t{{.Dir}}{{end}}{{end}}";
	const folders = new Map<string, string>();
	for (const GOOS of ["darwin", "linux", "windows"]) {
		const env = { ...process.env, GOOS, CGO_ENABLED: "0" };
		const list = execFileSync("go", ["list", "-deps", "-f", format, "../cmd/deerdairy"], { env, encoding: "utf8" });
		for (const line of list.trim().split(/\r?\n/)) {
			const [name, folder] = line.split("\t") as [string, string];
			folders.set(name, folder);
		}
	}
	const modules = [...folders].map(([name, folder]) => ({ name, folder }));
	// Go has the same license as golang.org/x/sys, and some installations of Go lack the file.
	const sys = modules.find(({ name }) => name.startsWith("golang.org/x/sys "))!;
	return [{ name: "Go", folder: sys.folder }, ...modules];
}

function notice({ name, folder }: Package) {
	const files = readdirSync(folder).filter((file) => /^(licen[cs]e|copying|notice|patents)/i.test(file)).sort();
	if (files.length === 0) throw new Error(`${name} has no license file`);
	const texts = files.map((file) => readFileSync(path.join(folder, file), "utf8").replaceAll("\r\n", "\n").trim());
	return `${"=".repeat(80)}\n${name}\n${"=".repeat(80)}\n\n${texts.join("\n\n")}\n`;
}

const wordLists: Package[] = [
	{ name: "EFF's Long Wordlist", folder: "../internal/journal/words/eff" },
	{ name: "Common passwords from SecLists 2026.2", folder: "../internal/journal/words/common" },
];

const { output } = (await build()) as Rolldown.RolldownOutput;
const packages = [...goModules(), ...wordLists, ...npmPackages(output.filter((file) => file.type === "chunk"))];
packages.sort((a, b) => (a.name < b.name ? -1 : 1));
writeFileSync(
	"../THIRD-PARTY-NOTICES.txt",
	["Deer Dairy contains the following third-party software.\n", ...packages.map(notice)].join("\n"),
);
