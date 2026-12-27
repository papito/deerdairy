import { m } from "./paraglide/messages.js";

type Details = { seconds?: number; unusable?: string; group?: number; characters?: number; tag?: string; address?: string; needsApp?: string };

/** A failed request, with the server's error code, or a mistake that the page found itself. */
export class ServerError extends Error {
	readonly code: string;
	readonly details: Details;
	/** The name of the field that the error is about, or "" if it is not about one. */
	readonly field: string;

	constructor(code: string, details: Details = {}, field = fields[code] ?? "") {
		super(code);
		this.code = code;
		this.details = details;
		this.field = field;
	}
}

const unsureCodes = ["internal", "interrupted", "key_unsure", "passphrase_unsure", "repeated"];

/**
 * Tells whether a failed request may still have changed something. If it cannot have, the server refused it, or it was never
 * sent. An error that is not a ServerError comes from an answer that the page could not read.
 */
export const isUnsure = (error: unknown) => !(error instanceof ServerError) || unsureCodes.includes(error.code);

const fields: Record<string, string> = {
	backup_folder_missing: "folder",
	backup_folder_not_readable: "folder",
	backup_folder_not_writable: "folder",
	export_folder_missing: "folder",
	export_folder_not_writable: "folder",
	folder_not_absolute: "folder",
	no_backups: "folder",
	passphrase_common: "new",
	passphrase_mismatch: "repeated",
	passphrase_repeats: "new",
	passphrase_sequence: "new",
	passphrase_too_short: "new",
	recovery_key_typo: "secret",
	too_early: "secret",
	wrong_passphrase: "secret",
	wrong_recovery_key: "secret",
};

const texts: Record<string, (details: Details) => string> = {
	attachment_damaged: m.error_attachment_damaged,
	attachment_too_large: m.error_attachment_too_large,
	backup_attachments_gone: m.error_backup_attachments_gone,
	backup_attachments_unreadable: m.error_backup_attachments_unreadable,
	backup_copy_unusable: m.error_backup_copy_unusable,
	backup_folder_missing: m.error_backup_folder_missing,
	backup_folder_not_readable: m.error_backup_folder_not_readable,
	backup_folder_not_writable: m.error_backup_folder_not_writable,
	backup_missing: m.error_backup_missing,
	backup_not_readable: m.error_backup_not_readable,
	backup_unusable: m.error_backup_unusable,
	changed_elsewhere: m.error_changed_elsewhere,
	damaged: m.error_damaged,
	disk_full: m.error_disk_full,
	export_folder_missing: m.error_export_folder_missing,
	export_folder_not_writable: m.error_export_folder_not_writable,
	export_no_entries: m.error_export_no_entries,
	file_unreadable: m.error_file_unreadable,
	files_not_added: m.error_files_not_added,
	folder_not_absolute: m.error_folder_not_absolute,
	gone: m.error_gone,
	image_not_allowed: ({ address = "" }) => m.error_image_not_allowed({ address: shorten(address) }),
	in_use: m.error_in_use,
	is_folder: m.error_is_folder,
	journal_exists: m.error_journal_exists,
	journal_open: m.error_journal_open,
	key_slots_damaged: m.error_key_slots_damaged,
	key_unsure: m.notice_key_unsure,
	link_not_allowed: ({ address = "" }) => m.error_link_not_allowed({ address: shorten(address) }),
	locked: m.error_locked,
	newer: ({ needsApp = "" }) => m.error_newer({ version: needsApp }),
	no_backups: m.error_no_backups,
	no_permission: m.error_no_permission,
	not_an_emoji: m.error_not_an_emoji,
	not_found: m.error_not_found,
	not_searchable: m.error_not_searchable,
	older_copies_left: m.error_older_copies_left,
	passphrase_common: m.error_passphrase_common,
	passphrase_mismatch: m.error_passphrase_mismatch,
	passphrase_repeats: m.error_passphrase_repeats,
	passphrase_sequence: m.error_passphrase_sequence,
	passphrase_too_short: m.error_passphrase_too_short,
	passphrase_unsure: m.notice_passphrase_unsure,
	quitting: m.error_quitting,
	recovery_key_typo: typoText,
	settings_unreadable: m.settings_unreadable,
	tag_name_taken: m.error_tag_name_taken,
	tag_name_too_long: m.error_tag_name_too_long,
	tag_name_unusable: m.error_tag_name_unusable,
	too_early: m.error_too_early,
	too_large: m.error_too_large,
	unreadable: m.error_unreadable,
	wrong_group: ({ group = 0 }) => m.key_type_wrong({ number: group }),
	wrong_passphrase: m.error_wrong_passphrase,
	wrong_recovery_key: m.error_wrong_recovery_key,
};

const shorten = (address: string) => (address.length > 100 ? `${address.slice(0, 100)}…` : address);

function typoText({ unusable, group, characters }: Details) {
	if (unusable) return m.key_typo_unusable({ characters: [...unusable].join(" ") });
	if (group && characters) return m.key_typo_group({ group, characters });
	return characters ? m.key_typo_length({ characters }) : m.key_typo_other();
}

export function errorText(error: unknown): string {
	const { code, details } = error instanceof ServerError ? error : new ServerError("");
	return (texts[code] ?? m.error_unknown)(details);
}
