<script lang="ts">
	import type { Snippet } from "svelte";

	type Props = {
		title: string;
		onclose: () => void; // must stop showing the dialog
		/** For a text to read. The buttons stay in reach. */
		isWide?: boolean;
		/** For an image, which takes as much of the window as it can. Only screen readers get the title. */
		isImage?: boolean;
		/** Something is running, and the dialog has to show how it ends. */
		isBusy?: boolean;
		children: Snippet<[close: () => void]>;
		actions: Snippet<[close: () => void]>;
	};

	const { title, onclose, isWide, isImage, isBusy, children, actions }: Props = $props();

	const id = $props.id();
	let dialog: HTMLDialogElement | null;
	let isShown = true;

	$effect(() => {
		const shown = dialog!;
		shown.showModal();
		return () => {
			isShown = false; // its close event comes later, when another dialog can be in its place
			shown.close();
		};
	});

	/** When something that was running ends, the dialog can be gone already. */
	const close = () => dialog?.close();
</script>

<dialog class={{ wide: isWide, image: isImage }} bind:this={dialog} aria-labelledby={id} oncancel={(event) => isBusy && event.preventDefault()} onclose={() => isShown && onclose()}>
	<h2 {id} class={{ "screen-reader-only": isImage }}>{title}</h2>
	{@render children(close)}
	<footer>{@render actions(close)}</footer>
</dialog>

<style>
	dialog {
		width: min(26em, 100vw - 2 * var(--page-margin));
		max-width: none;
		max-height: calc(100dvh - 2 * var(--page-margin));
		padding: calc(var(--unit) * 6);
		border: 1px solid transparent;
		border-radius: calc(var(--corner) * 1.5);
		background: var(--paper);
		box-shadow: var(--shadow-raised);
		color: var(--ink);
	}

	dialog[open] {
		display: flex;
		flex-direction: column;
		gap: calc(var(--unit) * 4);
	}

	dialog::backdrop {
		background: var(--scrim);
	}

	footer {
		display: flex;
		flex-wrap: wrap;
		justify-content: flex-end;
		gap: calc(var(--unit) * 2);
	}

	.wide {
		width: min(48em, 100vw - 2 * var(--page-margin));
		scroll-padding-bottom: 5em; /* the buttons cover this */
	}

	.wide footer {
		position: sticky;
		bottom: calc(var(--unit) * -6);
		margin: auto calc(var(--unit) * -6) calc(var(--unit) * -6);
		padding: calc(var(--unit) * 3) calc(var(--unit) * 6) calc(var(--unit) * 6);
		background: var(--paper);
		box-shadow: 0 var(--unit) var(--paper); /* covers a line of text that rounding leaves visible at the edge */
	}

	.image {
		width: fit-content;
		min-width: min(30em, 100vw - var(--unit) * 8);
		max-width: calc(100vw - var(--unit) * 8);
		max-height: calc(100dvh - var(--unit) * 8);
	}

	h2 {
		font-size: var(--dialog-title-size);
		font-weight: 650;
	}
</style>
