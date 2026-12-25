// Compiles the messages, and makes the test language from the English ones.
import { readFile, writeFile } from "node:fs/promises";
import { compile } from "@inlang/paraglide-js";

type Message = string | { match: Record<string, string> }[];

const accents: Record<string, string> = {
	A: "Á", E: "É", I: "Í", O: "Ó", U: "Ú", Y: "Ý", N: "Ñ", C: "Ç", S: "Š",
	a: "á", e: "é", i: "í", o: "ó", u: "ú", y: "ý", n: "ñ", c: "ç", s: "š",
};

// The brackets show whether a text is cut off, and reveal text that is not in the message file.
function lengthen(text: string) {
	const parts = text.split(/(\{[^}]*\})/); // every second one is a placeholder
	return `[${parts.map((part, i) => (i % 2 ? part : part.replace(/[a-z]/gi, longer))).join("")}]`;
}

function longer(letter: string) {
	const accented = accents[letter] ?? letter;
	return /[aeiou]/.test(letter) ? accented + letter : accented;
}

const translate = (message: Message) =>
	typeof message === "string"
		? lengthen(message)
		: message.map((variants) => ({
				...variants,
				match: Object.fromEntries(Object.entries(variants.match).map(([when, text]) => [when, lengthen(text)])),
			}));

const english: Record<string, Message> = JSON.parse(await readFile("messages/en.json", "utf8"));
const test = Object.fromEntries(Object.entries(english).map(([key, message]) => [key, translate(message)]));
await writeFile("messages/en-XA.json", JSON.stringify(test));

await compile({
	project: "./project.inlang",
	outdir: "./src/paraglide",
	outputStructure: "locale-modules",
	strategy: ["baseLocale"],
	isDevelopment: "false",
	emitTsDeclarations: true,
	emitReadme: false,
	emitGitIgnore: false,
	emitPrettierIgnore: false,
	includeEslintDisableComment: false,
});
