import { Editor, parserCtx, schemaCtx } from "@milkdown/kit/core";
import { DOMSerializer } from "@milkdown/kit/prose/model";
import { markdown, withText } from "./markdown.ts";

/** An editor that is never shown. It is shared, because making one takes longer than showing a text. */
const reader = Editor.make().enableView(false).config(withText("")).use(markdown).create();

/** Long texts take milliseconds each, and scrolling must stay smooth while many of them are formatted. */
const [leastTime, mostTime] = [8, 50]; // per frame

const waiting = new Map<HTMLElement, { text: string; onshown: () => void }>();
let isWorking = false;

/** Fills an element with the same elements as the editor has. They cannot be changed. What is near the window comes first. */
export function show(element: HTMLElement, text: string, onshown: () => void) {
	waiting.set(element, { text, onshown });
	void work();
	return () => void waiting.delete(element);
}

async function work() {
	if (isWorking) return;
	isWorking = true;
	const { ctx } = await reader;
	const parse = ctx.get(parserCtx);
	const serializer = DOMSerializer.fromSchema(ctx.get(schemaCtx));
	let time = leastTime;
	while (waiting.size > 0) {
		const end = performance.now() + time;
		const distances = new Map([...waiting.keys()].map((element) => [element, distance(element)]));
		for (const element of [...waiting.keys()].sort((a, b) => distances.get(a)! - distances.get(b)!)) {
			const { text, onshown } = waiting.get(element)!;
			waiting.delete(element);
			element.classList.remove("raw");
			const content = serializer.serializeFragment(parse(text).content) as DocumentFragment;
			for (const box of content.querySelectorAll("input")) box.disabled = true;
			element.replaceChildren(content);
			onshown();
			if (performance.now() > end) break;
		}
		const start = performance.now();
		await new Promise(requestAnimationFrame);
		// Where drawing a frame takes long, a little more work in each one finishes many times sooner.
		time = Math.min(Math.max(leastTime, (performance.now() - start) / 8), mostTime);
	}
	isWorking = false;
}

/** How far an element is from the window, in pixels. */
function distance(element: HTMLElement) {
	const { top, bottom } = element.getBoundingClientRect();
	return Math.max(0, top - innerHeight, -bottom);
}
