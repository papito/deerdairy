<script lang="ts">
	import type { Snippet } from "svelte";
	import Button from "../controls/Button.svelte";
	import Mark from "../controls/Mark.svelte";
	import { dateAndTime } from "../dates.ts";
	import { m } from "../paraglide/messages.js";
	import { server, type Tag } from "../server.svelte.ts";
	import type { Place, Trail } from "../trail.svelte.ts";
	import Calendar from "./Calendar.svelte";
	import { everything, hasWords, thisMonth } from "./places.ts";

	type Props = {
		trail: Trail;
		today: string;
		month: string;
		/** Sorted by name. Missing until they are loaded. */
		tags?: Map<string, Tag>;
		lastChange?: string;
		onopen: (day: string) => void;
		ontoday: () => void;
		onnew: () => void;
		onchoose?: () => void;
		/** The search field, unless it is elsewhere. */
		search?: Snippet;
	};

	let { trail, today, month = $bindable(), tags, lastChange, onopen, ontoday, onnew, onchoose = () => {}, search }: Props = $props();

	const list = $derived(trail.list);
	const shown = $derived(list.screen === "list" ? { from: list.from, to: list.to } : { from: list.day ?? today, to: list.day ?? today });
	const current = $derived(list.screen === "list" ? list : everything);

	const then = (action: () => void) => () => {
		action();
		onchoose();
	};
	const go = (place: Place) => then(() => trail.go(place))();

	const chooseTag = (id: string) => go({ ...current, tags: current.tags.includes(id) ? current.tags.filter((other) => other !== id) : [id] });
</script>

<div class="row">
	<p class="brand">{m.app_name()}</p>
	<Button look="quiet" icon="lock" label={m.lock()} onclick={() => server.lock()} />
</div>
{#if !server.state.damage}<Button look="primary" icon="plus" onclick={then(onnew)}>{m.entry_new()}</Button>{/if}
{@render search?.()}
<Calendar bind:month {today} {shown} tags={tags ?? new Map()} onopen={(day) => then(() => onopen(day))()} onrange={(from, to) => go({ ...current, from, to })} />
<div class="row places">
	<Button look="quiet" onclick={then(ontoday)}>{m.today()}</Button>
	<Button look="quiet" icon="calendar" aria-pressed={list.screen === "list" && !list.tags.length && !hasWords(list.text)} onclick={() => go({ ...everything, ...thisMonth(today) })}>{m.range()}</Button>
</div>
<section aria-label={m.tags()}>
	<h2>{m.tags()}</h2>
	{#if tags?.size === 0}<p class="soft">{m.tags_empty()}</p>{/if}
	<ul class="plain">
		{#each tags?.values() as tag (tag.id)}
			<li>
				<button type="button" aria-pressed={current.tags.includes(tag.id)} onclick={() => chooseTag(tag.id)}>
					<span class="mark"><Mark {...tag} /></span>
					<span class="name" translate="no">{tag.name}</span>
					<span class="screen-reader-only">{m.entries({ number: tag.entries })}</span>
					<span class="count" translate="no" aria-hidden="true">{tag.entries}</span>
				</button>
			</li>
		{/each}
	</ul>
</section>
<footer>
	<p>{lastChange ? m.open_last_change({ date: dateAndTime(new Date(lastChange)) }) : m.open_last_change_unknown()}</p>
	<div class="places">
		<Button look="quiet" icon="bin" aria-pressed={trail.current.place.screen === "deleted"} onclick={() => go({ screen: "deleted" })}>{m.deleted_title()}</Button>
	</div>
	<div class="row places">
		<Button look="quiet" onclick={() => go({ screen: "settings" })}>{m.settings()}</Button>
		<Button look="quiet" onclick={() => server.quit()}>{m.quit()}</Button>
	</div>
</footer>

<style>
	.row {
		display: flex;
		align-items: center;
		justify-content: space-between;
		gap: calc(var(--unit) * 2);
	}

	.brand {
		font-weight: 700;
	}

	.places {
		flex-wrap: wrap;
		margin-inline: calc(var(--unit) * -1);
	}

	.places > :global(button) {
		padding-inline: calc(var(--unit) * 2);
		font-size: var(--small-size);
	}

	section {
		display: grid;
		gap: calc(var(--unit) * 2);
	}

	h2,
	section > p {
		padding-inline: calc(var(--unit) * 2);
		color: var(--ink-soft);
		font-size: var(--small-size);
	}

	li > button {
		display: grid;
		grid-template-columns: 1.3em minmax(0, 1fr) auto;
		align-items: center;
		gap: calc(var(--unit) * 2);
		width: 100%;
		min-height: calc(var(--unit) * 9);
		padding: calc(var(--unit) * 0.75) calc(var(--unit) * 2);
		border: 1px solid transparent;
		border-radius: var(--corner);
		background: none;
		text-align: start;
		cursor: pointer;
	}

	li > button:hover {
		background: var(--hover);
	}

	li > button[aria-pressed="true"] {
		background: var(--accent-soft);
		font-weight: 650;
	}

	.mark {
		display: grid;
		place-items: center;
	}

	.name {
		overflow-wrap: anywhere;
	}

	.count {
		color: var(--ink-soft);
		font-size: var(--small-size);
		font-variant-numeric: tabular-nums;
		font-weight: 400;
	}

	/* Always in reach, however many tags there are. */
	footer {
		position: sticky;
		bottom: calc(var(--unit) * -4);
		display: grid;
		gap: var(--unit);
		margin-top: auto;
		margin-bottom: calc(var(--unit) * -4);
		padding-block: calc(var(--unit) * 2) calc(var(--unit) * 3);
		background: var(--page);
	}

	@media (height < 500px) {
		footer {
			position: static;
		}
	}

	footer > p {
		padding-inline: calc(var(--unit) * 1);
		color: var(--ink-soft);
		font-size: var(--small-size);
	}
</style>
