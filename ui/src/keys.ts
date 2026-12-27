import { m } from "./paraglide/messages.js";

const isMac = navigator.platform.startsWith("Mac");
const isSafari = navigator.vendor.startsWith("Apple");
const symbols: Record<string, string> = { Mod: "⌘", Alt: "⌥", Shift: "⇧" };

/** Writes keys such as "Mod+Shift+B" as they are called on this computer. */
export function showKeys(keys: string) {
	if (!isMac) return keys.replace("Mod", "Ctrl");
	return keys.split("+").map((key) => symbols[key] ?? (key.length > 1 ? ` ${key}` : key)).join("").trim();
}

type Shortcut = { keys: string; label: () => string };

/** Single keys that work while the writer is not typing. */
export const pageShortcuts = [
	{ keys: "N", label: m.entry_new },
	{ keys: "/", label: m.search },
	{ keys: "T", label: m.today },
	{ keys: "L", label: m.lock },
	{ keys: "?", label: m.shortcuts_show },
] as const satisfies Shortcut[];

export type PageShortcut = (typeof pageShortcuts)[number]["keys"];

export const calendarKeys: Shortcut[] = [
	{ keys: "← →", label: m.key_day },
	{ keys: "↑ ↓", label: m.key_week },
	{ keys: "Page Up, Page Down", label: m.key_month },
	{ keys: "Home, End", label: m.key_week_end },
	{ keys: "Enter", label: m.key_open_day },
	{ keys: "Shift", label: m.key_range },
];

/** Those that have no button in the toolbar. */
export const editorKeys: Shortcut[] = [
	{ keys: "Mod+Alt+0", label: m.key_paragraph },
	{ keys: "Shift+Enter", label: m.key_line },
	{ keys: "Mod+]", label: m.key_indent },
	{ keys: "Mod+[", label: m.key_outdent },
	{ keys: "Mod+Enter", label: m.key_task },
	{ keys: isSafari ? "Mod+Alt+Shift+V" : "Mod+Shift+V", label: m.key_paste_plain },
	{ keys: "Mod+Z", label: m.key_undo },
	{ keys: "Mod+Shift+Z", label: m.key_redo },
	{ keys: "Enter", label: m.key_image },
	{ keys: "Escape", label: m.key_leave },
];

/** For the key that ends the composition of a character, Safari reports only this. */
const composing = 229;

/** Tells whether the key belongs to an input method. */
export const isComposing = (event: KeyboardEvent) => event.isComposing || event.keyCode === composing;

/** Fields, menus and dialogs need the letters for themselves. */
const busy = "input:not([type='checkbox']), select, textarea, [contenteditable='true'], [role='listbox'], [role='menu'], dialog";

/** These need Shift on some keyboards but not on others, and look different on a few. */
const signs: Record<string, PageShortcut> = { "/": "/", "／": "/", "?": "?", "？": "?", "؟": "?" };

/** Returns the shortcut that was pressed, unless the key belongs to something else on the page. */
export function pressedShortcut(event: KeyboardEvent): PageShortcut | undefined {
	const { key, code, target } = event;
	if (event.defaultPrevented || event.repeat || isComposing(event)) return;
	if (event.ctrlKey || event.metaKey || event.altKey || event.getModifierState("AltGraph")) return;
	if ((target as Element).closest?.(busy) || document.querySelector("dialog[open]")) return;
	if (signs[key] || event.shiftKey) return signs[key];
	// On a keyboard for another alphabet, the place of the key counts, because it has no Latin letter.
	const isOther = /^\p{L}$/u.test(key) && !/^\p{Script=Latin}$/u.test(key);
	const letter = (isOther ? code.replace("Key", "") : key).toUpperCase();
	return pageShortcuts.find(({ keys }) => keys === letter)?.keys;
}
