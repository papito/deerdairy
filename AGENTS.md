# Deer Dairy

A private, encrypted journal: a Go program that runs a local server and shows the journal in the browser.

## Documentation

| Document | Read it for |
|---|---|
| [GLOSSARY.md](GLOSSARY.md) | The terms to use in names and text, and the ones to avoid |
| [docs/spec.md](docs/spec.md) | The plan for v1, including parts not built yet: features, security, storage, locking, backups, the local server, UI, architecture, tests, releases and build order |
| [docs/format.md](docs/format.md) | A journal's exact bytes, and the steps for changing them. Every change needs a new content version and an upgrade step |
| [ADR 0001](docs/adr/0001-journal-files-reveal-counts-and-sizes.md) | Why journal files may reveal counts and sizes, but never content |
| [ADR 0002](docs/adr/0002-changing-a-secret-re-encrypts-the-journal.md) | Why changing the passphrase or recovery key re-encrypts the journal |
| [ADR 0003](docs/adr/0003-entries-are-stored-as-markdown.md) | Why entries are stored as Markdown |
