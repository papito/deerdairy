<script lang="ts">
	import { m } from "../paraglide/messages.js";
	import Screen from "./Screen.svelte";
</script>

<Screen title={m.no_session_title()}>
	<p>{m.no_session_text()}</p>
</Screen>
