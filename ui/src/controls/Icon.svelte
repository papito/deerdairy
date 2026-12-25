<script lang="ts">
	const shapes = {
		down: "m4.5 6.5 3.5 3.5 3.5-3.5",
		info: "M8 7.5v3.5M8 5v.01M14 8A6 6 0 1 1 2 8a6 6 0 0 1 12 0Z",
		lock: "M5.5 7V5a2.5 2.5 0 0 1 5 0v2M5 7h6a1.5 1.5 0 0 1 1.5 1.5V12a1.5 1.5 0 0 1-1.5 1.5H5A1.5 1.5 0 0 1 3.5 12V8.5A1.5 1.5 0 0 1 5 7Z",
		warning: "M8 6.5v3M8 11.5v.01M7.1 2.9 1.9 12a1 1 0 0 0 .9 1.5h10.4a1 1 0 0 0 .9-1.5L8.9 2.9a1 1 0 0 0-1.8 0Z",
	};

	const { name }: { name: keyof typeof shapes } = $props();
</script>

<svg viewBox="0 0 16 16" aria-hidden="true"><path d={shapes[name]} /></svg>

<style>
	svg {
		flex: none;
		width: 1.15em;
		height: 1.15em;
		fill: none;
		stroke: currentColor;
		stroke-width: 1.5;
		stroke-linecap: round;
		stroke-linejoin: round;
	}
</style>
