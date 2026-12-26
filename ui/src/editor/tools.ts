import { m } from "../paraglide/messages.js";
import type { Action } from "./editor.ts";

export type Tool = { name: Action | "link"; label: () => string; keys: string; isInline?: boolean };

export const tools: Tool[][] = [
	[
		{ name: "heading1", label: m.format_heading_1, keys: "Mod+Alt+1" },
		{ name: "heading2", label: m.format_heading_2, keys: "Mod+Alt+2" },
		{ name: "heading3", label: m.format_heading_3, keys: "Mod+Alt+3" },
	],
	[
		{ name: "bold", label: m.format_bold, keys: "Mod+B", isInline: true },
		{ name: "italic", label: m.format_italic, keys: "Mod+I", isInline: true },
		{ name: "strikethrough", label: m.format_strikethrough, keys: "Mod+Alt+X", isInline: true },
		{ name: "code", label: m.format_code, keys: "Mod+E", isInline: true },
		{ name: "link", label: m.format_link, keys: "Mod+K", isInline: true },
	],
	[
		{ name: "bulletList", label: m.format_bullet_list, keys: "Mod+Alt+8" },
		{ name: "orderedList", label: m.format_ordered_list, keys: "Mod+Alt+7" },
		{ name: "taskList", label: m.format_task_list, keys: "Mod+Alt+9" },
	],
	[
		{ name: "quote", label: m.format_quote, keys: "Mod+Shift+B" },
		{ name: "codeBlock", label: m.format_code_block, keys: "Mod+Alt+C" },
		{ name: "divider", label: m.format_divider, keys: "" },
	],
];
