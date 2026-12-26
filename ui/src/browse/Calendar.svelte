<script lang="ts">
	import { tick, untrack } from "svelte";
	import Button from "../controls/Button.svelte";
	import Mark from "../controls/Mark.svelte";
	import {
		addDays, addMonths, dayInWeek, dayOfMonth, earliestMonth, firstDay, fullDay, lastDay, latestMonth, monthAndYear, monthOf, range, toCalendar, weekday,
		weekdayLetter, weeksOf, weekStartFrom,
	} from "../dates.ts";
	import { m } from "../paraglide/messages.js";
	import { type DaySummary, server, type Tag } from "../server.svelte.ts";
	import DayTip from "./DayTip.svelte";

	type Days = { from: string; to: string };
	type Props = {
		/** The month on the calendar, such as "2026-12". */
		month: string;
		today: string;
		/** The day or the range that the right side shows. */
		shown: Partial<Days>;
		tags: Map<string, Tag>;
		onopen: (day: string) => void;
		onrange: (from: string, to: string) => void;
	};

	let { month = $bindable(), today, shown, tags, onopen, onrange }: Props = $props();

	const gap = 2; // pixels, as in the styles
	const [emojiWidth, dotWidth, moreWidth] = [13, 6, 7];

	let summaries = $state.raw(new Map<string, DaySummary>());
	let table = $state<HTMLTableElement>()!;
	let width = $state(0);
	/** The day that the keyboard has reached. */
	let reached = $state<string>();
	/** Where a range starts that is being chosen with the keyboard. */
	let start = $state<string>();
	let tip = $state.raw<{ day: DaySummary; cell: HTMLElement }>();
	let tipTimer: number | undefined;

	const inOrder = (a: string, b: string): Days => (a < b ? { from: a, to: b } : { from: b, to: a });
	const weekStart = $derived(weekStartFrom(server.settings?.firstDayOfWeek));
	const weeks = $derived(weeksOf(month, weekStart));
	const isInMonth = (day: string | undefined): day is string => !!day && monthOf(day) === month;
	const tabStop = $derived([reached, shown.to, shown.from, today].find(isInMonth) ?? firstDay(month));
	const chosen = $derived<Partial<Days>>(start && reached ? inOrder(start, reached) : shown);
	const isChosen = (day: string) => !!(chosen.from || chosen.to) && day >= (chosen.from ?? "") && day <= (chosen.to ?? "9999");

	$effect(() => {
		if (server.covered) return;
		void server.changes;
		const [from, to] = [weeks[0]![0]!, weeks.at(-1)![6]!];
		let isOld = false;
		server.calendar(from, to).then((days) => {
			if (!isOld) summaries = new Map(days.map((day) => [day.date, day]));
		}, () => {}); // the right side explains what is wrong
		return () => (isOld = true);
	});

	$effect(() => {
		void [shown.from, shown.to];
		untrack(() => {
			start = undefined;
			if (!table.contains(document.activeElement)) reached = undefined;
		});
	});

	function turn(to: string) {
		month = toCalendar(to);
		hideTip();
	}

	function choose(day: string, isRange: boolean) {
		const { from, to } = inOrder(start ?? shown.from ?? day, day);
		if (start || isRange) onrange(from, to);
		else onopen(day);
		start = undefined;
		reached = day;
	}

	const moves: Record<string, (day: string) => string> = {
		ArrowLeft: (day) => addDays(day, -1),
		ArrowRight: (day) => addDays(day, 1),
		ArrowUp: (day) => addDays(day, -7),
		ArrowDown: (day) => addDays(day, 7),
		PageUp: (day) => addMonths(day, -1),
		PageDown: (day) => addMonths(day, 1),
		Home: (day) => addDays(day, -dayInWeek(day, weekStart)),
		End: (day) => addDays(day, 6 - dayInWeek(day, weekStart)),
	};

	async function press(event: KeyboardEvent, day: string) {
		if (event.altKey || event.ctrlKey || event.metaKey) return;
		const to = moves[event.key]?.(day);
		if (event.key === "Enter" || event.key === " ") choose(day, event.shiftKey);
		else if (event.key === "Escape" && start) start = undefined;
		else if (!to) return;
		event.preventDefault();
		if (!to || monthOf(to) !== toCalendar(monthOf(to))) return;
		start = event.shiftKey ? (start ?? day) : undefined;
		reached = to;
		month = monthOf(to);
		await tick();
		table.querySelector<HTMLElement>("[tabindex='0']")!.focus();
	}

	function planTip(day: string, cell: HTMLElement, wait: number) {
		clearTimeout(tipTimer);
		tipTimer = window.setTimeout(() => {
			const summary = summaries.get(day);
			tip = summary && summary.tags.length > 0 ? { day: summary, cell } : undefined;
		}, wait);
	}

	function hideTip() {
		clearTimeout(tipTimer);
		tip = undefined;
	}

	function label(day: string, summary?: DaySummary) {
		const names = tagsOf(summary).map(({ name }) => name);
		return [
			m.calendar_day({ date: fullDay(day), number: summary?.entries ?? 0 }),
			day === today && m.calendar_today(),
			names.length > 0 && m.calendar_tags({ names: names.join(", ") }),
		].filter(Boolean).join(" ");
	}

	const tagsOf = (summary?: DaySummary) => summary?.tags.flatMap((id) => tags.get(id) ?? []) ?? [];

	/** The first tags of a day whose marks fit into its cell. If not all of them fit, there is room for a plus too. */
	function fitting(all: Tag[]) {
		const room = width / 7 - 2 * gap;
		let used = -gap;
		let whole = 0;
		for (const [i, { emoji }] of all.entries()) {
			used += gap + (emoji ? emojiWidth : dotWidth);
			if (used + gap + moreWidth <= room) whole = i + 1;
		}
		return used <= room ? all : all.slice(0, whole);
	}
</script>

<svelte:window onkeydown={(event) => {
	if (event.key !== "Escape" || !tip) return;
	hideTip();
	event.preventDefault(); // the drawer stays open
}} />

<section aria-label={m.calendar()}>
	<div class="bar">
		<h2>
			<Button look="quiet" title={m.calendar_whole_month()} onclick={() => onrange(firstDay(month), lastDay(month))}>
				<span translate="no" aria-live="polite">{monthAndYear(firstDay(month))}</span>
			</Button>
		</h2>
		<Button look="quiet" icon="back" label={m.calendar_previous()} aria-disabled={month === earliestMonth} onclick={() => turn(monthOf(addMonths(firstDay(month), -1)))} />
		<Button look="quiet" icon="next" label={m.calendar_next()} aria-disabled={month === latestMonth} onclick={() => turn(monthOf(addMonths(firstDay(month), 1)))} />
	</div>
	<table role="grid" aria-label={m.calendar()} aria-multiselectable="true" bind:this={table} bind:clientWidth={width}>
		<thead>
			<tr>
				{#each weeks[0]! as day (dayInWeek(day, weekStart))}
					<th scope="col" abbr={weekday(day)} translate="no">{weekdayLetter(day)}</th>
				{/each}
			</tr>
		</thead>
		<tbody>
			{#each weeks as week (week[0])}
				<tr>
					{#each week as day (day)}
						{const summary = $derived(summaries.get(day))}
						{const all = $derived(tagsOf(summary))}
						{const marks = $derived(fitting(all))}
						<td
							role="gridcell"
							tabindex={day === tabStop ? 0 : -1}
							aria-label={label(day, summary)}
							aria-selected={isChosen(day)}
							aria-current={day === today ? "date" : undefined}
							class={{
								outside: !isInMonth(day),
								filled: summary,
								band: isChosen(day) && chosen.from !== chosen.to,
								from: day === chosen.from,
								to: day === chosen.to,
							}}
							onclick={(event) => choose(day, event.shiftKey)}
							onkeydown={(event) => press(event, day)}
							onpointerenter={({ currentTarget }) => planTip(day, currentTarget, 200)}
							onpointerleave={() => planTip("", table, 200)}
							onfocus={({ currentTarget }) => currentTarget.matches(":focus-visible") && planTip(day, currentTarget, 0)}
							onblur={hideTip}
						>
							<span class="number" translate="no">{dayOfMonth(day)}</span>
							<span class="marks">
								{#each marks as tag (tag.id)}<Mark {...tag} />{/each}
								{#if marks.length < all.length}<span class="more" translate="no">+</span>{/if}
							</span>
						</td>
					{/each}
				</tr>
			{/each}
		</tbody>
	</table>
	<p class="hint" role="status">{start && chosen.from && chosen.to ? m.calendar_choosing({ range: range(chosen.from, chosen.to) }) : ""}</p>
	{#if tip}
		<DayTip day={tip.day} cell={tip.cell} tags={tagsOf(tip.day)} beside={table} onenter={() => clearTimeout(tipTimer)} onleave={hideTip} />
	{/if}
</section>

<style>
	section {
		display: grid;
		grid-template-columns: minmax(0, 1fr);
		gap: calc(var(--unit) * 1.5);
	}

	.bar {
		display: flex;
		align-items: center;
	}

	h2 {
		flex: 1 1 0;
		margin-inline-start: calc(var(--unit) * -1);
	}

	h2 > :global(button) {
		padding-inline: calc(var(--unit) * 2);
		font-weight: 650;
	}

	table {
		width: 100%;
		border-spacing: 0;
		table-layout: fixed;
		user-select: none;
	}

	th {
		padding: 0 0 calc(var(--unit) * 1);
		color: var(--ink-soft);
		font-size: var(--small-size);
		font-weight: 400;
	}

	td {
		position: relative;
		padding: 2px 0 3px;
		/* Forced colors make this border visible. */
		border-block: 1px solid transparent;
		border-radius: var(--corner);
		cursor: pointer;
	}

	td:hover {
		background: var(--hover);
	}

	td:focus-visible {
		z-index: 1;
		outline-offset: -1px;
	}

	.band {
		border-radius: 0;
		background: var(--accent-soft);
	}

	.band.from {
		border-start-start-radius: var(--corner);
		border-end-start-radius: var(--corner);
	}

	.band.to {
		border-start-end-radius: var(--corner);
		border-end-end-radius: var(--corner);
	}

	.number {
		display: grid;
		place-items: center;
		width: min(1.9em, 100%);
		aspect-ratio: 1;
		margin-inline: auto;
		border: 1.5px solid transparent;
		border-radius: 50%;
		color: var(--ink-soft);
		font-variant-numeric: tabular-nums;
		line-height: 1;
	}

	.filled .number {
		color: var(--ink);
		font-weight: 700;
	}

	.outside .number {
		color: var(--ink-faint);
	}

	[aria-current] .number {
		border-color: var(--accent);
		color: var(--accent);
	}

	[aria-selected="true"]:not(.band) .number {
		background: var(--accent);
		color: var(--accent-ink);
	}

	.marks {
		display: flex;
		align-items: center;
		justify-content: center;
		gap: 2px;
		height: 13px;
		margin-inline: 2px;
		overflow: hidden;
		font-size: 10px;
	}

	.more {
		width: 7px;
		color: var(--ink-soft);
		font-size: 12px;
		font-weight: 700;
		line-height: 1;
		text-align: center;
	}

	.hint {
		color: var(--ink-soft);
		font-size: var(--small-size);
	}

	.hint:empty {
		display: none;
	}
</style>
