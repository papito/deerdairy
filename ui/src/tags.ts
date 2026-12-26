import { m } from "./paraglide/messages.js";
import type { Look } from "./server.svelte.ts";

const { compare } = new Intl.Collator(navigator.language);

export const byName = (a: Look, b: Look) => compare(a.name, b.name);

/** The 12 colors of the server, with their names. */
export const colors = {
	red: m.color_red,
	orange: m.color_orange,
	yellow: m.color_yellow,
	lime: m.color_lime,
	green: m.color_green,
	teal: m.color_teal,
	sky: m.color_sky,
	blue: m.color_blue,
	indigo: m.color_indigo,
	purple: m.color_purple,
	pink: m.color_pink,
	brown: m.color_brown,
};

/** A choice for those who do not know how to type an emoji. Any other can be typed. */
export const emojis = [
	..."🙂😊😍😴😢😠🤒❤🎉⭐☀🌧❄🌙🌱🌻🌲🍂🌊⛰🏠💼💡📚✍🎓🎨🎵🎬🎮📷🍳☕🍷🏃🚲🏊🧘💪💊✈🚗🐶🐱🦌👶👥💰🛒🔧",
].map((emoji) => (/\p{Emoji_Presentation}/u.test(emoji) ? emoji : `${emoji}\u{fe0f}`));
