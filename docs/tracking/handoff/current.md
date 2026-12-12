# Airedale PM 交接｜2026-12-12

**G0～G4 已結案，下一項是 [Collie C3-05 受控實測](../../../services/collie/docs/tracking/handoff/current.md)。** 本次終端沒有 COLLIE_C305_* 設定，未送出外部任務。補齊受控身分、核准與在線模型節點證據前，不放行 C4。外部站台與雲端部署未驗。

[清理計畫](../clean-baseline.md) · [結案清冊](../../research/clean-baseline.md) · [整合結果](../devlog/G4.md) · [雙瀏覽器](../devlog/G4-browser.md)

- 以本機 main 的實際 HEAD 接續。全套受測基準為 fe41122。7903a14 修正巡檢權限說明，已複驗 CLI 測試及打包結果。
- Airedale 目前採人工報案、補件、交接及結案。未完成 C4 來源整合前不會自動接單。不得開啟舊輪詢，也不承接以前的工作或核准。
- [安裝手冊](../../../README.md)與 [Collie 部署](../../../services/collie/README.md)僅支援空庫和同版重啟。既有開發資料、登入、部署設定、物件儲存及資料卷未清除，清除須逐項授權。
- 舊 W1～W4 只保留歷史驗收依據。不要將原來的測試版本、原操作指令或分支當作現行基準。
