<script lang="ts">
	const shapes = {
		back: "M9.5 3.5 5 8l4.5 4.5",
		bin: "M3 4.5h10M6.5 4.5V3h3v1.5M4.5 4.5l.5 8.5h6l.5-8.5M6.8 7v3.5M9.2 7v3.5",
		bold: "M5 3h3.8a2.4 2.4 0 0 1 0 4.9H5ZM5 7.9h4.4a2.5 2.5 0 0 1 0 5.1H5Z",
		bulletList: "M6 4h8M6 8h8M6 12h8M2.5 4v.01M2.5 8v.01M2.5 12v.01",
		calendar: "M3.5 3.5h9a1 1 0 0 1 1 1v8a1 1 0 0 1-1 1h-9a1 1 0 0 1-1-1v-8a1 1 0 0 1 1-1ZM2.5 6.5h11M5.5 2v2.5M10.5 2v2.5",
		check: "m3.5 8.5 3 3 6-7",
		clip: "M13.2 7.3 8 12.5a3.1 3.1 0 0 1-4.4-4.4L9 2.7a2.1 2.1 0 0 1 3 3L6.7 11a1 1 0 0 1-1.5-1.5l4.7-4.7",
		close: "m4.5 4.5 7 7M11.5 4.5l-7 7",
		code: "M5.5 4.5 2 8l3.5 3.5M10.5 4.5 14 8l-3.5 3.5",
		codeBlock: "M3.5 2.5h9a1 1 0 0 1 1 1v9a1 1 0 0 1-1 1h-9a1 1 0 0 1-1-1v-9a1 1 0 0 1 1-1ZM6.5 6 4.8 8l1.7 2M9.5 6l1.7 2-1.7 2",
		divider: "M2 8h12",
		down: "m4.5 6.5 3.5 3.5 3.5-3.5",
		heading1: "M2 4v8M7.5 4v8M2 8h5.5M11 7.5l1.7-1.2V12",
		heading2: "M2 4v8M7.5 4v8M2 8h5.5M10.8 7.8a1.5 1.5 0 1 1 2.7 1L10.7 12h3",
		heading3: "M2 4v8M7.5 4v8M2 8h5.5M10.8 6.5h2.7l-1.6 2a1.8 1.8 0 1 1-1.3 3",
		info: "M8 7.5v3.5M8 5v.01M14 8A6 6 0 1 1 2 8a6 6 0 0 1 12 0Z",
		italic: "M7 3h5M4 13h5M9.7 3 6.3 13",
		link: "M6.8 9.2a2.5 2.5 0 0 0 3.5 0L12.5 7A2.5 2.5 0 0 0 9 3.5l-.9.9M9.2 6.8a2.5 2.5 0 0 0-3.5 0L3.5 9A2.5 2.5 0 0 0 7 12.5l.9-.9",
		lock: "M5.5 7V5a2.5 2.5 0 0 1 5 0v2M5 7h6a1.5 1.5 0 0 1 1.5 1.5V12a1.5 1.5 0 0 1-1.5 1.5H5A1.5 1.5 0 0 1 3.5 12V8.5A1.5 1.5 0 0 1 5 7Z",
		menu: "M2.5 4h11M2.5 8h11M2.5 12h11",
		next: "M6.5 3.5 11 8l-4.5 4.5",
		orderedList: "M6.5 4H14M6.5 8H14M6.5 12H14M2 3.2l1-.7v3.2M2 10.2a.9.9 0 1 1 1.6.6L2 13h2",
		pencil: "m3 13 .7-3L10.5 3.2a1.4 1.4 0 0 1 2 0l.3.3a1.4 1.4 0 0 1 0 2L6 12.3ZM9.3 4.4l2.3 2.3",
		plus: "M8 3v10M3 8h10",
		quote: "M3 3v10M6.5 4.5H14M6.5 8H14M6.5 11.5H11",
		save: "M8 2.5v7M5 6.7l3 3 3-3M3 10.5v2a1 1 0 0 0 1 1h8a1 1 0 0 0 1-1v-2",
		search: "M11.5 7a4.5 4.5 0 1 1-9 0 4.5 4.5 0 0 1 9 0ZM10.5 10.5l3 3",
		strikethrough: "M2.5 8h11M11 4.8C10.6 3.7 9.5 3 8 3 6.2 3 5 4 5 5.3c0 .8.4 1.4 1 1.8M5 10.9c.3 1.3 1.5 2.1 3.1 2.1 1.8 0 3-.9 3-2.3 0-.4-.1-.8-.3-1.1",
		taskList: "M2 3.5h3.5V7H2ZM2 11l1.3 1.3 2.5-2.7M8.5 5.2H14M8.5 11H14",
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
