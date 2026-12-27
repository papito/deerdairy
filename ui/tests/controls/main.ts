import { mount, unmount } from "svelte";
import "../../src/design.css";
import Editor from "../../src/editor/Editor.svelte";
import Text from "../../src/editor/Text.svelte";
import { overwriteGetLocale, type Locale } from "../../src/paraglide/runtime.js";
import Controls from "./Controls.svelte";

overwriteGetLocale(() => document.documentElement.lang as Locale);
mount(Controls, { target: document.body });

const fileOf = (id: string) => ({ id, name: "", type: "", size: 0, image: true });

async function whenShown(target: HTMLElement) {
	while (!target.querySelector(".text:not(.raw)")?.firstChild) await new Promise((resolve) => setTimeout(resolve));
	return target.querySelector<HTMLElement>(".text")!;
}

/** Opens a text in the editor of the app, without the app around it. */
async function openEditor(text: string) {
	const target = document.body.appendChild(document.createElement("section"));
	let changes = 0;
	const editor = mount(Editor, { target, props: { text, editable: true, fileOf, onimages: () => {}, onchange: () => changes++, onfiles: () => {}, onenlarge: () => {}, onescape: () => {} } });
	const root = await whenShown(target);
	return {
		root,
		read: () => editor.readText(),
		countChanges: () => changes,
		/** Types at the end of a paragraph, as the browser would do it. */
		async type(paragraph: Element, typed: string) {
			const before = changes;
			root.focus();
			getSelection()!.selectAllChildren(paragraph);
			getSelection()!.collapseToEnd();
			document.dispatchEvent(new Event("selectionchange"));
			document.execCommand("insertText", false, typed);
			while (changes === before) await new Promise((resolve) => setTimeout(resolve));
		},
		async close() {
			await unmount(editor);
			target.remove();
		},
	};
}

/** Shows a text as a list of entries does. Returns the elements in it. */
async function showText(text: string) {
	const target = document.body.appendChild(document.createElement("section"));
	const shown = mount(Text, { target, props: { text } });
	const { innerHTML } = await whenShown(target);
	await unmount(shown);
	target.remove();
	return innerHTML;
}

const helpers = { openEditor, showText };
Object.assign(window, helpers);

declare global {
	interface Window extends Readonly<typeof helpers> {}
}
