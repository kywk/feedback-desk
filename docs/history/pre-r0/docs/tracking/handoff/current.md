# Airedale 專案現況與交接｜2026-12-13

**本批本機整合已完成，AI 自動接單尚未開通。** G0～G4 已合回 `main`。C3-05 本機整合已快轉合回 `main`，最後程式提交為 `45a69e8`，交接版本為 `769ab41`。請從 `main` 接續，實機驗收由專案負責人另行執行。

[Collie 接手清單](../../../services/collie/docs/tracking/handoff/current.md) · [本機整合證據](../../../services/collie/docs/tracking/devlog/C3.md#c3-05-預檢與復工) · [受控驗收手冊](../../../../../../services/collie/test/corgi/README.md)

## 現在可以使用的功能

| 範圍 | 現況 | 接手注意事項 |
| --- | --- | --- |
| Airedale | 網頁、CLI、API、MCP 支援人工報案、補件、留言、交接及客戶驗收 | 指派與認領不會觸發自動修復。調整內容改用留言，附件使用 `--attach` |
| Collie | C1、C2 已驗收，C3-01～04 已整合。未綁來源時只開探針 | Agent 只走 Corgi。C4～C11 未派工，不承諾補派，不啟動已退役的輪詢 |
| 安裝與資料 | D1（Git `918c8c4cdfe4c492fcf3a305f498612f5f5a28b7:migrations/0001_init.sql`） 和 [PostgreSQL](../../../../../../services/collie/db/migrations/V1__init.sql) 各一份初始 SQL | 僅支援空庫與同版重啟。錯版時停用並保留現場，既有資料、卷及憑證未清除 |

## 已驗收與待驗範圍

- [最終整合](../devlog/G4.md) 在 `89094b2` 通過 Worker 348 項、CLI 60 項、兩端型別檢查、Go 與契約檢查。另已驗證套件安裝、巡檢權限說明與 Docker 同卷重啟。`52c519f` 僅更新結案文件。
- [兩庫實測](../devlog/G3.md) 確認 D1 空庫、同版重啟及 7 組異常拒絕，PostgreSQL 另驗 11 組故障。資料結構與權限差異見[結案清冊](../../research/clean-baseline.md)。
- [瀏覽器實測](../devlog/G4-browser.md) 涵蓋 Chromium、WebKit 各 375、768、1280px。六組主流程通過。原生選單 Tab 與字首選取通過，分類選單的方向鍵操作尚未在無頭環境確認。
- C3-05 通過型別檢查、Worker 348 項、CLI 60 項、Go 與契約檢查。最後修正取消競態後，隔離 PostgreSQL 和模擬 Gateway 的六個任務生命週期案例通過。沒有部署或呼叫真實模型。

## 下一步與負責人

1. **服務整合開發** 接通受信任的啟動綁定，補上已送件及取消中任務的對帳。範圍與放行條件見 [C3 任務卡](../../../services/collie/docs/tracking/tasks/C3.md)。
2. **Corgi 維運與授權負責人** 確認隔離專案、兩個獲准身分、無人值守核准、四角色發布版本及在線節點。透過受控環境注入設定，交接只記變數名稱與缺項。
3. **專案負責人** 稍後依實機手冊驗收 PM 任務、取消、拒讀及節點回收。服務綁定完成後另驗跨程序復工。QA 待收到去敏證據再核對 E01、E14～E16。
4. **PM** 驗收通過後將整合 SHA 填入 [C4-01](../../../services/collie/docs/tracking/tasks/C4.md)，再接通 Airedale 來源。尚缺實測時維持人工流程。

[安裝與操作](../../../../../../README.md) · [開發期清理紀錄](../clean-baseline.md) · [功能波次](../../../services/collie/docs/tracking/waves.md) · [下一位 PM 提示詞](../../../services/collie/docs/tracking/handoff/next-pm.md)
