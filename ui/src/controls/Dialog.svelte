<script lang="ts">
	import type { Snippet } from "svelte";

	type Props = {
		title: string;
		onclose: () => void; // must stop showing the dialog
		/** Something is running, and the dialog has to show how it ends. */
		isBusy?: boolean;
		children: Snippet<[close: () => void]>;
		actions: Snippet<[close: () => void]>;
	};

	const { title, onclose, isBusy, children, actions }: Props = $props();

	const id = $props.id();
	let dialog: HTMLDialogElement;
	let isShown = true;

	$effect(() => {
		dialog.showModal();
		return () => {
			isShown = false; // its close event comes later, when another dialog can be in its place
			dialog.close();
		};
	});
</script>

<dialog bind:this={dialog} aria-labelledby={id} oncancel={(event) => isBusy && event.preventDefault()} onclose={() => isShown && onclose()}>
	<h2 {id}>{title}</h2>
	{@render children(() => dialog.close())}
	<footer>{@render actions(() => dialog.close())}</footer>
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

	h2 {
		font-size: var(--heading-3-size);
		font-weight: 650;
	}
</style>
