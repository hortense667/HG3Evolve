# HG3 Evolve

[日本語](README.ja.md)

**The "?" button for any app.** Put it in your app, and your users can change the app themselves: press "?", say what they want ("show today's word count at the top"), and Claude Code changes the app on their machine. Each change becomes a *generation*:

- **It tells you what could go wrong.** After each change, the "?" shows what was changed and the problems it might cause, in plain words.
- **Undo is one button.** If you don't like a change, "↶ Undo" goes back one generation.
- **Changes survive your updates.** When you ship a new version, the user's evolutions are carried over to it: applied as they are when they fit, redone by Claude Code from the original request when they don't, dropped when the new version already does the same thing.
- **Changes can be shared.** "Export evolutions" writes an *evolution pack* that others with the same app can load.

HG3 Evolve is one executable (`hg3evolve`, written in Go). Users need only **Claude Code** (signed in). The Windows download includes Git (MinGit); on macOS and Linux, Git must be installed. No Python or Node.js needed.

## Download

From [Releases](https://github.com/hortense667/HG3Evolve/releases):

- **Windows**: `hg3evolve-windows-x64.zip`. Unzip anywhere; `hg3evolve.exe` uses the `git` folder next to it. You can ship this folder with your app.
- **macOS / Linux**: `hg3evolve-darwin-arm64`, `hg3evolve-darwin-amd64`, `hg3evolve-linux-amd64` (rename to `hg3evolve`, `chmod +x`).
- Or build it: `go install github.com/hortense667/hg3evolve@latest`.

It grew out of the "?" button of [HG3 Word](https://github.com/hortense667/HG3Word) (a Chrome extension) and [HG3 World](https://github.com/hortense667/HG3World) (a web app), which now both run on it: see their `evolve.json` for real examples.

## Quick start (web app)

```sh
hg3evolve init myapp          # evolve.json, EVOLVE.md, template/index.html
hg3evolve serve -c myapp -open
```

Your app opens at `http://127.0.0.1:3939/` with a name tag and a "?" at the bottom right. The first run copies `template/` to `app/`, the folder that evolves, and records it as Generation 0.

To use an existing app, point `app` in `evolve.json` at its folder (or put it in `template/`).

## How it works

- `hg3evolve serve` serves the app folder to this machine only (127.0.0.1) and adds the "?" script to every HTML page.
- On "?", it runs Claude Code headless in the app folder (`claude -p`). Claude Code can only read and write files there, with no shell commands.
- Afterwards a *guard* puts back what must not change: the "?" itself, `CLAUDE.md` (rules for Claude: the built-in rules plus your `EVOLVE.md`), the paths in `protect`, and the lines in `inject`.
- Each generation is a Git commit in the app folder. The commit message is the *evolution card*: the request, what changed, what could go wrong, and the app version it was made on.

## evolve.json

```json
{
  "name": "My App",
  "nameJa": "マイアプリ",
  "app": "app",
  "template": "template",
  "version": "manifest.json",
  "language": "en",
  "protect": ["lib/vendor"],
  "inject": [],
  "serve": { "port": 3939, "index": "index.html" }
}
```

| Key | Meaning |
|---|---|
| `name`, `nameJa` | Name on the name tag (English / Japanese) |
| `app` | The folder that evolves (relative to evolve.json) |
| `template` | Copied to `app` when `app` does not exist yet |
| `version` | A JSON file in the app whose `"version"` is the app's version. Needed to carry evolutions over to a new version |
| `rules` | App-specific rules for Claude Code (default `EVOLVE.md`) |
| `history` | History file written into the app (default `evolve-history.md`) |
| `language` | `en` or `ja`. Messages, prompts, and the "?". If unset, the "?" follows the browser and has an English / 日本語 switch (also `?lang=ja` in the URL) |
| `languageSwitch` | `true` keeps the English / 日本語 switch when `language` is set: the app starts in `language` and the user can change it |
| `button` | How the "?" waits: `"tab"` (default; only a sliver at the window's edge until the pointer comes), `"button"` (always shown), `"hidden"` (shown only by Ctrl+Shift+? or `HG3Evolve.open()` from your app's menu). Users can also tick "Always show the button" |
| `side` | `"right"` (default) or `"left"` |
| `worlds` | A folder for named copies of the app. Adds "Save as…", "Worlds" (open / delete) and "+ New" to the panel. Named worlds are saved again after every change |
| `protect` | Paths in the app that evolutions may not change |
| `inject` | `{ "file", "text", "where": "first-line" \| "after": [...] }`. Text the guard keeps in a file |
| `shell` | File name to copy the "?" script into the app (for extensions) |
| `preset` | `"chrome-extension"`: keeps `permissions`, restores files manifest.json points to, removes `_`-files |
| `fullReload` | Files whose change needs a full reload (e.g. `manifest.json` of an extension) |
| `native.name` | Native Messaging host name (extensions) |
| `claude`, `git` | Paths to claude / git if not on PATH |

## Chrome extensions

An extension cannot be served by `hg3evolve serve`, so the "?" talks to the engine through Native Messaging:

```json
{
  "name": "My Extension",
  "app": "extension",
  "version": "manifest.json",
  "shell": "evolve.js",
  "preset": "chrome-extension",
  "permissions": ["nativeMessaging", "storage"],
  "fullReload": ["manifest.json"],
  "native": { "name": "com.example.myext_evolve" },
  "inject": [
    { "file": "page.html", "text": "<script src=\"evolve.js\"></script>", "after": ["<head>\n"] }
  ]
}
```

1. Load the extension unpacked (chrome://extensions, Developer mode) and copy its ID.
2. `hg3evolve install-native -c . -extension <ID>` registers the host for Chrome and Edge.
3. Reload the extension. The name tag and "?" appear on the page. Without the host (ordinary users), the "?" stays hidden.
4. Put `importScripts('evolve.js');` first in the service worker (an `inject` with `"where": "first-line"` keeps it there). It reopens the page after a full reload, and adds "back one generation" to the right-click menu of the extension's icon: a way out when an evolution breaks the page.
5. To distribute the extension with the "?" in it, write the script with `hg3evolve shell -c . extension/evolve.js`. Users without the engine registered never see the "?".

## When you ship a new version

The user copies the new version over the app folder (or runs `hg3evolve update <folder with the new version>`). The "?" notices it and offers **Carry over to the new version**. The results are listed per evolution:

| Mark | Result |
|---|---|
| ✔ same | Applied as it was (no Claude Code) |
| ✎ redone | Did not fit; Claude Code redid it from the request |
| － unneeded | The new version already does this |
| ✖ held | Could not be done; ask "?" again with the same request if you still want it |

`hg3evolve rollback-update` undoes the latest carry-over.

## Sharing an evolved app

"Export evolutions" makes an evolution pack: small, and it carries over to new versions, but the other person needs the same app (and HG3 Evolve) to load it. To hand someone the app itself, as it is now:

- **"Export this app"** in the "?" panel (or `hg3evolve share`) saves the current generation as a zip in Downloads, without the rules for Claude Code and the history.
- **Web app**: if it is plain HTML/JS, they unzip it and open `index.html`, or you put the folder on any static host (GitHub Pages, Netlify, ...) and send the URL. Apps that need a server: they run `hg3evolve serve` (or your app's own server).
- **Chrome extension**: they unzip it and load it unpacked (chrome://extensions, Developer mode). Without the engine registered, the "?" stays hidden; they just use it.
- **Phone**: HG3 Evolve runs on a PC. For a phone, publish the web app (a static host) and send the URL.

## Commands

```
hg3evolve init [folder]
hg3evolve serve [-c evolve.json] [-open]
hg3evolve install-native -extension <id>[,<id>]
hg3evolve status | history | undo | guard
hg3evolve evolve "<request>"
hg3evolve update [folder] | rollback-update
hg3evolve export [file] | import <file>
hg3evolve share [file]
hg3evolve shell [file]
```

`-c` is evolve.json or its folder (default: the current folder). `-lang en|ja` sets the language.

## Building

```sh
go build -o hg3evolve .
go test ./...        # uses a stub instead of Claude Code: no API use
```

## License

[HG3 Evolve License](LICENSE) ([English reference translation](LICENSE.en.md)). Apps you make or evolve with it are yours, and you may bundle hg3evolve with your app, free or paid, without asking.
