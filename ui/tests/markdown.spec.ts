import spec from "commonmark-spec";
import { m } from "../src/paraglide/messages.js";
import { expect } from "./app.ts";
import { test } from "./controls.ts";

const examples = spec.tests.map(({ markdown }) => markdown.replaceAll("→", "\t"));

test("every example of CommonMark comes back unchanged after opening, and after a change elsewhere", async ({ controls }) => {
	test.slow();
	expect(examples.length).toBeGreaterThan(600);
	const problems = await controls.evaluate(async (examples) => {
		const problems: string[][] = [];
		for (const text of examples) {
			const opened = await window.openEditor(text);
			if (opened.read() !== text || opened.countChanges() !== 0) problems.push(["opened", text, opened.read()]);
			await opened.close();

			const rest = `\n\n${text.replace(/^\s*\n/, "")}`;
			const edited = await window.openEditor(`Before.${rest}`);
			await edited.type(edited.root.firstElementChild!, " Edited.");
			if (edited.read() !== `Before. Edited.${rest}`) problems.push(["edited", rest, edited.read()]);
			await edited.close();
		}
		return problems;
	}, examples);
	expect(problems).toEqual([]);
});

test("a list shows every example of CommonMark like the editor", async ({ controls }) => {
	test.slow();
	const problems = await controls.evaluate(async (examples) => {
		const problems: string[][] = [];
		const simplify = (element: Element) => {
			for (const helper of element.querySelectorAll("[class^=ProseMirror]")) helper.remove();
			const html = element.innerHTML.replaceAll(/ (disabled|draggable|contenteditable)="[^"]*"/g, "");
			return html.replaceAll(/<a [^>]*?href="([^"]*)"[^>]*>/g, "<a $1>"); // the editor has no href, so that the browser does not know the address
		};
		for (const text of examples) {
			const editor = await window.openEditor(text);
			const shown = document.createElement("div");
			shown.innerHTML = await window.showText(text);
			const both = [simplify(shown), simplify(editor.root)];
			if (both[0] !== both[1]) problems.push([text, ...both]);
			await editor.close();
		}
		return problems;
	}, examples);
	expect(problems).toEqual([]);
});

const longEntry = `\uFEFF---
title: not front matter
---

A long day at the lake
======================

We left at six.\u0020\u0020
The road was empty, and Ana slept until the *second* bridge. 5 * 3 = 15, snake_case, 2 < 3 > 1, AT&T &amp; &copy; \\*not bold\\*

| Food  | Price |
|:------|------:|
| Soup  |  4,50 |
| Bread |  1,20 |

* Swim
* Read
    * The Summer Book
    * nothing else

+ [ ] Call Mom
+ [X] Water the garlic

1) first
2) second


   still second

<details>
<summary>Later</summary>

More **text** with <kbd>Esc</kbd> and a note.[^1]

</details>

[^1]: The note, with a [link][lake] and [Lake].

> Quote __bold__
continued lazily
> > deeper

![a lake](https://example.com/lake.jpg "The lake")

![At noon](attachments/0123456789abcdef0123456789abcdef.jpg 'At "noon"') between words, [![](attachments/0123456789abcdef0123456789abcdef.webp)](https://example.com)
and ![by *reference*][photo], ![photo].

* ![in a list](<attachments/0123456789abcdef0123456789abcdef.jpg>)
  > ![](attachments/0123456789abcdef0123456789abcdef.jpg)

[photo]: attachments/0123456789abcdef0123456789abcdef.jpg
[lake]: https://example.com/lake
  'With a title'
[Lake two]: <https://example.com/2>

~~~~js title="a.js"
const a = \`b\`;
~~~
~~~~

\tcode with a tab

***
日記を書く。**太字**です。 اليوم كان جميلاً. 🦌

<!-- a comment -->
~~old~~ ~one~ https://example.com www.example.com me@example.com
`;

for (const [name, text] of Object.entries({
	"with line ends of Unix": longEntry,
	"with line ends of Windows": longEntry.replaceAll("\n", "\r\n"),
	"with line ends of old Macs": longEntry.replaceAll("\n", "\r"),
	"without a line end at the end": longEntry.trimEnd(),
	"twenty times as long": longEntry.slice(1).repeat(20),
})) {
	test(`changing any paragraph of a long entry ${name} leaves the rest as it was`, async ({ controls }) => {
		const problems = await controls.evaluate(async (text) => {
			const problems: string[] = [];
			const opened = await window.openEditor(text);
			const count = Math.min(opened.root.childElementCount, 60);
			if (opened.read() !== text) problems.push(opened.read());
			await opened.close();
			for (let i = 0; i < count; i++) {
				const editor = await window.openEditor(text);
				const block = editor.root.children[i]!;
				if (block.matches("p, h1, h2")) {
					await editor.type(block, "NEW");
					const now = editor.read();
					// What was changed is one part of the text, so everything before and after it must be the same.
					let start = 0;
					while (now[start] === text[start]) start++;
					let end = 0;
					while (end < text.length - start && now.at(-1 - end) === text.at(-1 - end)) end++;
					const changed = now.slice(start, now.length - end);
					if (!now.includes("NEW") || /\n\s*\n/.test(changed.replaceAll(/\r\n?/g, "\n").trim())) problems.push(changed);
				}
				await editor.close();
			}
			return problems;
		}, text);
		expect(problems).toEqual([]);
	});
}

test("what the editor does not format is visible as it was written", async ({ controls }) => {
	const text = await controls.evaluate(async (text) => {
		const editor = await window.openEditor(text);
		const visible = `${editor.root.innerText}\n${[...editor.root.querySelectorAll("img")].map(({ alt }) => alt).join("\n")}`;
		await editor.close();
		return visible;
	}, longEntry);
	for (const part of [
		"| Food  | Price |\n|:------|------:|\n| Soup  |  4,50 |", "<details>", "<summary>Later</summary>", "<kbd>", "</kbd>", "[^1]",
		"[^1]: The note", '![a lake](https://example.com/lake.jpg "The lake")', "[photo]: attachments/0123456789abcdef0123456789abcdef.jpg", "[lake]: https://example.com/lake", "'With a title'",
		"[Lake two]: <https://example.com/2>", "<!-- a comment -->", "www.example.com", "At noon", "by reference", "photo", "in a list",
	]) {
		expect(text).toContain(part);
	}
});

test("images, HTML and line breaks stay when the text around them becomes code", async ({ controls }) => {
	const image = "![A *lake*](attachments/0123456789abcdef0123456789abcdef.jpg)";
	const text = await controls.evaluate(async ([text, code]) => {
		const editor = await window.openEditor(text);
		editor.root.focus();
		getSelection()!.selectAllChildren(editor.root);
		document.dispatchEvent(new Event("selectionchange"));
		editor.root.closest("section")!.querySelector<HTMLElement>(`[aria-label="${code}"]`)!.click();
		const now = editor.read();
		await editor.close();
		return now;
	}, [`At ${image} noon, <kbd>Esc</kbd>\nand\n\n${image}\n`, m.format_code()] as const);
	expect(text).toBe(`\`At \`${image.replaceAll("*", "")}\`  noon,  \`<kbd>\`Esc\`</kbd>\n\`and\`\n\n${image}\n`);
});

test("an entry that looks empty is empty", async ({ controls }) => {
	const texts = await controls.evaluate(async () => {
		const editor = await window.openEditor("x");
		const texts: string[] = [];
		const press = (init: KeyboardEventInit) => editor.root.dispatchEvent(new KeyboardEvent("keydown", { ...init, bubbles: true, cancelable: true }));
		editor.root.focus();
		getSelection()!.selectAllChildren(editor.root);
		document.dispatchEvent(new Event("selectionchange"));
		press({ key: "Backspace", keyCode: 8 });
		texts.push(editor.read());
		press({ key: "Enter", keyCode: 13 });
		press({ key: "Enter", keyCode: 13 });
		texts.push(editor.read());
		press({ key: "Enter", shiftKey: true, keyCode: 13 });
		texts.push(editor.read());
		await editor.close();
		return texts;
	});
	expect(texts).toEqual(["", "", ""]);
});
