<script lang="ts">
	import { attachmentIn, type TextImage } from "../addresses.ts";
	import { mountPicture } from "../images/pictures.svelte.ts";
	import type { Attachment } from "../server.svelte.ts";
	import { show } from "./reader.ts";
	import "./text.css";

	type Props = {
		text: string;
		/** Without it, the text has no images. */
		images?: {
			fileOf: (id: string) => Attachment;
			onfound: (images: TextImage[]) => void;
			onenlarge: (index: number) => void;
		};
	};

	const { text, images }: Props = $props();

	function fill(element: HTMLElement) {
		const pictures: { destroy: () => void }[] = [];
		const stop = show(element, text, () => {
			if (!images) return;
			const { fileOf, onfound, onenlarge } = images;
			const found = [...element.querySelectorAll<HTMLImageElement>("img[data-image]")].map((image) => ({ image, id: attachmentIn(image.dataset.image!)!, description: image.alt }));
			onfound(found.map(({ id, description }) => ({ id, description })));
			for (const [index, { image, id, description }] of found.entries()) {
				const target = document.createElement("span");
				target.className = "image";
				const isLink = !!image.closest("a");
				image.replaceWith(target);
				pictures.push(mountPicture(target, "small", description, { file: () => fileOf(id), onenlarge: () => (isLink ? undefined : () => onenlarge(index)) }));
			}
		});
		return () => {
			stop();
			for (const picture of pictures) picture.destroy();
		};
	}
</script>

{#key text}
	<div class="text raw" translate="no" {@attach fill}>{text}</div>
{/key}
