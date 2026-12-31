# W0｜工作台設計與開工交接

2026-12-31，基準 b213bd799339e50b90a44b1ae891d40d8c44fd5e。[Issue #1](https://github.com/kywk/airedale/issues/1) 已發布並標記 ready-for-agent。[六批任務](../tasks/workspace-hub.md)與[目前交接](../handoff/current.md)為接手入口。只變更文件及核定稿，未改服務、Web、V1 或機器契約。

- 模擬：核定稿使用合成工作區與人員。先前離線 Chromium 檢視桌面 1440px 及手機 375px，切換、收藏與角色預覽只代表原型。
- 本機：於工作區隔離副本執行 python3 -B scripts/verify-u0.py、python3 -B scripts/verify-s0.py，另核對 W 文件連結、28 則故事、六批、12 組驗收、12 組角色判定、八張 PNG 與三段 Mermaid。git diff --check 檢查格式。
- 正式 Web、API、PostgreSQL、瀏覽器回歸與實站皆待各批開發後驗證。沒有放行結論。

## W1 開工

2026-12-31，以含 W0 的 e23b9ef9996135ac49a1714f975fe3a1dfcee0cf 為起點。W1-F1 負責分組與行為測試，W1-F2 負責檢視與操作。兩者整合後由獨立 W1-QA 驗 WA01～02。後續依 W2～W6 順序凍結契約、整合服務及介面，再逐批驗收。
