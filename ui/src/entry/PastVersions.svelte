<script lang="ts">
	import EntryTags from "../browse/EntryTags.svelte";
	import RestoredTag from "../browse/RestoredTag.svelte";
	import { timeLeft } from "../clock.svelte.ts";
	import Button from "../controls/Button.svelte";
	import Confirm from "../controls/Confirm.svelte";
	import Message from "../controls/Message.svelte";
	import { dateAndTime } from "../dates.ts";
	import Text from "../editor/Text.svelte";
	import { errorText, ServerError } from "../errors.ts";
	import { m } from "../paraglide/messages.js";
	import { type DeletedTag, type PastVersion, server, type Tag, type TagToRestore } from "../server.svelte.ts";
	import type { Writing } from "../writing.svelte.ts";

	type Props = {
		writing: Writing;
		canChange: boolean;
		/** Also the deleted ones. */
		tags: Map<string, Tag | DeletedTag>;
		/** The entry has to be loaded again. */
		onrestored: () => void;
		/** Nothing is left here that could have the focus. */
		oncleared: () => void;
	};

	const { writing, canChange, tags, onrestored, oncleared }: Props = $props();

	let versions = $state.raw<PastVersion[]>([]);
	let viewed = $state.raw<PastVersion & { text: string; restores?: TagToRestore }>();
	let isClearing = $state(false);
	let failure = $state("");

	$effect(() => {
		if (server.covered) return;
		void server.changes;
		let isOld = false;
		server.pastVersions(writing.id).then((found) => {
			if (!isOld) versions = found;
		}, () => {}); // the entry itself says what is wrong
		return () => (isOld = true);
	});

	const writtenAt = ({ edited }: PastVersion) => dateAndTime(new Date(edited));
	const tagsOf = ({ tags, neededTag }: PastVersion) => (neededTag ? [neededTag] : tags);

	async function view({ id, neededTag }: PastVersion) {
		failure = "";
		try {
			const [version, restores] = await Promise.all([server.readPastVersion(id), neededTag ? server.findDeletedTag(neededTag) : undefined]);
			viewed = { ...version, restores };
		} catch (error) {
			failure = errorText(error);
		}
	}

	async function finishWriting() {
		if (!(await writing.finish())) throw writing.failure ?? new ServerError("interrupted");
	}

	async function restore() {
		const seen = writing.outOfDate;
		await finishWriting();
		if (writing.outOfDate !== seen) return; // the writer must see first where the text is now
		if (writing.status === "empty") await server.restoreEntry(writing.id); // the writer has emptied it, so it is in Recently deleted
		await server.restorePastVersion(viewed!.id);
		writing.markSeen();
		writing.stop(); // what it has is not the current text anymore
		onrestored();
	}

	async function clear() {
		await finishWriting();
		await server.clearPastVersions(writing.id);
		versions = [];
	}

	function closeQuestion() {
		isClearing = false;
		if (versions.length === 0) oncleared();
	}
</script>

{#if versions.length > 0}
	<details>
		<summary>{m.versions({ number: versions.length })}</summary>
		<ul class="plain">
			{#each versions as version (version.id)}
				<li>
					<div>
						<p translate="no">{writtenAt(version)}</p>
						{#if version.fromOutdatedTab}<p class="soft">{m.version_from_tab()}</p>{/if}
						<p class="soft">{timeLeft(version.until)}</p>
					</div>
					<Button aria-label={m.action_on({ action: m.version_view(), name: writtenAt(version) })} onclick={() => view(version)}>{m.version_view()}</Button>
				</li>
			{/each}
		</ul>
		{#if failure}<Message kind="warning">{failure}</Message>{/if}
		{#if canChange}<Button look="danger" onclick={() => (isClearing = true)}>{m.versions_clear()}</Button>{/if}
	</details>
{/if}

{#if viewed}
	{const { text, fromOutdatedTab, restores } = $derived(viewed)}
	<Confirm
		title={m.version_title({ date: writtenAt(viewed) })}
		action={canChange ? m.version_restore() : undefined}
		isWide
		onconfirm={restore}
		onclose={() => (viewed = undefined)}
	>
		{#if fromOutdatedTab}<p class="soft">{m.version_from_tab()}</p>{/if}
		{#if canChange}<p class="soft">{m.version_restore_text()}</p>{/if}
		{#if canChange && restores}
			<Message>
				<p>{m.restore_needs_tag({ name: restores.tag.name })}</p>
				<RestoredTag {...restores} />
			</Message>
		{/if}
		<EntryTags ids={tagsOf(viewed)} {tags} />
		{#if text.trim()}<Text {text} />{/if}
	</Confirm>
{/if}

{#if isClearing}
	<Confirm title={m.versions_clear_title()} action={m.delete_for_good()} look="danger" onconfirm={clear} onclose={closeQuestion}>
		<p>{m.versions_clear_text()}</p>
	</Confirm>
{/if}

<style>
	details {
		padding-top: calc(var(--unit) * 3);
		border-top: 1px solid var(--line);
	}

	summary {
		width: fit-content;
		min-height: 24px;
		color: var(--ink-soft);
		cursor: pointer;
	}

	ul {
		margin-block: calc(var(--unit) * 2) calc(var(--unit) * 4);
	}

	li {
		display: flex;
		flex-wrap: wrap;
		align-items: center;
		justify-content: space-between;
		gap: calc(var(--unit) * 1) calc(var(--unit) * 4);
		padding-block: calc(var(--unit) * 2);
	}

	.soft {
		font-size: var(--small-size);
	}
</style>
