/** A random identifier in the form that the server expects. */
export const newId = () => crypto.randomUUID().replaceAll("-", "");
