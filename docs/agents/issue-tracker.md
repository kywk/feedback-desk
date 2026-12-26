# Issue Tracker — GitHub

使用 [kywk/feedback-desk 的 GitHub Issues](https://github.com/kywk/feedback-desk/issues) 管理已發布的規格、需求、任務、相依關係及實際派工狀態。[本機追蹤文件](../tracking/roadmap.md)保留開發計畫、任務卡、驗收證據與交接紀錄。兩邊以任務 ID 和 Issue 編號交叉引用。

使用 `gh`，每次操作都明確指定 `kywk/feedback-desk`（origin）。禁止向 upstream 發布。每次工作階段首次建立 Issue 前，執行 `gh repo view kywk/feedback-desk --json nameWithOwner,hasIssuesEnabled` 核對目的地。

## 處理順序

- 需求用 Issue 追蹤，PR 用於審查。查詢時讀本文、標籤、指派與留言。取得發布授權後先查重，再依[分類表](triage-labels.md)標記。
- 用原生子議題拆工作、阻擋關係排先後，所有前置關閉才開工。無原生關聯時，母 Issue 列子項，子項註明 `Part of #123` 與適用的 `Blocked by: #456`。
- 領取時指派執行者。結案前留言記錄結果、受測版本、去敏證據與限制。

## Wayfinder

母 Issue 使用 `wayfinder:map`，保存 Notes、Decisions so far 與 Fog。子 Issue 按用途使用 `wayfinder:research`、`wayfinder:prototype`、`wayfinder:grilling` 或 `wayfinder:task`。依母 Issue 順序選取第一個未關閉、無指派且無未結前置的子項。先認領再工作，完成後留言、關閉，再把摘要與連結補入母 Issue 的 Decisions so far。
