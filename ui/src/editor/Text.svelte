<script lang="ts">
	import { show } from "./reader.ts";
	import "./text.css";

	const { text }: { text: string } = $props();
</script>

{#key text}
	<div class="text raw" translate="no" {@attach (element) => show(element, text)}>{text}</div>
{/key}
