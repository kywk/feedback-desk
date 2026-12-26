# 派工與交接

[派工手冊](../docs/tracking/handoff/dispatch.md)列出跨工作樹及測試去重規則。W、G、C 批次已封存，C3-05 僅保留 V14 實機驗收責任。

PM 依[路線圖](../docs/tracking/roadmap.md)確認依賴、整合分支、完整 SHA、唯一寫入路徑及驗收編號。共用契約先由單一負責人定稿。平行實作以 ~/workspace/worktrees/airedale/ 下獨立工作樹進行，QA 與實作者分離。使用 Herdr 派工先載入 herdr-workflow 及 herdr-core，依實際父終端及當下審批模式執行。

單卡驗收後由 PM 整合，在整合版重驗受影響案例。記錄任務、基準、變動範圍、命令、實測環境、差異、待驗及下一步至 docs/tracking/devlog 和交接。缺外部環境僅阻擋該能力放行。文件中的角色名稱不代表已經啟動代理。
