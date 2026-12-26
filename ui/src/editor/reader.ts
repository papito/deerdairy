import { Editor, parserCtx, schemaCtx } from "@milkdown/kit/core";
import { DOMSerializer } from "@milkdown/kit/prose/model";
import { markdown, withText } from "./markdown.ts";

/** An editor that is never shown. It is shared, because making one takes longer than showing a text. */
const reader = Editor.make().enableView(false).config(withText("")).use(markdown).create();

/** Makes the same elements as the editor. They cannot be changed. */
export async function render(text: string): Promise<DocumentFragment> {
	const { ctx } = await reader;
	const content = DOMSerializer.fromSchema(ctx.get(schemaCtx)).serializeFragment(ctx.get(parserCtx)(text).content) as DocumentFragment;
	for (const box of content.querySelectorAll("input")) box.disabled = true;
	return content;
}
