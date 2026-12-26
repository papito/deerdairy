<script lang="ts">
	import Button from "../controls/Button.svelte";
	import Dialog from "../controls/Dialog.svelte";
	import { tools } from "../editor/tools.ts";
	import { calendarKeys, editorKeys, pageShortcuts, showKeys } from "../keys.ts";
	import { m } from "../paraglide/messages.js";
	import { server } from "../server.svelte.ts";

	const { onclose }: { onclose: () => void } = $props();

	const groups = [
		{ title: m.shortcuts_page(), shortcuts: pageShortcuts, isOff: !server.settings?.shortcuts },
		{ title: m.calendar(), shortcuts: calendarKeys },
		{ title: m.editor_label(), shortcuts: [...tools.flat().filter(({ keys }) => keys), ...editorKeys] },
	];
</script>

<Dialog title={m.shortcuts_title()} isWide {onclose}>
	{#each groups as { title, shortcuts, isOff } (title)}
		<section>
			<h3>{title}</h3>
			{#if isOff}<p class="soft">{m.shortcuts_off()}</p>{/if}
			<dl>
				{#each shortcuts as { keys, label } (keys)}
					<div>
						<dt>{label()}</dt>
						<dd translate="no"><kbd>{showKeys(keys)}</kbd></dd>
					</div>
				{/each}
			</dl>
		</section>
	{/each}
	{#snippet actions(close)}
		<Button onclick={close}>{m.close()}</Button>
	{/snippet}
</Dialog>

<style>
	h3 {
		margin: 0;
		font-size: var(--text-size);
	}

	dl {
		display: grid;
		grid-template-columns: repeat(auto-fit, minmax(min(18em, 100%), 1fr));
		gap: 0 calc(var(--unit) * 8);
		margin: var(--unit) 0 0;
	}

	dl > div {
		display: flex;
		align-items: baseline;
		justify-content: space-between;
		gap: calc(var(--unit) * 4);
		padding-block: var(--unit);
	}

	dd {
		flex: none;
		margin: 0;
	}

	kbd {
		padding: 0.1em 0.5em;
		border-radius: calc(var(--corner) / 2);
		background: var(--hover);
		font: inherit;
	}
</style>
