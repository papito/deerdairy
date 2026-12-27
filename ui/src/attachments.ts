import { m } from "./paraglide/messages.js";
import type { Attachment } from "./server.svelte.ts";

export function countFiles(attachments: Attachment[] = []): string {
	const number = attachments.length;
	return number === 0 ? "" : attachments.every(({ image }) => image) ? m.photos({ number }) : m.files({ number });
}

const kinds: [name: () => string, typeOrExtension: RegExp][] = [
	[m.file_pdf, /^application[/]pdf$|^[.]pdf$/],
	[m.file_document, /word|opendocument[.]text|[/]rtf$|^[.](docx?|odt|rtf)$/],
	[m.file_spreadsheet, /spreadsheet|excel|^text[/]csv$|^[.](xlsx?|ods|csv)$/],
	[m.file_presentation, /presentation|powerpoint|^[.](pptx?|odp)$/],
	[m.file_archive, /^(application[/](x-|vnd[.])?|[.])(zip|gzip|gz|tar|rar|7z)/],
	[m.file_video, /^video[/]|^[.](mp4|mov|mkv|avi|webm)$/],
	[m.file_audio, /^audio[/]|^[.](mp3|m4a|wav|flac|ogg)$/],
	[m.image, /^image[/]/],
	[m.file_web_page, /^text[/]html$|^[.]html?$/],
	[m.file_text, /^text[/]plain$|^[.](txt|md)$/],
];

export function kindOf({ name, type }: Attachment): string {
	const extension = /[.]([a-z\d]{1,10})$/i.exec(name)?.[1] ?? "";
	const find = (text: string) => kinds.find(([, pattern]) => pattern.test(text))?.[0]();
	return find(type) ?? find(`.${extension.toLowerCase()}`) ?? (extension ? m.file_other({ extension: extension.toUpperCase() }) : m.file_unknown());
}

/** Invisible characters that change the direction of text can make a program look like a photo. */
export const shownName = (name: string) => name.replace(/[\p{Cc}\p{Bidi_Control}]/gu, "_");

const units = ["byte", "kilobyte", "megabyte"] as const;

/** As in the size limit, a megabyte has 1024 kilobytes. */
export function fileSize(bytes: number): string {
	const step = Math.min(Math.floor(Math.log2(bytes || 1) / 10), units.length - 1);
	return new Intl.NumberFormat(navigator.language, {
		style: "unit",
		unit: units[step],
		unitDisplay: step ? "short" : "long",
		maximumFractionDigits: 1,
	}).format(bytes / 1024 ** step).replace(/\s/g, "\u00a0");
}
