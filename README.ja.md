# HG3 Evolve

[English](README.md)

**どんなアプリにも付けられる「？」ボタン。** アプリに組み込むと、使う人が自分でアプリを変えられるようになります。「？」を押して「画面の上に今日の文字数を出して」のように頼むと、その人のパソコンで Claude Code がアプリを書き換えます。ひとつの変更がひとつの**世代**になります。

- **起こりうることを教えてくれる。** 変更のたびに、何を変えたかと、それで起こりうる困りごとを、ふつうの言葉で示します。
- **戻すのはボタンひとつ。** 気に入らなければ「↶ 戻す」で、ひとつ前の世代に戻ります。
- **本体の版が上がっても進化は残る。** 新しい版を配ると、利用者の進化はその上に取り込まれます。そのまま当たるものはそのまま、当たらないものは元の注文から Claude Code が作り直し、新しい版がすでに同じことをしているものは不要として外します。
- **進化は分け合える。** 「進化を書き出す」で作った**進化パック**を、同じアプリを使うほかの人が読み込めます。

HG3 Evolve は実行ファイルひとつ（`hg3evolve`、Go 製）です。利用者に必要なのは **Claude Code**（サインイン済み）だけです。Windows 版には Git（MinGit）が入っています。macOS と Linux では Git を入れておいてください。Python や Node.js は要りません。

## ダウンロード

[Releases](https://github.com/hortense667/HG3Evolve/releases) から：

- **Windows**：`hg3evolve-windows-x64.zip`。どこに展開してもかまいません。`hg3evolve.exe` は隣の `git` フォルダーを使います。このフォルダーごとアプリに同梱して配れます。
- **macOS／Linux**：`hg3evolve-darwin-arm64`・`hg3evolve-darwin-amd64`・`hg3evolve-linux-amd64`（`hg3evolve` に名前を変えて `chmod +x`）。
- 自分でビルドするなら `go install github.com/hortense667/hg3evolve@latest`。

[HG3ワード](https://github.com/hortense667/HG3Word)（Chrome 拡張機能）と [HG3ワールド](https://github.com/hortense667/HG3World)（Web アプリ）の「？」ボタンを、ほかのアプリでも使えるように切り出したものです。いまはこの2つも HG3 Evolve で動いているので、それぞれの `evolve.json` が実例になります。

## まず動かす（Web アプリ）

```sh
hg3evolve init -lang ja myapp    # evolve.json・EVOLVE.md・template/index.html を作る
hg3evolve serve -c myapp -open
```

`http://127.0.0.1:3939/` でアプリが開き、右下に名札と「？」が出ます。初回は `template/` を進化する `app/` にコピーして、第0世代として記録します。

既存のアプリに付けるなら、`evolve.json` の `app` をそのフォルダーに向けます（または `template/` に入れます）。

## しくみ

- `hg3evolve serve` は、アプリのフォルダーをこのパソコンにだけ（127.0.0.1）配信し、すべての HTML に「？」のスクリプトを差し込みます。
- 「？」を押すと、アプリのフォルダーで Claude Code をヘッドレスで動かします（`claude -p`）。Claude Code ができるのは、そのフォルダーのファイルを読み書きすることだけで、コマンドは実行できません。
- 終わると**番人**が、変わってはいけないものを元に戻します。「？」本体、`CLAUDE.md`（組み込みのルール＋あなたの `EVOLVE.md`）、`protect` のパス、`inject` の行です。
- 世代はアプリのフォルダーの Git コミットです。コミットメッセージが**進化カード**で、注文・変えたこと・起こりうること・作ったときの版が書かれます。

## evolve.json

| キー | 意味 |
|---|---|
| `name`, `nameJa` | 名札に出す名前（英語／日本語） |
| `app` | 進化するフォルダー（evolve.json からの相対パス） |
| `template` | `app` がまだないときにコピーする元 |
| `version` | アプリの中の JSON ファイル。その `"version"` がアプリの版。新しい版への取り込みに必要 |
| `rules` | アプリ固有の Claude Code 向けルール（既定 `EVOLVE.md`） |
| `history` | アプリに書き込む履歴ファイル（既定 `evolve-history.md`） |
| `language` | `en` か `ja`。メッセージ・プロンプト・「？」の言語。未設定なら「？」はブラウザーに合わせ、English／日本語の切り替えが出る（URL の `?lang=ja` でも） |
| `languageSwitch` | `true` にすると `language` を設定しても English／日本語の切り替えを残す。最初は `language` の言語で始まり、利用者が切り替えられる |
| `button` | 「？」の待ち方。`"tab"`（既定。ポインターが来るまでウィンドウの端にほんの少しだけ見える）、`"button"`（いつも出す）、`"hidden"`（Ctrl+Shift+? か、アプリのメニューから `HG3Evolve.open()` を呼んだときだけ出す）。利用者が「ボタンをいつも出しておく」にチェックすることもできます |
| `side` | `"right"`（既定）か `"left"` |
| `worlds` | アプリに名前を付けて保存するフォルダー。パネルに「名前を付けて保存」「ワールド」（開く・削除）「＋ 新規」が出る。名前のあるワールドは変更のたびに保存し直す |
| `protect` | 進化で変えてはいけないパス |
| `inject` | `{ "file", "text", "where": "first-line" または "after": [...] }`。番人がファイルに保つテキスト |
| `shell` | 「？」のスクリプトをアプリにコピーするときのファイル名（拡張機能用） |
| `preset` | `"chrome-extension"`：`permissions` を保ち、manifest.json が指すファイルを戻し、`_` で始まるファイルを消す |
| `fullReload` | 変わったら全体を読み直す必要があるファイル（拡張機能の `manifest.json` など） |
| `native.name` | Native Messaging のホスト名（拡張機能用） |
| `claude`, `git` | PATH にないときの claude／git のパス |

例は [README.md](README.md#evolvejson) を見てください。

## Chrome 拡張機能

拡張機能は `hg3evolve serve` で配信できないので、「？」は Native Messaging でエンジンと話します（設定例は [README.md](README.md#chrome-extensions)）。

1. 拡張機能を「パッケージ化されていない拡張機能」として読み込み（chrome://extensions、デベロッパー モード）、ID をコピーします。
2. `hg3evolve install-native -c . -extension <ID>` で Chrome と Edge にホストを登録します。
3. 拡張機能を読み直すと、ページに名札と「？」が出ます。ホストを登録していない（ふつうに使うだけの）人には「？」は出ません。
4. サービスワーカーの先頭に `importScripts('evolve.js');` を置きます（`inject` で `"where": "first-line"` にすれば番人が保ちます）。全体の読み直しのあとにページを開き直し、拡張機能のアイコンの右クリックに「ひとつ前の世代に戻す」を出します。進化で画面が壊れたときの非常口です。
5. 「？」入りで拡張機能を配るときは、`hg3evolve shell -c . extension/evolve.js` でスクリプトを書き出します。エンジンを登録していない人には「？」は出ません。

## 新しい版を配ったら

利用者が新しい版をアプリのフォルダーに上書きすると（または `hg3evolve update <新しい版のフォルダー>`）、「？」が気づいて**新しい版に取り込む**ボタンを出します。結果は進化ごとに示されます。

| 印 | 結果 |
|---|---|
| ✔ そのまま | そのまま当たった（Claude Code は使わない） |
| ✎ 当て直した | 当たらなかったので、注文から Claude Code が作り直した |
| － 不要 | 新しい版がすでに同じことをしている |
| ✖ 保留 | できなかった。まだ欲しければ、同じ注文でもう一度「？」を |

`hg3evolve rollback-update` で、直前の取り込みを取り消せます。

## 進化させたアプリを人に渡す

「進化を書き出す」で作る進化パックは小さく、新しい版にも取り込めますが、受け取る人も同じアプリ（と HG3 Evolve）を持っている必要があります。いまのアプリそのものを渡すには：

- 「？」のパネルの **「アプリを書き出す」**（または `hg3evolve share`）で、いまの世代を zip にしてダウンロード フォルダーに保存します。Claude Code 向けのルールと履歴は入りません。
- **Web アプリ**：HTML と JS だけでできていれば、展開して `index.html` を開くだけ。フォルダーを静的ホスティング（GitHub Pages、Netlify など）に置いて URL を送ってもかまいません。サーバーが要るアプリは `hg3evolve serve`（またはアプリ自身のサーバー）で動かしてもらいます。
- **Chrome 拡張機能**：展開して「パッケージ化されていない拡張機能を読み込む」（chrome://extensions、デベロッパー モード）。エンジンを登録していなければ「？」は出ず、ふつうに使えます。
- **スマホ**：HG3 Evolve はパソコンで動きます。スマホの人には、Web アプリを静的ホスティングに置いて URL を送ります。

## コマンド

```
hg3evolve init [フォルダー]
hg3evolve serve [-c evolve.json] [-open]
hg3evolve install-native -extension <id>[,<id>]
hg3evolve status | history | undo | guard
hg3evolve evolve "<注文>"
hg3evolve update [フォルダー] | rollback-update
hg3evolve export [ファイル] | import <ファイル>
hg3evolve share [ファイル]
hg3evolve shell [ファイル]
```

`-c` は evolve.json かそのフォルダー（既定は今のフォルダー）。`-lang en|ja` で言語を指定します。

## ビルド

```sh
go build -o hg3evolve .
go test ./...        # Claude Code の代わりに偽物を使うので、利用枠は使いません
```

## ライセンス

[HG3 Evolve ライセンス](LICENSE)（[英語参考訳](LICENSE.en.md)）。これで作ったり進化させたりしたアプリは、あなたのものです。hg3evolve をアプリに同梱して配ることも、有償・無償を問わず許可なくできます。
