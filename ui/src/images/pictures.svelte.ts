import { type ComponentProps, mount, unmount } from "svelte";
import Picture from "./Picture.svelte";

type Props = ComponentProps<typeof Picture>;

/** The getters are called again when what they read has changed. */
export function mountPicture(target: HTMLElement, kind: Props["kind"], alt: string, getters: { file: () => Props["file"]; onenlarge: () => Props["onenlarge"] }) {
	let description = $state(alt);
	const picture = mount(Picture, {
		target,
		props: {
			kind,
			get file() { return getters.file(); },
			get description() { return description; },
			get onenlarge() { return getters.onenlarge(); },
		},
	});
	return {
		describe: (now: string) => void (description = now),
		destroy: () => void unmount(picture),
	};
}
