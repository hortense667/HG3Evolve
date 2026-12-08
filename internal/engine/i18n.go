package engine

import (
	"fmt"
	"strings"
)

// Messages the engine sends to the "?" (and prints on the command line).
var texts = map[string][2]string{ // key: {en, ja}
	"busy":            {"Another evolution is in progress.", "ほかのタブで進化の途中です。"},
	"empty":           {"The request is empty.", "注文が空です。"},
	"unknown":         {"Unknown command: %s", "知らない命令です: %s"},
	"leftover":        {"(Cleaned up an unfinished change from last time)", "（前回の書きかけが残っていたので片づけました）"},
	"overwritten":     {"Version %s has been copied over the app. Press \"Carry evolutions into the new version\" first.", "%s が上書きされています。先に「新しい版に取り込む」を押してください。"},
	"noMore":          {"Cannot go back any further (this is Generation 0).", "これ以上は戻れません（第0世代です）。"},
	"noPending":       {"No new version copied over the app was found.", "上書きされた新しい版が見つかりません。"},
	"sameVersion":     {"It is the same version (%s). Nothing to carry over.", "同じ版（%s）です。取り込むものはありません。"},
	"noManifest":      {"Cannot read the version of the new app: %s", "新しい版の版番号が読めません: %s"},
	"carryStart":      {"Carrying %[3]d evolution(s) from %[1]s to %[2]s.", "%[1]s → %[2]s に、%[3]d件の進化を取り込みます。"},
	"cancelled":       {"Stopped. Everything is back as it was before carrying over.", "中止しました。取り込む前の状態に戻しました。"},
	"noRollback":      {"There is no carry-over to undo.", "取り消せる取り込みがありません。"},
	"rolledBack":      {"Back to the state before carrying over (%s).", "取り込む前の状態に戻しました（%s）。"},
	"nothingToExport": {"There are no evolutions to export (still Generation 0).", "書き出す進化がありません（第0世代のままです）。"},
	"badName":         {"That name cannot be used", "その名前は使えません"},
	"noWorld":         {"No world named \"%s\"", "「%s」というワールドはありません"},
	"worldSaved":      {"✔ Saved as \"%s\"", "✔ 「%s」として保存しました"},
	"exported":        {"✔ Exported %d evolution(s): %s", "✔ %d件の進化を書き出しました：%s"},
	"sharedApp":       {"✔ Saved the app as it is now: %s\nUnzip it and use it like the original (a web app: open index.html, or hg3evolve serve).", "✔ いまのアプリを書き出しました：%s\n展開すれば、元のアプリと同じように使えます（Web アプリなら index.html を開くか hg3evolve serve）。"},
	"notPack":         {"This is not an HG3 Evolve evolution pack.", "進化パックではありません。"},
	"heldHint":        {"For evolutions on hold, read the request and ask again with \"?\".", "保留になった進化は、注文の文面を見て、もう一度「？」から頼んでください。"},
	"jobUpdate":       {"Carry evolutions into the new version", "新しい版に進化を取り込む"},
	"jobImport":       {"Import an evolution pack", "進化パックを読み込む"},
	"gen0":            {"Generation 0 (from %s %s)", "第0世代（%s %s から）"},
	"historyHead":     {"# Evolution history (written automatically)", "# 進化の履歴（自動で書かれる）"},
	"historyGen0":     {"- Generation 0: %s %s", "- 第0世代：%s %s から"},
	"historyGen":      {"- Generation %d: %s", "- 第%d世代：%s"},
	"same":            {"carried over as is", "そのまま"},
	"redone":          {"rebuilt by Claude Code", "当て直した"},
	"unneeded":        {"not needed", "不要"},
	"held":            {"on hold", "保留"},
	"seconds":         {"⏱ %ds", "⏱ %d秒"},
	"gitMissing":      {"git was not found. Install Git, or put it next to hg3evolve.", "git が見つかりません。Git を入れるか、hg3evolve と同じ場所に置いてください。"},
}

// T formats a message in the language ("en" or "ja").
func T(lang, key string, args ...any) string {
	t, ok := texts[key]
	if !ok {
		return key
	}
	s := t[0]
	if lang == "ja" {
		s = t[1]
	}
	if len(args) > 0 {
		s = fmt.Sprintf(s, args...)
		// an empty argument (no version) leaves a double space
		s = strings.ReplaceAll(strings.ReplaceAll(s, "  ", " "), " から", "から")
		s = strings.ReplaceAll(s, " )", ")")
	}
	return s
}

// Claude Code is asked in the language of the screen.
var prompts = map[string][2]string{
	"evolve": {
		"Evolve the app in this folder according to the following request.\n\n[Request]\n%s\n",
		"次の要求に従って、このフォルダのアプリを進化させてください。\n\n【要求】\n%s\n",
	},
	"errors": {
		"\n[For reference: errors currently occurring in the app]\n%s\n",
		"\n【参考：いまのアプリの画面で発生しているエラー】\n%s\n",
	},
	"report": {
		"\nWhen you finish, report in English in exactly this form:\n[What changed]\n(1-3 lines)\n[What could go wrong]\n(problems this change might cause, as bullet points in words the user understands; \"none\" if nothing comes to mind)\n",
		"\n作業が終わったら、次の形で日本語で報告してください。\n【変えたこと】\n（1〜3 行）\n【起こりうること】\n（この変更で起こりうる困りごとを、利用者にわかる言葉で箇条書き。思い当たらなければ「特になし」）\n",
	},
	"reapply": {
		`The app is now version %[1]s. Earlier, on version %[2]s, it was evolved by the following request.
Make that evolution again on the app as it is now.

[Request]
%[3]s
%[4]s
[For reference: the change on the earlier version (diff)]
%[5]s

- If the app already has the same feature or fix, change nothing and make the first line of your report "[Verdict] not needed".
- If it cannot be done, change nothing, write "[Verdict] cannot", and say why.
- If you did it, write "[Verdict] redone", then [What changed] and [What could go wrong].
`,
		`このアプリは、いま版 %[1]s です。以前、版 %[2]s の上で、次の注文によって進化させられていました。
その進化を、いまのアプリの上でもう一度実現してください。

【注文】
%[3]s
%[4]s
【参考：以前の版での変更（差分）】
%[5]s

- いまのアプリに、すでに同じ機能や修正が入っているなら、何も変更せず、報告の最初の行を「【判定】不要」にしてください。
- 実現できないなら、何も変更せず「【判定】できない」として、理由を書いてください。
- 実現したら「【判定】当て直した」とし、続けて【変えたこと】【起こりうること】を書いてください。
`,
	},
	"thenChanged": {"\n[What changed then]\n%s\n", "\n【そのとき変えたこと】\n%s\n"},
	"thenRisks":   {"\n[What could go wrong, as said then]\n%s\n", "\n【そのとき起こりうると言われたこと】\n%s\n"},
}

func P(lang, key string, args ...any) string {
	t := prompts[key]
	s := t[0]
	if lang == "ja" {
		s = t[1]
	}
	return fmt.Sprintf(s, args...)
}
