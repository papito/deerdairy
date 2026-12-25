<script lang="ts">
	import type { Snippet } from "svelte";
	import Button from "../controls/Button.svelte";
	import { m } from "../paraglide/messages.js";
	import Screen from "./Screen.svelte";

	const { title, children, ondone }: { title: string; children: Snippet; ondone: () => void } = $props();
</script>

<Screen {title}>
	{@render children()}
	<Button look="primary" onclick={ondone}>{m.done()}</Button>
</Screen>
