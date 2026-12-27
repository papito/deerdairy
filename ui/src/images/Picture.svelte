<script lang="ts" module>
	const waiting = new WeakMap<Element, () => void>();

	const observer = new IntersectionObserver((seen) => {
		for (const { isIntersecting, target } of seen) if (isIntersecting) waiting.get(target)?.();
	}, { rootMargin: "100% 0px" });
</script>

<script lang="ts">
	import { untrack } from "svelte";
	import { shownName } from "../attachments.ts";
	import { ServerError } from "../errors.ts";
	import { m } from "../paraglide/messages.js";
	import { type Attachment, server } from "../server.svelte.ts";
	import FileCard from "./FileCard.svelte";

	type Props = {
		file: Attachment;
		description?: string;
		/** A tile and a small picture are thumbnails. A tile is cut to the shape of all tiles. */
		kind: "tile" | "small" | "entry" | "large";
		onenlarge?: () => void;
	};

	const { file, description = "", kind, onenlarge }: Props = $props();

	const { files } = server;
	const isThumbnail = $derived(kind === "tile" || kind === "small");
	const shape = $derived(files.shapes.get(file.id));
	const name = $derived(description || shownName(file.name) || m.image());
	let address = $state<string>();
	let attempts = 0;
	let isNear = $state(false);
	let isWaiting = $state(true);
	let isLoaded = $state(false);

	function watch(element: HTMLElement) {
		waiting.set(element, () => (isNear = true));
		observer.observe(element);
		return () => observer.unobserve(element);
	}

	$effect(() => {
		if (server.covered) {
			if (!isLoaded) startAgain(); // browsers do not always report an image whose connection has broken
		} else if (isNear && isWaiting) {
			isWaiting = false;
			untrack(() => void load());
		}
	});

	/** Without the old address, the browser loads the image again even if it gets the same one. */
	function startAgain() {
		address = undefined;
		isWaiting = true;
	}

	async function load(failed?: string) {
		const attempt = ++attempts;
		let found: string | undefined;
		try {
			found = await (isThumbnail ? files.thumbnailOf(file, failed) : files.originalOf(file.id, failed));
		} catch (error) {
			if (error instanceof ServerError && error.code === "interrupted") startAgain();
		}
		if (attempt !== attempts || isWaiting) return;
		if (found) address = found;
		else files.noteUnusable(file.id);
	}

	function show({ currentTarget }: Event) {
		files.noteShape(file.id, currentTarget as HTMLImageElement, isThumbnail);
		isLoaded = true;
	}

	/** Safari does not move the focus to a button that is clicked, so it could not come back there. */
	function enlarge({ currentTarget }: MouseEvent) {
		(currentTarget as HTMLElement).focus();
		onenlarge!();
	}
</script>

{#if files.canShow(file)}
	<!-- svelte-ignore a11y_no_static_element_interactions -->
	<svelte:element
		this={onenlarge ? "button" : "span"}
		type={onenlarge && "button"}
		class={["picture", kind]}
		aria-label={onenlarge && m.image_open({ name })}
		style:--ratio={shape?.ratio}
		style:--natural={shape?.width && `${shape.width}px`}
		{@attach watch}
		onclick={onenlarge && enlarge}
	>
		<img src={address} alt={onenlarge ? description : name} translate="no" decoding="async" draggable={kind === "entry"} class={{ loaded: isLoaded }} onload={show} onerror={() => load(address)} />
	</svelte:element>
{:else}
	<FileCard {file} />
{/if}

<style>
	.picture {
		display: inline-block;
		width: min(var(--widest, 100%), var(--natural, 100vw), var(--tallest) * var(--ratio, 4 / 3));
		min-width: 24px;
		min-height: 24px;
		aspect-ratio: var(--ratio, 4 / 3);
		padding: 0;
		border: 0;
		border-radius: calc(var(--corner) / 2);
		background: none;
		overflow: hidden;
		vertical-align: bottom;
	}

	.picture:not(:has(.loaded)) {
		background: var(--hover);
	}

	button {
		cursor: zoom-in;
	}

	.tile {
		display: block;
		width: 100%;
		aspect-ratio: 4 / 3;
	}

	.small {
		--widest: min(100%, 480px);
		--tallest: min(240px, 70dvh);
	}

	.entry {
		--tallest: 70dvh;
	}

	img {
		display: block;
		width: 100%;
		height: 100%;
		object-fit: contain;
		opacity: 0;
	}

	.loaded {
		opacity: 1;
	}

	.tile img {
		object-fit: cover;
	}
</style>
