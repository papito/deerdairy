/** Finds the scheme as a browser does. The server refuses text with a link to any other address. */
export const isAllowedAddress = (address: string) => /^(https?|mailto):/i.test(address.replace(/^[\0- ]+/, "").replace(/[\t\n\r]/g, ""));

/** Completes what a person types as an address. The result may still be one that is not allowed. */
export function completeAddress(typed: string): string {
	const address = typed.trim();
	if (/^[a-z][a-z\d+.-]*:(?!\d)/i.test(address)) return address;
	return /^[^\s/@]+@[^\s/@]+$/.test(address) ? `mailto:${address}` : `https://${address}`;
}
