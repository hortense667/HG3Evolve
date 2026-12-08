package engine

// The rules every app gets, written as CLAUDE.md in the app folder (followed
// by the app's own EVOLVE.md). The guard rewrites CLAUDE.md after each evolution.
const rulesEn = `# About this folder (HG3 Evolve)

This folder is an app that evolves itself. Each time the user presses the "?" button
at the bottom right of the screen and writes a request, you (Claude Code) are called
to change the files in this folder. When you finish, the app is reloaded.

## Rules

- Make what the request asks for. Keep the change as small as is reasonable.
- Keep existing features working unless the request explicitly asks to change them.
- Do not change the shape of saved data (storage keys, file formats). The user's work
  must still open. If you really must, keep reading the old shape as well.
- You can only read and write files in this folder. You cannot run commands, so you
  cannot create images such as PNG files.
- The "?" button usually waits tucked at the edge of the window near the bottom right, and comes out
  with a name tag when the pointer gets near (some apps show it all the time). Do not put important
  controls right in that corner (about 300px from the right, 80px from the bottom).
- Do not recreate, hide or remove the name tag or the "?" button.
- Do not edit CLAUDE.md or the history file. Read the history to understand intent.
- If the request cannot be done, change nothing and explain why, with an alternative.
- Text you add to the screen should be in the language of the request.

## Report

The request tells you the form of the final report ([What changed] / [What could go wrong]).
It is kept as the "evolution card" of this generation and shown to the user, who can undo
if they do not like what might happen.
`

const rulesJa = `# このフォルダについて（HG3 Evolve）

ここは、自分で自分を書き換えて進化するアプリの本体です。利用者が画面右下の「？」ボタンを押して
注文を書くたびに、あなた（Claude Code）が呼ばれ、このフォルダのファイルを書き換えます。
終わるとアプリが読み直されます。

## 守ること

- 注文されたことを実現する。変更はできるだけ小さく。
- これまでの機能は、注文で明示的に変えろと言われない限り壊さずに残す。
- 保存データの形（保存のキー名、ファイル形式）を変えない。利用者のこれまでの作業が開けなくなる。
  どうしても必要なら、古い形も読めるように互換を残す。
- あなたが使えるのは、このフォルダの中のファイルの読み書きだけ。コマンドは実行できないので、
  PNG などの画像ファイルは作れない。
- 「？」ボタンは、ふだんは画面の右下の端にほんの少しだけ顔を出していて、ポインターを近づけると
  名札と一緒に出てくる（いつも出しておくアプリもある）。右下の隅（右から 300px・下から 80px くらい）に
  大事なボタンや入力欄を置かない。
- 名札と「？」ボタンを作り直したり、隠したり、消したりしない。
- CLAUDE.md と履歴のファイルは書き換えない。履歴は意図をくみ取る参考に読むのはよい。
- 実現できない注文のときは、何も変更せず、できない理由と代案を報告する。
- 画面に足す文字は、注文の言語に合わせる。

## 報告

最後の報告の形（【変えたこと】【起こりうること】）は注文の中で指定される。それはこの世代の
「進化カード」として記録され、利用者の画面に出る。利用者はそれを読んで、気に入らなければ「戻す」を押す。
`

func baseRules(lang string) string {
	if lang == "ja" {
		return rulesJa
	}
	return rulesEn
}
