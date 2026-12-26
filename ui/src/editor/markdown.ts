import {
	defaultValueCtx, documentSerializerCtx, editorStateCtx, markdownSourceKey, preserveSourceCtx, remarkStringifyOptionsCtx,
} from "@milkdown/kit/core";
import type { Ctx } from "@milkdown/kit/ctx";
import {
	blockquoteAttr, blockquoteSchema, bulletListAttr, bulletListSchema, codeBlockAttr, codeBlockSchema, docSchema, emphasisAttr,
	emphasisSchema, hardbreakAttr, hardbreakSchema, headingAttr, headingIdGenerator, headingSchema, hrAttr, hrSchema, inlineCodeAttr,
	inlineCodeSchema, linkAttr, linkSchema, listItemAttr, listItemSchema, orderedListAttr, orderedListSchema, paragraphAttr,
	paragraphSchema, remarkLineBreak, remarkMarker, strongAttr, strongSchema, textSchema,
} from "@milkdown/kit/preset/commonmark";
import { strikethroughAttr, strikethroughSchema } from "@milkdown/kit/preset/gfm";
import { Fragment, type Node, type TagParseRule } from "@milkdown/kit/prose/model";
import type { MarkdownNode, NodeSchema } from "@milkdown/kit/transformer";
import { $node, $remark } from "@milkdown/kit/utils";
import { gfmStrikethroughFromMarkdown, gfmStrikethroughToMarkdown } from "mdast-util-gfm-strikethrough";
import { gfmTaskListItemFromMarkdown, gfmTaskListItemToMarkdown } from "mdast-util-gfm-task-list-item";
import { gfmStrikethrough } from "micromark-extension-gfm-strikethrough";
import { gfmTaskListItem } from "micromark-extension-gfm-task-list-item";
import { SKIP, visit } from "unist-util-visit";
import { isAllowedAddress } from "../addresses.ts";
import { m } from "../paraglide/messages.js";

/** Markdown as in CommonMark, with strikethrough and task lists. */
const dialect = $remark("dialect", () => function () {
	const data = this.data();
	(data.micromarkExtensions ??= []).push(gfmStrikethrough(), gfmTaskListItem());
	(data.fromMarkdownExtensions ??= []).push(gfmStrikethroughFromMarkdown(), gfmTaskListItemFromMarkdown());
	(data.toMarkdownExtensions ??= []).push(gfmStrikethroughToMarkdown(), gfmTaskListItemToMarkdown(), {
		// Without this, <1@example.com> would become a link and lose its brackets.
		unsafe: [{ character: "<", after: "[^\\s<>@]*@", inConstruct: "phrasing" }],
	});
});

const start = (node: MarkdownNode) => node.position!.start.offset!;
const end = (node: MarkdownNode) => node.position!.end.offset!;
const hasText = (node: MarkdownNode): boolean => !!node.value || !!node.children?.some(hasText);

/**
 * Turns everything that the editor does not format into nodes that show its Markdown, so that nothing disappears from the
 * screen. Replaces links that are not allowed with their text.
 */
const keepUnknown = $remark("keepUnknown", () => () => (root, file) => {
	const tree = root as unknown as MarkdownNode;
	const source = String(file.value);
	const definitions = new Map<unknown, MarkdownNode>();
	visit(tree, "definition", (node: MarkdownNode) => {
		if (!definitions.has(node.identifier)) definitions.set(node.identifier, node);
	});
	visit(tree, (node: MarkdownNode, index: number | undefined, parent: MarkdownNode | undefined) => {
		if (!parent || index === undefined) return;
		if (node.type === "linkReference") {
			const { url, title } = definitions.get(node.identifier)!;
			Object.assign(node, { type: "link", url, title });
		}
		const isLink = node.type === "link" && hasText(node); // one without text would be invisible
		if (isLink && node.url && !isAllowedAddress(node.url as string)) {
			parent.children!.splice(index, 1, ...node.children!);
			return index;
		}
		if (!isLink && ["html", "definition", "image", "imageReference", "link"].includes(node.type)) {
			// In a quote, every line of the source starts with ">".
			const value = node.type === "html" ? node.value : source.slice(start(node), end(node)).replace(/\n[ \t>]*/g, "\n");
			const type = ["root", "blockquote", "listItem"].includes(parent.type) ? "raw_block" : "raw";
			parent.children![index] = { type, value, position: node.position };
			return SKIP;
		}
		if (node.type === "listItem" && node.checked != null) {
			// Markdown needs something after the box of a task, so an empty one is stored with a space.
			const text = node.children![0]?.children;
			if (text?.length === 1 && text[0]!.value === " ") text.pop();
		}
		return;
	});
	// The parser lets a heading begin at the definitions right before it.
	tree.children!.reduce((before, node) => {
		if (start(node) < before) node.position!.start.offset = before + source.slice(before).search(/\S|$/);
		return end(node);
	}, 0);
});

const rawSchema = (name: "raw" | "raw_block", tag: string): NodeSchema => ({
	atom: true,
	inline: name === "raw",
	group: name === "raw" ? "inline" : "block",
	attrs: { value: { validate: "string" } },
	parseDOM: [{ tag: `${tag}[data-raw]`, getAttrs: (dom) => ({ value: dom.dataset.raw }) }],
	toDOM: (node) => [tag, { "data-raw": node.attrs.value }, node.attrs.value],
	parseMarkdown: {
		match: (node) => node.type === name,
		runner: (state, node, type) => void state.addNode(type, { value: node.value as string }),
	},
	toMarkdown: {
		match: (node) => node.type.name === name,
		runner: (state, node) => void state.addNode("html", undefined, node.attrs.value),
	},
});

const raw = $node("raw", () => rawSchema("raw", "span"));
const rawBlock = $node("raw_block", () => rawSchema("raw_block", "div"));

const heading = headingSchema.extendSchema((prev) => (ctx) => ({
	...prev(ctx),
	attrs: { level: { default: 1, validate: "number" } },
	parseDOM: [1, 2, 3, 4, 5, 6].map((level) => ({ tag: `h${level}`, attrs: { level } })),
	// The title of the page is the only heading of the first level.
	toDOM: (node) => [`h${node.attrs.level}`, { "aria-level": Math.min(node.attrs.level + 1, 6) }, 0],
}));

const lineBreak = hardbreakSchema.extendSchema((prev) => (ctx) => ({
	...prev(ctx),
	parseDOM: [{ tag: "br[data-soft]", attrs: { isInline: true } }, { tag: "br" }],
	// A table or a poem would be hard to read on one line.
	toDOM: (node) => ["br", node.attrs.isInline ? { "data-soft": "" } : {}],
}));

const link = linkSchema.extendSchema((prev) => (ctx) => ({
	...prev(ctx),
	parseDOM: [
		{
			tag: "a[href]",
			getAttrs: (dom) => {
				const href = dom.getAttribute("href")!;
				return isAllowedAddress(href) && { href, title: dom.getAttribute("title") };
			},
		},
		{
			// The editor shows links like this. It reads them again when the browser changes their text by itself.
			tag: "a[data-href]",
			getAttrs: ({ dataset: { href, title = null } }) => isAllowedAddress(href!) && { href, title },
		},
	],
	toDOM: ({ attrs }) => ["a", { href: attrs.href, title: attrs.title, target: "_blank", rel: "noopener noreferrer" }, 0],
}));

/**
 * The security policy forbids styles in pasted HTML too. Google Docs and others use them for bold text, so they are kept in
 * another attribute. The cells and rows of a table are kept apart, because the editor has no tables.
 */
export const preparePasted = (html: string) =>
	html
		.replace(/<style[\s>][\s\S]*?<\/style>/gi, "")
		.replace(/<[a-z](?:"[^"]*"|'[^']*'|[^'">])*>/gi, (tag) => tag.replace(/\sstyle\s*=/gi, " data-style="))
		.replace(/<\/t[dh]>/gi, " $&")
		.replace(/<\/tr>(\s|<\/?(thead|tbody|tfoot)\b[^>]*>)*<tr\b[^>]*>\s*<t[dh]\b[^>]*>/gi, "$&<br>");

const styled = (pattern: RegExp): TagParseRule => ({ tag: "[data-style]", consuming: false, getAttrs: (dom) => pattern.test(dom.dataset.style!) && null });

const strong = strongSchema.extendSchema((prev) => (ctx) => ({
	...prev(ctx),
	parseDOM: [
		{ tag: "strong" },
		{ tag: "b", getAttrs: (dom) => !/font-weight:\s*(normal|400)/.test(dom.dataset.style ?? "") && null },
		styled(/font-weight:\s*(bold|[6-9]00)/),
	],
}));

const emphasis = emphasisSchema.extendSchema((prev) => (ctx) => ({
	...prev(ctx),
	parseDOM: [{ tag: "em" }, { tag: "i" }, styled(/font-style:\s*italic/)],
}));

const strikethrough = strikethroughSchema.extendSchema((prev) => (ctx) => ({
	...prev(ctx),
	parseDOM: [{ tag: "del" }, { tag: "s" }, { tag: "strike" }, styled(/text-decoration[^;]*line-through/)],
}));

const listItem = listItemSchema.extendSchema((prev) => (ctx) => {
	const { parseMarkdown, toMarkdown, ...plain } = prev(ctx);
	return {
		...plain,
		attrs: { spread: { default: false, validate: "boolean" }, checked: { default: null, validate: "boolean|null" } },
		parseDOM: [
			{
				tag: "li",
				getAttrs: (dom) => ({
					spread: dom.dataset.spread === "true",
					checked: dom.querySelector<HTMLInputElement>(":scope > input[type=checkbox], :scope > p:first-child > input[type=checkbox]")?.checked ?? null,
				}),
			},
		],
		toDOM: ({ attrs: { spread, checked } }) => {
			const attrs = { "data-spread": spread };
			if (checked === null) return ["li", attrs, 0];
			// The keyboard reaches the box with a shortcut, because Tab has to leave the editor.
			const box = { type: "checkbox", checked: checked ? "" : null, "aria-label": m.editor_task_done(), tabindex: "-1", contenteditable: "false" };
			return ["li", { ...attrs, class: "task" }, ["input", box], ["div", 0]];
		},
		parseMarkdown: {
			match: parseMarkdown.match,
			runner: (state, node, type) =>
				void state.openNode(type, { spread: !!node.spread, checked: (node.checked as boolean | null) ?? null }).next(node.children).closeNode(),
		},
		toMarkdown: {
			match: toMarkdown.match,
			runner: (state, { attrs: { spread, checked }, content }) => void state.openNode("listItem", undefined, { spread, checked }).next(content).closeNode(),
		},
	};
});

/** Everything that is needed to read and write Markdown. */
export const markdown = [
	docSchema, paragraphAttr, paragraphSchema, headingIdGenerator, headingAttr, headingSchema, heading, hardbreakAttr, hardbreakSchema,
	lineBreak, blockquoteAttr, blockquoteSchema, codeBlockAttr, codeBlockSchema, hrAttr, hrSchema, bulletListAttr, bulletListSchema,
	orderedListAttr, orderedListSchema, listItemAttr, listItemSchema, listItem, rawBlock, raw, emphasisAttr, emphasisSchema, emphasis, strongAttr,
	strongSchema, strong, strikethroughAttr, strikethroughSchema, strikethrough, inlineCodeAttr, inlineCodeSchema, linkAttr, linkSchema, link, textSchema,
	dialect, remarkMarker, keepUnknown, remarkLineBreak,
].flat();

export const withText = (text: string) => (ctx: Ctx) => {
	ctx.set(defaultValueCtx, text);
	ctx.set(preserveSourceCtx, true); // blocks that were not edited keep their Markdown
	const options = ctx.get(remarkStringifyOptionsCtx);
	ctx.set(remarkStringifyOptionsCtx, {
		...options,
		bullet: "-",
		handlers: {
			...options.handlers,
			// Milkdown writes white space at the start of a block as it is, which can turn the block into code.
			text: (node, parent, state, info) =>
				(/^$|[\r\n]$/.test(info.before) && !node.value.trim() ? state.safe(node.value, info) : options.handlers!.text!(node, parent, state, info)),
		},
	});
};

const isWhiteSpace = (node: Node) => /^[ \t\n]*$/.test(node.text!) && !node.marks.some((mark) => mark.type.spec.code);

/** An entry that looks empty has no content. */
function hasContent(node: Node): boolean {
	if (node.isText) return !isWhiteSpace(node);
	if (node.isLeaf) return node.type.name !== "hardbreak";
	return node.children.some(hasContent);
}

/** Markdown has no empty paragraphs. Those that are needed, for example in an empty list item, stay. */
function withoutEmptyParagraphs(node: Node): Node {
	if (node.isTextblock || node.isLeaf) return node;
	const first = node.type.name === "list_item" ? 1 : 0;
	const kept = node.children.filter((child, i) => i < first || child.type.name !== "paragraph" || hasContent(child)).map(withoutEmptyParagraphs);
	if (kept.length === 0) kept.push(node.firstChild!);
	const isSame = kept.length === node.childCount && kept.every((child, i) => child === node.child(i));
	return isSame ? node : node.copy(Fragment.from(kept));
}

/** The text of the editor as it has to be stored. */
export function readText(ctx: Ctx): string {
	const state = ctx.get(editorStateCtx);
	const sources = markdownSourceKey.getState(state)!;
	if (sources.current && state.doc.eq(sources.current.doc)) return sources.current.source;
	return hasContent(state.doc) ? ctx.get(documentSerializerCtx)(withoutEmptyParagraphs(state.doc), sources) : "";
}
