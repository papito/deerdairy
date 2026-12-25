import { m } from "./paraglide/messages.js";

/** A failed request, with the error code from the server. */
export class ServerError extends Error {
	readonly code: string;
	readonly seconds: number;

	constructor(code: string, seconds = 0) {
		super(code);
		this.code = code;
		this.seconds = seconds;
	}
}

const texts: Record<string, (details: { seconds: number }) => string> = {
	disk_full: m.error_disk_full,
	journal_exists: m.error_journal_exists,
	key_slots_damaged: m.error_key_slots_damaged,
	locked: m.error_locked,
	newer: m.error_newer,
	no_permission: m.error_no_permission,
	not_found: m.error_not_found,
	quitting: m.error_quitting,
	too_early: m.error_too_early,
	unreadable: m.error_unreadable,
	wrong_secret: m.error_wrong_secret,
};

export function errorText(error: unknown): string {
	const { code, seconds } = error instanceof ServerError ? error : new ServerError("");
	return (texts[code] ?? m.error_unknown)({ seconds });
}
