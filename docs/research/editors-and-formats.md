# Browser editors and the formats they store

Research for [#7](https://github.com/papito/deerdairy/issues/7). It feeds "Choose the entry format" ([#20](https://github.com/papito/deerdairy/issues/20)) and "Choose the frontend stack and editor" ([#21](https://github.com/papito/deerdairy/issues/21)). Checked on 24 December 2026.

## Short answer

1. **Store entries as Markdown.** Use CommonMark 0.31.2 plus a short, named list of GitHub extensions, such as strikethrough, task lists and tables. It is the only one of the three formats that a person can read without any software. An Export is then a copy of the text and its images.
2. **Use Milkdown if the Journal should look like a word processor.** It hides Markdown's symbols, stores Markdown, and accepts custom image addresses and uploads. It ran cleanly under a strict Content Security Policy (CSP). Turn on `preserveSource`, or it rewrites text the user never touched.
3. **Use CodeMirror 6 if visible Markdown is acceptable, or if Milkdown disappoints.** The text is the document, so nothing is converted and nothing can be lost. Showing images inside the text is extra work.
4. **Watch Meowdown, but do not start with it.** It shows formatted text while keeping Markdown underneath. It is seven months old and changes almost daily.
5. **Node is not needed for the everyday build.** Bundle the editor once, commit the result, and embed it in the Go program. Only someone updating the editor needs the JavaScript tools.

Storing Markdown also makes the editor replaceable. If the first choice fails, the Journal's data does not change.

The main risk is that `preserveSource` is new: it was first released on 6 December 2026. Prototype Milkdown and CodeMirror side by side before closing #21.

### When this advice would be wrong

Markdown has no syntax for underline, text colour, font size or alignment. If v1 must have any of these, choose between raw HTML inside Markdown, which weakens the case for Markdown, and an HTML or JSON format.

## How this was tested

Sources are project repositories, official documentation, specifications and the npm registry. Results marked **measured** come from my own tests:

- Packages were installed without running their install scripts. They were bundled with esbuild 0.28.2 and run in headless Chromium 160, with some checks repeated in WebKit 27.2.
- **Not tested:** Firefox (it would not start in the test setup), real screen readers, phones, and input methods for languages such as Japanese.
- Bundle sizes depend on the features included (1 KB here is 1,024 bytes). Each bundle had the usual journal formatting, undo and Markdown support where the editor offers it.

## Comparison

Every editor in this table is free for this use. "Releases" counts stable npm releases in the last 12 months.

| Editor | Native format | Licence | Latest version | Releases | JavaScript, minified / gzipped (measured) |
|---|---|---|---|---|---|
| Milkdown, core kit | ProseMirror tree, Markdown in and out | MIT | 7.27.0, 24 Dec 2026 | 20 | 496 / 153 KB |
| Milkdown, Crepe UI with 4 features | same | MIT | 7.27.0, 24 Dec 2026 | 20 | 739 / 240 KB |
| CodeMirror 6 | Plain text | MIT | view 6.44.5, 24 Dec 2026 | 38 | 505 / 174 KB |
| Atomic Editor (CodeMirror and React) | Plain text | MIT | 0.6.2, 11 Jul 2026 | 14 | 799 / 265 KB |
| Meowdown | ProseMirror tree with Markdown symbols kept in the text | MIT | 0.87.1, 14 Dec 2026 | 161 since May | 968 / 319 KB at start |
| ProseMirror | JSON tree | MIT | view 1.45.0, 22 Dec 2026 | 23 | 336 / 115 KB |
| Tiptap | JSON tree or HTML | MIT | 3.35.3, 18 Dec 2026 | 66 | 509 / 161 KB |
| Lexical | JSON tree | MIT | 0.54.0, 2 Dec 2026 | 15 | 326 / 107 KB |
| Quill | Delta (JSON) | BSD-3-Clause | 2.0.3, 30 Nov 2024 | 0 | 200 / 58 KB |
| OverType | Plain text | MIT | 2.9.0, 14 Nov 2026 | 21 | 164 / 45 KB |
| Textarea with preview (markdown-it, DOMPurify) | Plain text | MIT; MPL-2.0 or Apache-2.0 | 15.2.1; 3.5.2, Dec 2026 | 16; 25 | 136 / 54 KB |

Version and date source: the npm registry, for example [`@milkdown/kit`](https://registry.npmjs.org/@milkdown%2fkit), [`@codemirror/view`](https://registry.npmjs.org/@codemirror%2fview) and [`quill`](https://registry.npmjs.org/quill). Meowdown's count includes every version since it first appeared on 5 May 2026.

Size matters little here. The files come from the user's own computer, and the largest is small next to a Go program.

ProseMirror and CodeMirror moved from GitHub to [the author's own server](https://code.haverbeke.berlin/codemirror/view). Their main GitHub repositories are archived, but both projects are active.

## Does Markdown survive?

I loaded each example in the [CommonMark 0.31.2 specification](https://spec.commonmark.org/0.31.2/) and saved it without editing. This covers the 588 examples outside the two raw HTML sections. "Same meaning" means the reference parser produced the same HTML before and after. The examples are deliberately awkward, so ordinary writing does better than these numbers suggest.

| Editor | Text identical | Same meaning |
|---|---|---|
| Textarea, OverType, CodeMirror | 588 | 588 |
| Milkdown with `preserveSource` | 588 | 588 |
| Meowdown | 446 | 570 |
| Milkdown, default settings | 131 | 547 |
| ProseMirror with `prosemirror-markdown` | 97 | 535 |
| Lexical with `@lexical/mdast` (experimental) | 127 | 485 |
| Tiptap with `@tiptap/markdown` | 104 | 462 |
| Lexical with `@lexical/markdown` | 167 | 349 |
| Quill | No Markdown support | |

**Milkdown.** By default it [normalizes what it writes](https://github.com/Milkdown/milkdown/blob/d7134cf6916572fede7b41a16c95a7df787abeda/packages/core/src/internal-plugin/markdown-source.ts#L10). With `preserveSource`, an unedited entry comes back byte for byte, and after an edit only the changed blocks are rewritten. I added a paragraph to each example: 581 of 588 kept their original text, and 585 kept their meaning. The three failures were a lone link definition and two links with no text. The setting arrived in [7.24.0](https://github.com/Milkdown/milkdown/blob/d7134cf6916572fede7b41a16c95a7df787abeda/packages/crepe/CHANGELOG.md), released 6 December 2026.

**Meowdown.** It keeps the text inside each block but tidies the blocks themselves. For example, blank lines between list items can disappear.

**Tiptap.** Its Markdown support is [described as an early release](https://tiptap.dev/docs/editor/markdown). It drops what it has no extension for: without the table and task list extensions, my test entry lost its table and its checkbox marks with no warning.

**Lexical.** The stable converter does not follow the CommonMark grammar. The newer `@lexical/mdast` does, but it is [marked experimental, and its documentation says round trips are "close, not exact"](https://github.com/meta/lexical/blob/4985fdfbbc3c097df5d6435c7b7d5d827bba052d/packages/lexical-website/docs/serialization/markdown-mdast.md#L138).

Whichever editor is chosen, save only after a real edit. Opening an old entry must never rewrite it.

## Images

The app needs three things: a short address in the stored text, a way to turn it into a local URL, and a hook for pasted or dropped files.

| Editor | Custom address | Paste and drop | Watch out for |
|---|---|---|---|
| Milkdown Crepe | [`proxyDomURL`](https://github.com/Milkdown/milkdown/blob/d7134cf6916572fede7b41a16c95a7df787abeda/docs/api/component-image-block.md) | `onUpload` (paste measured) | Resizing writes the ratio into the image description, giving `![1.00](cat.png)`. Setting `resizable: false` stopped this. |
| Milkdown core kit | Custom node view | [Upload plugin](https://github.com/Milkdown/milkdown/blob/d7134cf6916572fede7b41a16c95a7df787abeda/docs/api/plugin-upload.md) | By default it puts the whole image into the text as base64. |
| CodeMirror 6 | Write a widget | Write a handler | No image feature is included. |
| Atomic Editor | [None: uses the address as written](https://github.com/kenforthewin/atomic-editor/blob/b6ed65f01bde4510031bc7a495520bc1a7688c66/src/image-blocks.ts#L64) | None found | Relative addresses still work if the server answers them. |
| Meowdown | `resolveImageUrl` | [`onFilePaste`](https://github.com/prosekit/meowdown/blob/ed8cb0967ee20f13a7724aed40e237b687e9f5f1/packages/core/src/extensions/file-paste.ts) (paste measured) | See the network requests noted below. |
| Tiptap | Custom node view | [File handler extension](https://github.com/ueberdosis/tiptap/blob/f0b50fe113903669a9d2a633ae38f59260f2c4fe/packages/extension-file-handler/src/types.ts) (paste measured) | The handler must insert the image itself. |
| Lexical | Write an image node | [`DRAG_DROP_PASTE`](https://github.com/meta/lexical/blob/4985fdfbbc3c097df5d6435c7b7d5d827bba052d/packages/lexical-rich-text/src/index.ts#L169) | The only image node is in the demo app, not in a package. |
| Quill | Custom blot | [Uploader module](https://github.com/slab/quill/blob/539cbffd0a13b18e9c65eb84dd35e6596e403158/packages/quill/src/modules/uploader.ts#L67) | Base64 by default. |
| OverType | Not applicable | Upload hook | [Images are never displayed](https://github.com/panphora/overtype/blob/3a231ff773f2b96fd5eb6fc2ea61bcec307634c6/README.md#images-not-supported), by design. |

Base64 images must be avoided. They bloat every entry, search and save.

For #20, a relative path such as `attachments/<id>.jpg` is worth considering. The Go server can answer it, and an Export that writes the same folder works in any Markdown viewer without rewriting the text.

## Content Security Policy

I ran each editor with this policy, then again with `require-trusted-types-for 'script'` added:

```text
default-src 'none'; script-src 'self'; style-src 'self'; img-src 'self' blob:;
font-src 'self'; connect-src 'self'; base-uri 'none'; form-action 'none';
frame-ancestors 'none'
```

| Editor (measured in Chromium) | Strict policy | With Trusted Types |
|---|---|---|
| Milkdown core kit and 4-feature Crepe | Clean | Clean |
| ProseMirror, Lexical, textarea with preview | Clean | Clean |
| Tiptap | Clean with `injectCSS: false` | Clean with `injectCSS: false` |
| CodeMirror 6 | One style block refused; clean with [`EditorView.cspNonce`](https://code.haverbeke.berlin/codemirror/view/src/commit/e7532b99b4ec741e05462e7a4c752799f0fcfd4a/src/editorview.ts#L1214) | Works, same style issue |
| Meowdown | Works, but its built-in icons need `img-src data:` | Works, same icon issue |
| Quill | Clean | Fails to start |
| OverType | Works, but loses its inline styles | Fails to start |

- WebKit gave the same strict-policy results for Milkdown's core kit, ProseMirror, Tiptap, Lexical, CodeMirror, Meowdown and Quill.
- The full Crepe bundle includes CodeMirror for code blocks, so it has the same style issue. The four-feature version does not. I did not check whether Crepe accepts a nonce.
- No editor contacted another server during the tests. However, Meowdown's default settings [fetch X posts through a third-party site and YouTube details from YouTube](https://github.com/prosekit/meowdown/blob/ed8cb0967ee20f13a7724aed40e237b687e9f5f1/packages/core/src/extensions/post-embed.ts#L38) when an entry embeds them. That would reveal what someone writes about. `connect-src 'self'` blocks it.

## Accessibility, right-to-left text and translation

| Editor | Accessibility | Right-to-left | UI text |
|---|---|---|---|
| Milkdown Crepe | [Text box role, a label option, keyboard-operable toolbar](https://github.com/Milkdown/milkdown/blob/d7134cf6916572fede7b41a16c95a7df787abeda/docs/api/crepe.md#L105). Tab is captured unless `tabIndent: false`. | Not handled; CSS below | [`locale` option covers all text](https://github.com/Milkdown/milkdown/blob/d7134cf6916572fede7b41a16c95a7df787abeda/docs/api/crepe.md#L131), added 19 Dec 2026 |
| CodeMirror 6 | [Project says it works well with screen readers](https://code.haverbeke.berlin/codemirror/website/src/commit/bda63979f875047f699feb61ae5a8f05e66652cf/site/index.html). [Tab is not captured](https://code.haverbeke.berlin/codemirror/website/src/commit/bda63979f875047f699feb61ae5a8f05e66652cf/site/examples/tab/index.md) by default. | [Supported](https://code.haverbeke.berlin/codemirror/website/src/commit/bda63979f875047f699feb61ae5a8f05e66652cf/site/examples/bidi/index.md), including [per line](https://code.haverbeke.berlin/codemirror/view/src/commit/e7532b99b4ec741e05462e7a4c752799f0fcfd4a/src/editorview.ts#L1047) | [`phrases`](https://code.haverbeke.berlin/codemirror/website/src/commit/bda63979f875047f699feb61ae5a8f05e66652cf/site/examples/translate/index.md) |
| Meowdown | Label option, but no text box role by default (measured). [Since 0.87.1, Tab does not leave the editor](https://github.com/prosekit/meowdown/blob/ed8cb0967ee20f13a7724aed40e237b687e9f5f1/packages/core/CHANGELOG.md). | One direction for the whole entry; CSS below | [Some English text is fixed in the code](https://github.com/prosekit/meowdown/blob/ed8cb0967ee20f13a7724aed40e237b687e9f5f1/packages/core/src/extensions/image.ts#L62) |
| ProseMirror | No role by default (measured); the app adds it | The app adds it | None included |
| Tiptap | [The app builds and labels the UI](https://tiptap.dev/docs/guides/accessibility) | [`textDirection: 'auto'`](https://github.com/ueberdosis/tiptap/blob/f0b50fe113903669a9d2a633ae38f59260f2c4fe/packages/core/src/types.ts#L338) | None included |
| Lexical | [Documented keyboard rules and a helper package](https://github.com/meta/lexical/blob/4985fdfbbc3c097df5d6435c7b7d5d827bba052d/packages/lexical-website/docs/concepts/keyboard-accessibility.md) | Automatic for each paragraph (measured) | None included |
| Quill | Toolbar labels in English | A toolbar button for each paragraph | [Some text is fixed in its CSS](https://github.com/slab/quill/blob/539cbffd0a13b18e9c65eb84dd35e6596e403158/packages/quill/src/assets/snow/tooltip.styl#L12) |
| OverType, textarea | The browser's own text field | `dir` attribute | OverType: `labels` option |

For Milkdown and Meowdown, `unicode-bidi: plaintext; text-align: start` on paragraphs put Arabic text on the right and English on the left, in both Chromium and WebKit (measured). I checked the layout only, not cursor movement.

These are claims and code checks, not an accessibility test. The chosen editor still needs a session with VoiceOver, and ideally NVDA.

## Licences

The Free Software Foundation lists [MIT ("Expat"), ISC, the 2- and 3-clause BSD licences, Apache 2.0 and MPL 2.0 as compatible with GPL-3](https://web.archive.org/web/20261213231438/https://www.gnu.org/licenses/license-list.en.html). (This is an archived copy, because the live site did not respond.) I checked the declared licence of every package in the main bundles:

- **Milkdown Crepe:** 114 MIT packages, plus DOMPurify (MPL-2.0 or Apache-2.0).
- **CodeMirror:** 21 packages, all MIT.
- **Meowdown:** 185 MIT, 2 ISC and 1 BSD-2-Clause.

**Paid features.** Tiptap's editor is free, but [comments, document history, AI and DOCX conversion need a paid plan](https://tiptap.dev/pricing). A single-user Journal needs none of them. I found no paid features in Milkdown, ProseMirror, CodeMirror, Lexical, Quill or Meowdown.

**Two duties when shipping a bundle:**

- Keep the licence notices. Minifiers can strip them, so ship a third-party notices file.
- Offer the real source. GPL-3 defines source code as ["the preferred form of the work for making modifications"](https://github.com/papito/deerdairy/blob/main/LICENSE#L114), and a minified file is not that. Commit the entry file, the lockfile and the build script next to the bundle. This is my reading, not legal advice.

## Building without Node

PocketBase, one of the map's reference projects, already works this way. It [embeds a committed `dist` folder](https://github.com/pocketbase/pocketbase/blob/7f2773ec234b62d0b80ca47c508397cb3d0da3ea/ui/embed.go#L11) and [needs Node only for UI changes](https://github.com/pocketbase/pocketbase/blob/7f2773ec234b62d0b80ca47c508397cb3d0da3ea/CONTRIBUTING.md).

Every editor here bundled into static files with one esbuild command. Three ways to run that step:

1. **Node and esbuild, only when the editor changes.** This is the simplest. Continuous integration can rebuild the bundle and fail if it differs from the committed one.
2. **esbuild from Go.** esbuild is written in Go, has a [Go API](https://pkg.go.dev/github.com/evanw/esbuild/pkg/api), and can be [installed without npm](https://esbuild.github.io/getting-started/). The editor packages must still be downloaded from the npm registry. I did not test this route.
3. **No bundling.** This suits a textarea or OverType, which ships ready-made files.

## Markdown, HTML or JSON

| Need | Markdown | HTML | Editor JSON |
|---|---|---|---|
| Readable in 30 years without software | Yes | Partly; tags get in the way | No |
| Defined outside one project | [CommonMark](https://spec.commonmark.org/0.31.2/), with a test suite | Web standard | No; each editor has its own |
| Search | Works on the raw text; better after removing the symbols | Tags must be removed | The tree must be walked |
| Export to plain files | Copy | Copy, less pleasant to read | Needs a converter |
| Safe display | Turn off raw HTML and check links | Needs a full HTML sanitizer | Check the structure and links |
| Changing editor later | Easy | Possible, with some loss | Hard |
| Rich formatting | Limited | Full | Full |

**Markdown.** CommonMark quotes the original goal that a document ["should be publishable as-is, as plain text"](https://spec.commonmark.org/0.31.2/#what-is-markdown-). It has two weaknesses:

- There are many dialects, and [no text is ever "invalid" Markdown](https://www.rfc-editor.org/rfc/rfc7763), so mistakes are silent. Record the dialect with each entry, for example `commonmark-0.31.2+strikethrough+tasklist+table`.
- GitHub's extensions have [a specification, last versioned in 2019](https://github.github.com/gfm/). Keep the list of extensions short.

**JSON.** The format belongs to the editor. ProseMirror's JSON [is read back through the app's own schema](https://code.haverbeke.berlin/prosemirror/website/src/commit/a78b1d31b0ebfaed5b8696b7d862f19c607ca400/markdown/guide/schema.md). Lexical warns that changing an existing property ["can corrupt existing documents"](https://github.com/meta/lexical/blob/4985fdfbbc3c097df5d6435c7b7d5d827bba052d/packages/lexical-website/docs/serialization/serialization.md#L784). The app would have to maintain converters for as long as old entries exist.

**HTML.** This is a sound second choice if rich formatting becomes a must. It is long-lived and any browser can show it. It is also the riskiest to display, because the stored format can carry scripts.

### Showing Markdown safely

- The Markdown media type document advises sanitizing [the output, not the Markdown](https://www.rfc-editor.org/rfc/rfc7763).
- In Go, goldmark follows CommonMark 0.31.2 and [leaves out raw HTML and dangerous links by default](https://github.com/yuin/goldmark/blob/f882e9566eae7e6a4919d028eefe8a1c676d626f/README.md#security). It is active: 2.2.1 came out on 21 December 2026, and 1.8.8 on 16 December. Version 2 calls itself an early release.
- goldmark [blocks a list of known bad link types](https://github.com/yuin/goldmark/blob/f882e9566eae7e6a4919d028eefe8a1c676d626f/renderer/html/html.go#L1095) and lets everything else through. Deer Dairy should instead allow only `https`, `http`, `mailto` and its own attachments.
- Allow images only from the Journal's attachments. A pasted remote image would tell its server each time the entry is opened. `img-src 'self'` also blocks this.
- bluemonday, the usual Go HTML sanitizer, has been quiet: its last tag is from July 2024 and its last commit from April 2025. That is another reason not to depend on it for the main format.

## Editors ruled out

- **Quill:** no release since November 2024, and no Markdown support.
- **Tiptap:** a good toolkit, but weaker than Milkdown at keeping Markdown. It would be a strong choice for JSON or HTML storage.
- **Lexical:** no ready-made image support outside React demos, and its better Markdown package is experimental.
- **ProseMirror alone:** solid, but Milkdown already builds the missing parts on top of it.
- **TOAST UI Editor:** archived on GitHub, and npm marks it as no longer supported.
- **EasyMDE:** built on CodeMirror 5, the previous generation. It can also download its icon font from the internet.
- **OverType:** cannot show images.
- **Trix and Lexxy:** both produce HTML, and come from the makers of Ruby on Rails with that framework in mind.
- **BlockNote, MDXEditor and Plate:** require React. BlockNote's core is MPL-2.0, and its extra packages are GPL-3.0 or paid.
- **CKEditor 5 and TinyMCE:** "GPL 2 or later" allows use here, but both are HTML editors with a commercial product behind them.

## Questions for the next tickets

For #20:

1. Is any formatting needed that Markdown cannot express, such as underline, colour or alignment?
2. Which extensions belong in v1? Strikethrough and task lists are cheap. Tables cost the most in every editor.
3. Should a single line break show as a new line? Milkdown joins the lines, as CommonMark does. Meowdown and CodeMirror show them as typed.
4. Is image resizing needed? Milkdown stores the size in the image description, which screen readers use.

For #21:

1. Should people see the Markdown symbols? This decides between Milkdown and CodeMirror more than any measurement here.
2. Is `preserveSource` reliable with long, real entries? Test it in the prototype, including undo, paste and dictated text.
3. Is a project led mainly by one person acceptable? This applies to Milkdown, CodeMirror and Meowdown alike. Storing Markdown limits the damage if one stops.
