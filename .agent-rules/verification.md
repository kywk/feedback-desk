# 驗證

R0 從根目錄執行 python3 scripts/verify-r0.py、node contracts/verify.cjs 及 git diff --check。R1 起依[矩陣](../docs/tracking/acceptance-matrix.md)與[完成標準](../docs/requirements/acceptance.md)驗證。每張卡驗受影響範圍，每波另驗整合契約與主流程。跳過、替身、本機、受控實機須分列。

先執行 `unset GOROOT`。前端、CLI 與共用套件用 `make build-<套件目錄名>`，Go 依 [Makefile](../Makefile) 指定目標，如 `make build-collie-management`。跨專案修改檢查 make check-boundaries 及 make check-generated。整合用 make verify。精簡重複測試時，記錄仍覆蓋相同行為的案例，保留權限、資料隔離、重試與已知缺陷的回歸。

新畫面依[介面回歸](../docs/requirements/acceptance.md#介面回歸)驗收。維護舊畫面另遵循[原有細則](../docs/history/pre-r0/ui-rules.md)，包括正式列與參考列一致、草稿隔離及共用附件互動。退役檢查涵蓋程式入口、設定、產物、CLI 和容器，歷史說明與拒絕測試分開列示。

R10 依[發行白名單](../deploy/v1/layout.json)核對同版產物、映像與啟動設定。`make build` 也建置未列入發行的 collie-bridge-api，不能用來判定發行範圍。[V21、V22](../docs/tracking/tasks/R10.md) 須用全新隔離資源及合成資料另驗，文件與建置檢查不計入部署驗收。
