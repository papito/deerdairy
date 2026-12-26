<script lang="ts">
	import Button from "../controls/Button.svelte";
	import Dialog from "../controls/Dialog.svelte";
	import Field from "../controls/Field.svelte";
	import Icon from "../controls/Icon.svelte";
	import Mark from "../controls/Mark.svelte";
	import Message from "../controls/Message.svelte";
	import { errorText, ServerError } from "../errors.ts";
	import { m } from "../paraglide/messages.js";
	import { server, type Tag } from "../server.svelte.ts";
	import { colors, emojis } from "../tags.ts";

	type Props = {
		tag: Tag;
		onclose: () => void;
		onmerge: (into: string) => void;
		ondelete: () => void;
	};

	const { tag, onclose, onmerge, ondelete }: Props = $props();

	const id = $props.id();
	// svelte-ignore state_referenced_locally
	const before = tag;
	let name = $state(before.name);
	let color = $state(before.color ?? "");
	let emoji = $state(before.emoji ?? "");
	/** Whether to delete or merge the tag, with numbers that the server has just sent. */
	let question = $state.raw<{ now: Tag; into?: Tag }>();
	let failure = $state.raw<ServerError>();
	let isBusy = $state(false);

	const systemKeys = /Mac/.test(navigator.platform) ? "Control + Command + Space" : /Win/.test(navigator.platform) ? "Windows + ." : "";
	const failureOf = (codes: string[]) => (failure && codes.includes(failure.code) ? errorText(failure) : "");
	const nameFailure = $derived(failureOf(["tag_name_unusable", "tag_name_too_long"]));
	const emojiFailure = $derived(failureOf(["not_an_emoji"]));

	async function run(action: () => Promise<void>) {
		if (isBusy) return;
		isBusy = true;
		failure = undefined;
		try {
			await action();
		} catch (error) {
			failure = error as ServerError;
		}
		isBusy = false;
	}

	async function ask(into?: string) {
		const [now, other] = (await server.tags()).tags.filter(({ id }) => id === tag.id || id === into).sort(({ id }) => (id === tag.id ? -1 : 1));
		if (now?.id !== tag.id || (into && !other)) throw new ServerError("gone");
		question = { now, into: other };
	}

	const save = (close: () => void) =>
		run(async () => {
			try {
				await server.changeTag(tag.id, { name, color, emoji });
				close();
			} catch (error) {
				if (!(error instanceof ServerError) || error.code !== "tag_name_taken") throw error;
				await ask(error.details.tag);
			}
		});

	const answer = (close: () => void) =>
		run(async () => {
			const { into } = question!;
			if (into) await server.mergeTag(tag.id, into.id);
			else await server.deleteTag(tag.id);
			close();
			if (into) onmerge(into.id);
			else ondelete();
		});

	/** The system's emoji picker adds to what is there, but a tag has only one emoji. */
	function keepLast(typed: string) {
		const characters = [...new Intl.Segmenter().segment(typed.trim())];
		emoji = characters.at(-1)?.segment ?? "";
	}
</script>

{#snippet problems()}
	{#if failure && !nameFailure && !emojiFailure}<Message kind="warning">{errorText(failure)}</Message>{/if}
	<p class="soft working" role="status">{isBusy ? m.working() : ""}</p>
{/snippet}

{#if question}
	{const { now, into } = $derived(question)}
	<Dialog title={into ? m.tag_merge_title({ name: into.name }) : m.tag_delete_title({ name: now.name })} {onclose} {isBusy}>
		{#if into}
			<p>{m.tag_merge_taken()}</p>
			{#if now.entries}<p>{m.tag_merge_text({ number: now.entries, old: now.name, name: into.name })}</p>{/if}
			<p>{m.tag_merge_after({ old: now.name, name: into.name })}</p>
		{:else}
			{#if now.entries}<p>{m.tag_delete_text({ number: now.entries })}</p>{/if}
			{#if now.withNothingElse}<p>{m.tag_delete_nothing_else({ number: now.withNothingElse })}</p>{/if}
			<p>{m.tag_delete_after()}</p>
		{/if}
		{@render problems()}
		{#snippet actions(close)}
			<Button aria-disabled={isBusy} onclick={() => !isBusy && ((question = undefined), (failure = undefined))}>{m.cancel()}</Button>
			<Button look={into ? "primary" : "danger"} aria-disabled={isBusy} onclick={() => answer(close)}>{into ? m.tag_merge() : m.tag_delete()}</Button>
		{/snippet}
	</Dialog>
{:else}
	<Dialog title={m.tag_edit()} {onclose} {isBusy}>
		{#snippet children(close)}
			{#if tag.entries}<p class="soft">{m.tag_edit_text({ number: tag.entries })}</p>{/if}
			<form {id} onsubmit={(event) => (event.preventDefault(), save(close))}>
				<Field label={m.tag_name()} error={nameFailure} bind:value={name} />
				<fieldset>
					<legend>{m.tag_color()}</legend>
					{#each Object.entries({ "": m.color_none, ...colors }) as [value, text] (value)}
						<label>
							<input type="radio" name={`${id}-color`} {value} bind:group={color} />
							<Mark color={value} />
							{text()}
							<span class="check"><Icon name="check" /></span>
						</label>
					{/each}
				</fieldset>
				<Field
					label={m.tag_emoji()}
					hint={systemKeys ? `${m.tag_emoji_hint()} ${m.tag_emoji_keys({ keys: systemKeys })}` : m.tag_emoji_hint()}
					error={emojiFailure}
					bind:value={() => emoji, keepLast}
				/>
				<div class="emojis" role="group" aria-label={m.tag_emoji()} translate="no">
					{#each emojis as choice (choice)}
						<button type="button" aria-pressed={choice === emoji} onclick={() => (emoji = choice === emoji ? "" : choice)}>{choice}</button>
					{/each}
				</div>
			</form>
			{@render problems()}
		{/snippet}
		{#snippet actions(close)}
			<span class="first"><Button look="danger" aria-disabled={isBusy} onclick={() => run(() => ask())}>{m.tag_delete()}</Button></span>
			<Button onclick={close}>{m.cancel()}</Button>
			<Button look="primary" type="submit" form={id} aria-disabled={isBusy}>{m.save()}</Button>
		{/snippet}
	</Dialog>
{/if}

<style>
	form {
		display: grid;
		grid-template-columns: minmax(0, 1fr);
		gap: calc(var(--unit) * 4);
	}

	fieldset {
		display: grid;
		grid-template-columns: repeat(auto-fill, minmax(7.5em, 1fr));
		gap: calc(var(--unit) * 1);
		min-width: 0;
		margin: 0;
		padding: 0;
		border: 0;
	}

	legend {
		grid-column: 1 / -1; /* for Safari */
		margin-bottom: var(--unit);
		padding: 0;
		font-weight: 600;
	}

	label {
		position: relative;
		display: flex;
		align-items: center;
		gap: 0.5em;
		min-height: calc(var(--unit) * 9);
		padding-inline: calc(var(--unit) * 2);
		border: 1px solid transparent;
		border-radius: var(--corner);
	}

	label:hover {
		background: var(--hover);
	}

	label:has(:checked) {
		border-color: var(--accent);
		background: var(--accent-soft);
	}

	/* The whole label is the control. */
	input[type="radio"] {
		position: absolute;
		inset: 0;
		width: 100%;
		height: 100%;
		margin: 0;
		border-radius: var(--corner);
		appearance: none;
		cursor: pointer;
	}

	.check {
		display: none;
		margin-inline-start: auto;
	}

	:checked ~ .check {
		display: flex;
	}

	.emojis {
		display: grid;
		grid-template-columns: repeat(auto-fill, minmax(33px, 1fr));
	}

	.emojis button {
		height: 33px;
		padding: 0;
		border: 1px solid transparent;
		border-radius: calc(var(--corner) / 2);
		background: none;
		font-size: 18px;
		line-height: 1;
		cursor: pointer;
	}

	.emojis button:hover {
		background: var(--hover);
	}

	.emojis [aria-pressed="true"] {
		border-color: var(--accent);
		background: var(--accent-soft);
	}

	.first {
		margin-inline-end: auto;
	}

	.working:empty {
		display: none;
	}
</style>
