const dateAndTimeFormat = new Intl.DateTimeFormat(navigator.language, { dateStyle: "full", timeStyle: "short" });

/** Follows the language and region of the browser, not the language of the UI. */
export const dateAndTime = (date: Date) => dateAndTimeFormat.format(date);
