/** Finds the scheme as a browser does. The server refuses text with a link to any other address. */
export const isAllowedAddress = (address: string) => /^(https?|mailto):/i.test(address.replace(/^[\0- ]+/, "").replace(/[\t\n\r]/g, ""));

/** Completes what a person types as an address. The result may still be one that is not allowed. */
export function completeAddress(typed: string): string {
	const address = typed.trim();
	if (/^[a-z][a-z\d+.-]*:(?!\d)/i.test(address)) return address;
	return /^[^\s/@]+@[^\s/@]+$/.test(address) ? `mailto:${address}` : `https://${address}`;
}

const attachment = String.raw`attachments/([0-9a-f]{32})\.[0-9a-z]+`;
const onlyAttachment = new RegExp(`^${attachment}$`);
const image = new RegExp(String.raw`!\[((?:\\.|[^\]\\])*)\]\(<?${attachment}[^)]*\)`, "g");

export const imageAddress = ({ id, type }: { id: string; type: string }) => `attachments/${id}.${type.split("/")[1]!.replace("jpeg", "jpg")}`;

export const attachmentIn = (address: string) => onlyAttachment.exec(address)?.[1];

export type TextImage = { id: string; description: string };

/** This does not read the Markdown exactly, which would take longer. */
export const findImages = (text: string): TextImage[] => [...text.matchAll(image)].map(([, description, id]) => ({ id: id!, description: description! }));

export const describeImages = (text: string) => text.replace(image, "$1");
