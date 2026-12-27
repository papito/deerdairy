import { closeHistory } from "@milkdown/kit/prose/history";
import { Fragment, type Node, Slice } from "@milkdown/kit/prose/model";
import { type Command, NodeSelection, Plugin, PluginKey, TextSelection, type Transaction } from "@milkdown/kit/prose/state";
import { dropPoint } from "@milkdown/kit/prose/transform";
import type { EditorView, NodeViewConstructor } from "@milkdown/kit/prose/view";
import { $prose } from "@milkdown/kit/utils";
import { attachmentIn, imageAddress, type TextImage } from "../addresses.ts";
import { mountPicture } from "../images/pictures.svelte.ts";
import type { Place } from "../uploads.svelte.ts";
import type { Options } from "./editor.ts";

/** Returns the images in order. */
export function imagesIn(doc: Node) {
	const found: (TextImage & { position: number })[] = [];
	doc.descendants(({ type, attrs }, position) => void (type.name === "image" && found.push({ id: attachmentIn(attrs.src)!, description: attrs.alt, position })));
	return found;
}

export function onlyImage({ content }: Slice): Node | undefined {
	const node = content.childCount === 1 ? content.firstChild! : undefined;
	return node?.type.name === "image" ? node : node && onlyImage(new Slice(node.content, 0, 0));
}

/**
 * Puts an image into a paragraph of its own, at a position or, where a paragraph is not possible, near it. If the cursor is there, it
 * moves behind the image. Returns the position behind the image.
 */
export function putImage(tr: Transaction, position: number, image: Node): number {
	const paragraph = image.type.schema.nodes.paragraph!;
	const hasCursor = tr.selection.empty && tr.selection.head === position;
	const block = paragraph.create(null, image);
	const $position = tr.doc.resolve(position);
	let start = position + 1;
	if ($position.parent.type === paragraph && position > $position.start() && position < $position.end()) tr.split(position);
	else start = dropPoint(tr.doc, position, new Slice(Fragment.from(block), 0, 0)) ?? tr.doc.content.size;
	const end = start + block.nodeSize;
	closeHistory(tr).insert(start, block);
	if (hasCursor) {
		if (!tr.doc.resolve(end).nodeAfter?.isTextblock) tr.insert(end, paragraph.create());
		tr.setSelection(TextSelection.create(tr.doc, end + 1));
	}
	return end;
}

export function takeImage(tr: Transaction, position: number): Transaction {
	const $position = tr.doc.resolve(position);
	const index = $position.index(-1);
	const isAlone = $position.parent.childCount === 1 && $position.node(-1).canReplace(index, index + 1);
	closeHistory(tr);
	return isAlone ? tr.delete($position.before(), $position.after()) : tr.delete(position, position + 1);
}

const places = new PluginKey<Map<Place, number>>("places");

const rememberPlaces = $prose(() => new Plugin<Map<Place, number>>({
	key: places,
	state: {
		init: () => new Map(),
		apply(tr, held) {
			const moved = new Map([...held].map(([place, position]) => [place, tr.mapping.map(position)]));
			const changed = tr.getMeta(places);
			return changed ? moved.set(changed.place, changed.position) : moved;
		},
	},
}));

/** The place moves with the text around it. */
export function holdPlace(view: EditorView, position: number): Place {
	const place: Place = {
		take(file) {
			if (!view.editable) return false;
			const { state } = view;
			const image = state.schema.nodes.image!.create({ src: imageAddress(file) });
			const { tr } = state;
			const end = putImage(tr, places.getState(state)!.get(place)!, image);
			view.dispatch(tr.setMeta(places, { place, position: end }));
			return true;
		},
	};
	view.dispatch(view.state.tr.setMeta(places, { place, position }));
	return place;
}

export const enlargeSelected = ({ onenlarge }: Options): Command => ({ selection, doc }) => {
	const index = selection instanceof NodeSelection ? imagesIn(doc).findIndex(({ position }) => position === selection.from) : -1;
	if (index >= 0) onenlarge(index);
	return index >= 0;
};

const imageView = ({ isEditable, fileOf, onenlarge }: Options): NodeViewConstructor => (node, view, getPosition) => {
	const { src, alt } = node.attrs;
	const dom = document.createElement("span");
	dom.className = "image";
	const enlarge = () => onenlarge(imagesIn(view.state.doc).findIndex(({ position }) => position === getPosition()));
	const picture = mountPicture(dom, "entry", alt, {
		file: () => fileOf(attachmentIn(src)!),
		// In a text that can be changed, the arrow keys reach the image, and Tab has to leave the text.
		onenlarge: () => (isEditable() ? undefined : enlarge),
	});
	const isOnButton = ({ target }: Event) => !!(target as Element).closest("button");
	dom.addEventListener("click", (event) => {
		if (!isEditable() || event.metaKey || event.ctrlKey || isOnButton(event)) return;
		// Otherwise, the next thing that the writer types would replace the image.
		view.dispatch(view.state.tr.setSelection(TextSelection.create(view.state.doc, getPosition()! + 1)));
		enlarge();
	});
	return {
		dom,
		update(now) {
			if (now.type !== node.type || now.attrs.src !== src) return false;
			picture.describe(now.attrs.alt);
			return true;
		},
		stopEvent: isOnButton,
		ignoreMutation: () => true,
		destroy: picture.destroy,
	};
};

export const images = (options: Options) => [rememberPlaces, $prose(() => new Plugin({ props: { nodeViews: { image: imageView(options) } } }))];
