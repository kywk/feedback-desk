# Issue Tracker — GitHub

使用 [kywk/feedback-desk 的 GitHub Issues](https://github.com/kywk/feedback-desk/issues) 管理已發布的規格、需求、任務、相依關係及實際派工狀態。[本機追蹤文件](../tracking/roadmap.md)保留開發計畫、任務卡、驗收證據與交接紀錄。兩邊以任務 ID 和 Issue 編號交叉引用。

使用 `gh`，每次操作都明確指定 `kywk/feedback-desk`（origin）。禁止向 upstream 發布。每次工作階段首次建立 Issue 前，執行 `gh repo view kywk/feedback-desk --json nameWithOwner,hasIssuesEnabled` 核對目的地。

## Pull requests as a triage surface

**PRs as a request surface: no.**

## 發布與查詢

Skill 要求發布規格或任務時，先查重，再建立 GitHub Issue。多行本文可用 `--body-file`。分類依[標籤對照表](triage-labels.md)。查詢指定任務時讀取本文、標籤、指派及留言。

```sh
repo=kywk/feedback-desk
gh issue list --repo "$repo" --state open --json number,title,body,labels,comments
gh issue create --repo "$repo" --title "$title" --body-file "$spec" --label ready-for-agent
gh issue view "$number" --repo "$repo" --json number,title,body,labels,assignees,comments,blockedBy
gh issue edit "$number" --repo "$repo" --add-label "$new_label" --remove-label "$old_label"
```

## 父子任務與阻擋關係

優先使用 GitHub 原生子議題與相依關係。父子關係表示工作拆分，阻擋關係決定開工順序。所有前置 Issue 都已關閉才解除阻擋。以下命令使用 GitHub Issue 編號。

```sh
repo=kywk/feedback-desk
gh issue create --repo "$repo" --title "$title" --body-file "$body" --parent "$parent" --blocked-by "$blocker"
gh issue edit "$parent" --repo "$repo" --add-sub-issue "$child"
gh issue edit "$child" --repo "$repo" --add-blocked-by "$blocker"
gh api "repos/$repo/issues/$child" --jq '.issue_dependencies_summary.blocked_by'
```

無法使用原生關聯時，母 Issue 以任務清單記錄子項，子項開頭寫 `Part of #123` 與適用的 `Blocked by: #456, #789`。查詢時逐項核對前置狀態。

## 領取、回覆與結案

領取時先指派實際執行者。結案前先留言記錄結果、受測版本、去敏證據及剩餘限制，再關閉 Issue。

```sh
repo=kywk/feedback-desk
gh issue edit "$number" --repo "$repo" --add-assignee @me
gh issue comment "$number" --repo "$repo" --body-file "$report"
gh issue close "$number" --repo "$repo"
```

## Wayfinder

母 Issue 使用 `wayfinder:map`，保存 Notes、Decisions so far 與 Fog。子 Issue 按用途使用 `wayfinder:research`、`wayfinder:prototype`、`wayfinder:grilling` 或 `wayfinder:task`。依母 Issue 順序選取第一個未關閉、無指派且無未結前置的子項。先認領再工作，完成後留言、關閉，再把摘要與連結補入母 Issue 的 Decisions so far。
