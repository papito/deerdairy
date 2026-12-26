<script lang="ts">
	import { render } from "./reader.ts";
	import "./text.css";

	const { text }: { text: string } = $props();

	function show(element: HTMLElement) {
		void render(text).then((content) => element.replaceChildren(content));
	}
</script>

<div class="text" translate="no" {@attach show}></div>
