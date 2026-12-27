<script lang="ts">
	import { fileSize, shownName } from "../attachments.ts";
	import Button from "../controls/Button.svelte";
	import { errorText } from "../errors.ts";
	import AttachedFiles from "../images/AttachedFiles.svelte";
	import { m } from "../paraglide/messages.js";
	import { server } from "../server.svelte.ts";
	import type { Writing } from "../writing.svelte.ts";

	type Props = {
		writing: Writing;
		editable: boolean;
		onenlarge: (id: string) => void;
	};

	const { writing, editable, onenlarge }: Props = $props();

	const { uploads } = $derived(writing);
	let section = $state<HTMLElement>();
	let input = $state<HTMLInputElement>();

	function add() {
		uploads.add([...input!.files!].map((file) => ({ file })));
		input!.value = ""; // otherwise, choosing the same file again would do nothing
	}

	const hasCards = $derived(server.files.hasCards(writing.attachments));
	const shown = $derived([...writing.below, ...uploads.all.map((upload) => upload.failure ?? upload)]);
	let hadFocus = false;
	$effect.pre(() => {
		void shown;
		hadFocus = !!section?.contains(document.activeElement);
	});
	/** The button that has the focus can go away with its file. */
	$effect(() => {
		void shown;
		if (hadFocus && document.activeElement === document.body) section?.querySelector<HTMLElement>(".add button")?.focus();
	});
</script>

{#if editable || shown.length || hasCards}
	<section aria-label={m.attachments()} bind:this={section}>
		<AttachedFiles files={writing.below} {onenlarge} onremove={editable ? (id) => writing.removeFile(id) : undefined} />
		{#if hasCards}<p class="soft">{m.file_save_note()}</p>{/if}
		{#if uploads.all.length}
			<ul class="plain">
				{#each uploads.all as upload (upload)}
					{const name = $derived(shownName(upload.file.name))}
					<li>
						{#if upload.failure}
							<p role="alert">{m.file_not_added({ name })} {errorText(upload.failure)}</p>
							{#if upload.canRetry}<Button onclick={() => uploads.retry(upload)}>{m.try_again()}</Button>{/if}
							<Button look="quiet" icon="close" label={m.file_remove({ name })} onclick={() => uploads.remove(upload)} />
						{:else}
							<div>
								<bdi translate="no">{name}</bdi>
								<span class="soft" translate="no">{fileSize(upload.file.size)}</span>
								<progress value={upload.progress} aria-label={m.file_adding({ name })}></progress>
							</div>
							<Button look="quiet" icon="close" label={m.file_cancel({ name })} onclick={() => uploads.remove(upload)} />
						{/if}
					</li>
				{/each}
			</ul>
		{/if}
		{#if editable}
			<div class="add">
				<input type="file" multiple hidden autocomplete="off" bind:this={input} onchange={add} />
				<Button icon="clip" onclick={() => input!.click()}>{m.files_add()}</Button>
			</div>
		{/if}
		<p class="screen-reader-only" role="status">{uploads.isBusy ? m.files_adding() : uploads.added ? m.files_added({ number: uploads.added }) : ""}</p>
	</section>
{/if}

<style>
	section {
		position: relative;
		display: grid;
		grid-template-columns: minmax(0, 1fr);
		gap: calc(var(--unit) * 3);
	}

	li,
	li > div {
		display: flex;
		align-items: center;
		gap: var(--unit) calc(var(--unit) * 3);
	}

	li {
		padding-block: var(--unit);
	}

	li > div {
		flex-wrap: wrap;
	}

	li > :first-child {
		flex: 1;
		min-width: 0;
	}

	li > :global(button) {
		flex: none;
	}

	bdi,
	p {
		overflow-wrap: anywhere;
	}

	li > p {
		color: var(--danger);
	}

	.soft {
		font-size: var(--small-size);
	}

	/* Without a style of its own, it is almost white in Firefox, also in the dark theme. */
	progress {
		flex: 0 1 12em;
		appearance: none;
		min-width: 4em;
		height: calc(var(--unit) * 2);
		border: 0;
		border-radius: var(--unit);
		background: var(--line);
		overflow: hidden;
		forced-color-adjust: none;
	}

	progress::-webkit-progress-bar {
		background: var(--line);
	}

	progress::-webkit-progress-value {
		background: var(--accent);
	}

	progress::-moz-progress-bar {
		background: var(--accent);
	}
</style>
