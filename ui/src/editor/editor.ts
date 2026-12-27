import { commandsCtx, Editor, editorViewCtx, editorViewOptionsCtx, rootCtx } from "@milkdown/kit/core";
import type { Ctx } from "@milkdown/kit/ctx";
import { clipboard } from "@milkdown/kit/plugin/clipboard";
import { history } from "@milkdown/kit/plugin/history";
import {
	codeLineEndPlugin, type CommonmarkFormat, createCodeBlockCommand, createCodeBlockInputRule, emphasisStarInputRule,
	emphasisUnderscoreInputRule, getCommonmarkFormat, hardbreakClearMarkPlugin, hardbreakFilterNodes, hardbreakFilterPlugin,
	headingBreakPlugin, inlineCodeInputRule, insertHardbreakCommand, liftFirstListItemCommand,
	bulletListSchema, liftListItemCommand, listItemSchema, removeLinkCommand, setLinkCommand, sinkListItemCommand, strongInputRule,
	toggleBlockquoteCommand, toggleBulletListCommand, toggleEmphasisCommand, toggleInlineCodeCommand, toggleList, toggleOrderedListCommand,
	toggleStrongCommand, turnIntoTextCommand, wrapInBlockquoteInputRule, wrapInBulletListInputRule, wrapInHeadingCommand,
	wrapInHeadingInputRule, wrapInOrderedListInputRule,
} from "@milkdown/kit/preset/commonmark";
import {
	strikethroughInputRule, strikethroughSchema, toggleStrikethroughCommand, toggleTaskCheckedCommand, wrapInTaskListInputRule,
} from "@milkdown/kit/preset/gfm";
import { findParent, isMarkActive } from "@milkdown/kit/prose";
import { chainCommands } from "@milkdown/kit/prose/commands";
import { dropCursor } from "@milkdown/kit/prose/dropcursor";
import { gapCursor } from "@milkdown/kit/prose/gapcursor";
import { isHistoryTransaction } from "@milkdown/kit/prose/history";
import { InputRule } from "@milkdown/kit/prose/inputrules";
import { keymap } from "@milkdown/kit/prose/keymap";
import { Fragment, type Mark, type Node, type ResolvedPos, type Schema, Slice } from "@milkdown/kit/prose/model";
import { splitListItem } from "@milkdown/kit/prose/schema-list";
import { AllSelection, type Command, EditorState, type NodeSelection, Plugin, PluginKey, Selection, TextSelection, type Transaction } from "@milkdown/kit/prose/state";
import type { EditorView } from "@milkdown/kit/prose/view";
import { type $Command, $inputRule, $pasteRule, $prose } from "@milkdown/kit/utils";
import type { TextImage } from "../addresses.ts";
import { m } from "../paraglide/messages.js";
import type { Attachment } from "../server.svelte.ts";
import type { Place } from "../uploads.svelte.ts";
import { enlargeSelected, holdPlace, images, imagesIn, onlyImage, putImage, takeImage } from "./images.ts";
import { markdown, preparePasted, readText, whiteSpaceAtEnd, withText } from "./markdown.ts";

/** What the toolbar shows about the selection. */
export type Format = CommonmarkFormat & { strikethrough: boolean; isTask: boolean };

export type Options = {
	text: string;
	isEditable: () => boolean;
	isSpellChecked: () => boolean;
	/** How many pixels at the top of the window are covered. */
	coveredHeight: () => number;
	fileOf: (id: string) => Attachment;
	/** The document has changed, perhaps by undo or redo. Reading it takes time, so only its images are passed on. */
	onchange: (images: TextImage[], isUndone: boolean) => void;
	onfiles: (data: DataTransfer, place: Place) => void;
	onenlarge: (index: number) => void;
	onformat: (format: Format) => void;
	onlink: () => void;
	onescape: () => void;
};

const commands = [
	toggleStrongCommand, toggleEmphasisCommand, toggleStrikethroughCommand, toggleInlineCodeCommand, setLinkCommand, removeLinkCommand,
	turnIntoTextCommand, wrapInHeadingCommand, toggleBulletListCommand, toggleOrderedListCommand, sinkListItemCommand, liftListItemCommand,
	liftFirstListItemCommand, toggleTaskCheckedCommand, toggleBlockquoteCommand, createCodeBlockCommand, insertHardbreakCommand,
];

const behavior = [codeLineEndPlugin, hardbreakClearMarkPlugin, hardbreakFilterNodes, hardbreakFilterPlugin, headingBreakPlugin];

const findTask = findParent((node) => node.type.name === "list_item" && node.attrs.checked !== null);

/** Selecting everything selects the document itself, and not the text in it. */
function textIn({ selection }: EditorState): Selection {
	return selection instanceof AllSelection ? TextSelection.between(selection.$from, selection.$to) : selection;
}

function readFormat(ctx: Ctx): Format {
	const current = ctx.get(editorViewCtx).state;
	const state = EditorState.create({ doc: current.doc, storedMarks: current.storedMarks, selection: textIn(current) });
	return {
		...getCommonmarkFormat(ctx, state),
		strikethrough: isMarkActive(state, strikethroughSchema.type(ctx)),
		isTask: !!findTask(state.selection.$from),
	};
}

/** Puts a divider after the block with the cursor, or in place of an empty one, and the cursor after it. */
function putDivider(tr: Transaction): Transaction {
	const { $to } = tr.selection;
	const { hr, paragraph } = tr.doc.type.schema.nodes;
	const isReplaced = $to.parent.type === paragraph && $to.parent.childCount === 0 && !($to.node(-1).type.name === "list_item" && $to.index(-1) === 0);
	const from = isReplaced ? $to.before() : $to.depth ? $to.after() : $to.pos;
	tr.replaceWith(from, isReplaced ? $to.after() : from, [hr!.create(), paragraph!.create()]);
	return tr.setSelection(TextSelection.create(tr.doc, from + 2));
}

const typedDivider = $inputRule(() => new InputRule(/^(---|___|\*\*\*)$/, ({ tr }, _match, start, end) => putDivider(tr.delete(start, end))));

const typingRules = [
	wrapInHeadingInputRule, wrapInBlockquoteInputRule, wrapInBulletListInputRule, wrapInOrderedListInputRule, wrapInTaskListInputRule,
	createCodeBlockInputRule, strongInputRule, emphasisStarInputRule, emphasisUnderscoreInputRule,
	strikethroughInputRule, inlineCodeInputRule, typedDivider,
];

/** What the writer can do with the selected text. */
function actionsOf(ctx: Ctx) {
	const commands = ctx.get(commandsCtx);
	const call = <T>({ key }: $Command<T>, payload?: T) => commands.call(key, payload);
	const toggleTasks = toggleList(listItemSchema.type(ctx), {
		listType: bulletListSchema.type(ctx),
		convertList: false,
		isKind: (item) => item.attrs.checked !== null,
		itemAttrs: ({ attrs }) => ({ ...attrs, checked: attrs.checked ?? false }),
	});
	const toggleHeading = (level: number) => () =>
		readFormat(ctx).headingLevel === level ? call(turnIntoTextCommand) : call(wrapInHeadingCommand, level);
	// Only a paragraph can become part of a list.
	const orAsParagraph = (toggle: () => boolean) => () => toggle() || (call(turnIntoTextCommand) && toggle());
	return {
		heading1: toggleHeading(1),
		heading2: toggleHeading(2),
		heading3: toggleHeading(3),
		bold: () => call(toggleStrongCommand),
		italic: () => call(toggleEmphasisCommand),
		strikethrough: () => call(toggleStrikethroughCommand),
		code: () => call(toggleInlineCodeCommand),
		bulletList: orAsParagraph(() => call(toggleBulletListCommand)),
		orderedList: orAsParagraph(() => call(toggleOrderedListCommand)),
		taskList: orAsParagraph(() => commands.inline(toggleTasks)),
		quote: () => call(toggleBlockquoteCommand),
		codeBlock: () => (readFormat(ctx).block === "code_block" ? call(turnIntoTextCommand) : call(createCodeBlockCommand)),
		divider: () => commands.inline((state, dispatch) => (dispatch?.(putDivider(state.tr).scrollIntoView()), true)),
	};
}

export type Action = keyof ReturnType<typeof actionsOf>;

/** Returns a function that runs an action. That function returns false if the action is not possible here. */
function runnerOf(ctx: Ctx) {
	const actions = actionsOf(ctx);
	return (action: Action) => {
		const { state, dispatch } = ctx.get(editorViewCtx);
		if (state.selection instanceof AllSelection) dispatch(state.tr.setSelection(textIn(state)));
		return actions[action]();
	};
}

/** Without this, a new item after a finished task would be finished too. */
const splitTask: Command = (state, dispatch, view) => {
	const task = findTask(state.selection.$from);
	return !!task && splitListItem(task.node.type, { ...task.node.attrs, checked: false })(state, dispatch, view);
};

/** After a code block at the end, there would be no place to go on writing. */
const leaveLastBlock: Command = ({ doc, selection, schema, tr }, dispatch) => {
	const { $to } = selection;
	if ($to.parent.type.name === "paragraph" || $to.end() !== doc.content.size - $to.depth) return false;
	tr.insert(doc.content.size, schema.nodes.paragraph!.create());
	dispatch?.(tr.setSelection(Selection.atEnd(tr.doc)).scrollIntoView());
	return true;
};

const backToParagraph = (ctx: Ctx): Command => ({ selection: { empty, $from } }) =>
	empty && $from.parentOffset === 0 && ["heading", "code_block"].includes($from.parent.type.name) && ctx.get(commandsCtx).call(turnIntoTextCommand.key);

const keys = (options: Options) => $prose((ctx) => {
	const run = runnerOf(ctx);
	const on = (action: Action) => () => run(action);
	const call = ({ key }: $Command<any>): Command => () => ctx.get(commandsCtx).call(key);
	return keymap({
		"Mod-b": on("bold"),
		"Mod-i": on("italic"),
		"Mod-e": on("code"),
		"Mod-Alt-x": on("strikethrough"),
		"Mod-k": () => (options.onlink(), true),
		"Mod-Alt-0": call(turnIntoTextCommand),
		"Mod-Alt-1": on("heading1"),
		"Mod-Alt-2": on("heading2"),
		"Mod-Alt-3": on("heading3"),
		"Mod-Alt-7": on("orderedList"),
		"Mod-Alt-8": on("bulletList"),
		"Mod-Alt-9": on("taskList"),
		"Mod-Alt-c": on("codeBlock"),
		"Mod-Shift-b": on("quote"),
		"Mod-]": call(sinkListItemCommand),
		"Mod-[": call(liftListItemCommand),
		"Mod-Enter": call(toggleTaskCheckedCommand),
		"Shift-Enter": call(insertHardbreakCommand),
		Enter: chainCommands(enlargeSelected(options), splitTask, (state, dispatch, view) => splitListItem(listItemSchema.type(ctx))(state, dispatch, view)),
		Backspace: chainCommands(backToParagraph(ctx), call(liftFirstListItemCommand)),
		ArrowDown: leaveLastBlock,
		Escape: () => (options.onescape(), true),
	});
});

const linesOf = (text: string, schema: Schema, marks?: readonly Mark[]) =>
	text.split("\n").flatMap((line, i) => [...(i ? [schema.nodes.hardbreak!.create()] : []), ...(line ? [schema.text(line, marks)] : [])]);

/** Pasted text that the editor does not format is ordinary text, which the writer can change. */
function rawToText(fragment: Fragment, schema: Schema): Fragment {
	const nodes: Node[] = [];
	fragment.forEach((node) => {
		if (node.type.name === "raw") {
			nodes.push(schema.text(node.attrs.value, node.marks));
		} else if (node.type.name === "raw_block") {
			nodes.push(schema.nodes.paragraph!.create(null, linesOf(node.attrs.value, schema)));
		} else {
			nodes.push(node.isLeaf ? node : node.copy(rawToText(node.content, schema)));
		}
	});
	return Fragment.from(nodes);
}

const pastedText = $pasteRule(() => ({
	run: (slice, { state }) => new Slice(rawToText(slice.content, state.schema), slice.openStart, slice.openEnd),
}));

/** Plain text with every character and line break. Markdown in it is not formatted. */
function literally(text: string, position: ResolvedPos): Slice {
	const { schema } = position.doc.type;
	const isHeading = position.parent.type.name === "heading"; // which cannot contain a line break
	const paragraphs = text.replace(/\r\n?/g, "\n").split(isHeading ? /(?<=[^\n])\n\n(?!\n*$)|(?<=^[^\n]*)\n/ : /(?<=[^\n])\n\n(?!\n*$)/);
	const nodes = paragraphs.map((lines) => {
		const start = lines.replace(whiteSpaceAtEnd, "");
		const end = linesOf(lines.slice(start.length), schema, position.marks());
		const kept = end.map((node) => node.mark(schema.mark("kept").addToSet(node.marks)));
		return schema.nodes.paragraph!.create(null, [...linesOf(start, schema, position.marks()), ...kept]);
	});
	return new Slice(Fragment.from(nodes), 1, 1);
}

/** Word processors add a picture of a copied text, and file managers add the names of copied files. */
function hasOnlyFiles(data: DataTransfer | null, { size }: Slice): data is DataTransfer {
	if (!data?.files.length) return false;
	const lines = data.getData("text/plain").trim().split(/\r?\n/);
	return size === 0 || (lines.length === data.files.length && [...data.files].every(({ name }, i) => lines[i]!.endsWith(name)));
}

const input = (options: Options) => $prose(() => {
	let isPlain = false; // the pasted text has no HTML, or the writer is pasting without formatting
	return new Plugin({
		props: {
			transformPastedHTML(html) {
				isPlain = false;
				return preparePasted(html);
			},
			clipboardTextParser(text, position) {
				isPlain = true;
				return literally(text, position);
			},
			handleDrop(view, { dataTransfer, clientX, clientY }, slice, isMoved) {
				const { tr, doc, selection } = view.state;
				const position = view.posAtCoords({ left: clientX, top: clientY })?.pos ?? doc.content.size;
				// Browsers offer an image that is dragged from the page as a file too.
				if (!view.dragging && hasOnlyFiles(dataTransfer, slice)) {
					options.onfiles(dataTransfer, holdPlace(view, position));
					return true;
				}
				const image = onlyImage(slice);
				if (!image) return false;
				const { from } = (view.dragging as { node?: NodeSelection } | null)?.node ?? selection;
				if (isMoved && (position === from || position === from + 1)) return true;
				if (isMoved) takeImage(tr, from);
				putImage(tr, tr.mapping.map(position), image);
				view.dispatch(tr);
				return true;
			},
			handlePaste(view, { clipboardData }, slice) {
				if (hasOnlyFiles(clipboardData, slice)) {
					options.onfiles(clipboardData, holdPlace(view, view.state.selection.to));
					return true;
				}
				// Otherwise, the browser itself would try to paste a picture, or the selected text would be replaced with nothing.
				if (slice.size === 0) return true;
				const image = onlyImage(slice);
				if (image) {
					const tr = view.state.tr.deleteSelection();
					putImage(tr, tr.selection.from, image);
					view.dispatch(tr.scrollIntoView());
					return true;
				}
				const { $from } = view.state.selection;
				if ($from.parent.type.spec.code) return false;
				// VS Code adds HTML with its colors even to plain text.
				const isProse = /"mode":"(plaintext|markdown)"/.test(clipboardData!.getData("vscode-editor-data"));
				if (!isPlain && !isProse) return false;
				view.dispatch(view.state.tr.replaceSelection(isPlain ? slice : literally(clipboardData!.getData("text/plain"), $from)).scrollIntoView());
				return true;
			},
			handleDOMEvents: {
				/** Browsers replace a selected text with elements that have styles of their own, which the security policy forbids. */
				beforeinput(view, event) {
					const { inputType, data } = event;
					const { from, to, empty } = view.state.selection;
					if (empty || inputType !== "insertText" || !data) return false;
					const insert = () => view.state.tr.insertText(data).scrollIntoView();
					if (!view.someProp("handleTextInput", (handle) => handle(view, from, to, data, insert))) view.dispatch(insert());
					event.preventDefault();
					return true;
				},
			},
		},
	});
});

const taskOf = (view: EditorView, box: EventTarget | null) =>
	box instanceof HTMLInputElement ? findTask(view.state.doc.resolve(view.posAtDOM(box.nextElementSibling!, 0))) : undefined;

const mouse = $prose(() => new Plugin({
	props: {
		markViews: {
			/** Browsers connect to the address of a link as soon as the mouse is pressed, even if that only moves the cursor. */
			link({ attrs: { href, title } }) {
				const dom = document.createElement("a");
				dom.setAttribute("role", "link");
				dom.dataset.href = href;
				if (title) dom.dataset.title = title;
				dom.title = title ? `${title}\n${href}` : href;
				return { dom };
			},
		},
		handleDOMEvents: {
			// Keeps the focus and the selection in the text.
			mousedown: (_view, event) => event.target instanceof HTMLInputElement && (event.preventDefault(), true),
			change(view, { target }) {
				const task = taskOf(view, target);
				if (task) view.dispatch(view.state.tr.setNodeAttribute(task.from, "checked", !task.node.attrs.checked));
				return !!task;
			},
			click(_view, event) {
				const link = (event.target as Element).closest("a");
				if (link && (event.metaKey || event.ctrlKey)) open(link.dataset.href, "_blank", "noopener,noreferrer");
				return false;
			},
		},
	},
}));

const lastChange = new PluginKey<{ isUndone: boolean }>("lastChange");

const reports = ({ onchange, onformat }: Options) => $prose((ctx) => new Plugin<{ isUndone: boolean }>({
	key: lastChange,
	state: {
		init: () => ({ isUndone: false }),
		apply: (tr) => ({ isUndone: isHistoryTransaction(tr.getMeta("appendedTransaction") ?? tr) }),
	},
	view: () => ({
		update({ state }, before) {
			if (!state.doc.eq(before.doc)) onchange(imagesIn(state.doc), lastChange.getState(state)!.isUndone);
			onformat(readFormat(ctx));
		},
	}),
}));

export async function createEditor(root: HTMLElement, options: Options) {
	const editor = await Editor.make()
		.config(withText(options.text))
		.config((ctx) => {
			ctx.set(rootCtx, root);
			ctx.set(editorViewOptionsCtx, {
				editable: options.isEditable,
				scrollThreshold: { left: 0, right: 0, bottom: 0, get top() { return options.coveredHeight(); } },
				scrollMargin: { left: 5, right: 5, bottom: 5, get top() { return options.coveredHeight() + 5; } },
				attributes: ({ doc }) => ({
					class: options.isEditable() && doc.childCount === 1 && doc.firstChild!.type.name === "paragraph" && doc.content.size === 2 ? "text empty" : "text",
					"aria-label": m.editor_label(),
					"aria-readonly": String(!options.isEditable()),
					"data-placeholder": m.editor_placeholder(),
					// Browsers can send text to a server to check, translate or complete it.
					spellcheck: String(options.isSpellChecked()),
					translate: "no",
					writingsuggestions: "false",
					autocorrect: "off",
				}),
			});
		})
		.use([keys(options), ...behavior, ...typingRules, ...commands, input(options), clipboard, pastedText, mouse, images(options), reports(options)].flat())
		.use([...markdown, ...history, $prose(() => gapCursor()), $prose(() => dropCursor({ color: false, class: "drop-cursor", width: 2 }))])
		.create();
	const { ctx } = editor;
	const view = ctx.get(editorViewCtx);
	const run = runnerOf(ctx);
	let wasUsed = false;
	view.dom.addEventListener("focus", () => (wasUsed = true));
	return {
		images: () => imagesIn(view.state.doc),
		/** Puts an image at the cursor, or at the end if the writer has not been in the text yet. */
		putImage(file: Attachment) {
			const { tr, doc, selection } = view.state;
			view.dispatch(tr.setSelection(wasUsed ? Selection.near(selection.$to) : Selection.atEnd(doc)));
			holdPlace(view, view.state.selection.to).take(file);
			view.focus();
			view.dispatch(view.state.tr.scrollIntoView());
		},
		takeImage: (index: number) => view.dispatch(takeImage(view.state.tr, imagesIn(view.state.doc)[index]!.position)),
		describeImage: (index: number, description: string) =>
			view.dispatch(view.state.tr.setNodeAttribute(imagesIn(view.state.doc)[index]!.position, "alt", description)),
		readText: () => readText(ctx),
		/** The text with its formatting, as the clipboard gets it when the writer copies in the editor. */
		readHTML: () => view.serializeForClipboard(new Slice(view.state.doc.content, 0, 0)).dom.innerHTML,
		countCharacters: () => view.state.doc.content.size,
		focus: () => view.focus(),
		run(action: Action) {
			run(action);
			view.focus();
		},
		/** Without a selected text, the address becomes the text of the link. */
		setLink(href: string) {
			ctx.get(commandsCtx).call(setLinkCommand.key, { href });
			view.focus();
		},
		removeLink() {
			ctx.get(commandsCtx).call(removeLinkCommand.key);
			view.focus();
		},
		/** Must be called when more of the window is covered. If the cursor was visible before, it stays visible. */
		keepCursorVisible() {
			if (!view.hasFocus() || view.composing) return;
			const { top, bottom } = view.coordsAtPos(view.state.selection.head);
			// In some browsers, what covers the window has also pushed the text down.
			if (bottom > 0 && top < innerHeight + options.coveredHeight()) view.dispatch(view.state.tr.scrollIntoView());
		},
		/** Must be called when the result of isEditable or isSpellChecked has changed. */
		update: () => view.setProps({}),
		destroy: () => editor.destroy(),
	};
}

export type TextEditor = Awaited<ReturnType<typeof createEditor>>;
