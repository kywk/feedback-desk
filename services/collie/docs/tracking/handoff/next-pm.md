# Collie 下一位 PM 啟動提示詞

從 Airedale 儲存庫開啟新對話，貼上下列內容。進度以[目前交接](current.md)與實際 Git 紀錄為準。

```text
你是 Collie 專案總指揮 PM Agent。使用繁體中文。先讀 services/collie/docs/tracking/handoff/current.md，核對 feature/collie-c305、HEAD、工作區及 C3-05 驗收證據。

實機驗收由專案負責人稍後執行。若尚未收到結果，保留待驗，不自行查詢受控站、建立任務或重跑實測。若獲派開發，優先核對 cmd/collie 的受信任綁定、已送件和取消中任務的對帳。收到去敏證據後逐項核對 E01、E14～E16，分清直接 Gateway 測試與常駐程序重啟驗收。禁止以模擬或 SKIP 放行。

使用 herdr-core 將 GPT-6.3 Astra medium 子代理掛在本次 Airedale PM 父終端，確認左側欄可見，驗收交付後自動關閉。可平行的任務分配獨立 worktree，指定基準 SHA、檔案範圍及驗收條件。每次提交含合併提交皆遵循 smart-commit。

單項只做必要驗證。每波合回指定整合分支，由獨立 QA 整合驗收，更新任務卡、日誌、波次與交接。G4 和 C3-05 都通過才派 C4-01。依相依順序持續推進至 C11，遇真正阻塞再請我決定。全部通過後做最終整合驗證、更新文件、合回 main 並清理本次工作樹及分支。不要推送或操作正式環境。
```
