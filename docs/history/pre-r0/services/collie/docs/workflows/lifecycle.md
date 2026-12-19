# 工單流程與控制狀態

工作台同時讀取來源工單狀態、Collie 的 phase 與 control。來源結案優先。只有 active 可以執行一般自動工作，其他狀態僅允許必要的查核、取消、清理與經授權的人員操作。

| phase | 進入條件及下一步 |
| --- | --- |
| received | 事件去重後重讀原單，符合接單規則才進 analyzing |
| analyzing | PM 分流，必要時由 RD 讀證據。可答覆或缺資料進 waiting_input，待業務決定或需核准進 waiting_approval，具有效授權且通過修復門檻才進 repairing |
| waiting_input | 記錄等候原因、已送出的問題與輪數。新資料重啟 analyzing，達上限或要求人工時交工程師。已送操作說明可由來源直接確認結案 |
| waiting_approval | 等候決策、草稿或指定版本方案核准。退回調整進 analyzing。只有修復方案通過且再驗授權才能進 repairing |
| repairing | 逐庫隔離修改與測試。首次及後續修正都計入預算。若需重新核准則回 waiting_approval。檢查通過進 reviewing |
| reviewing | 獨立 AI 審查依風險執行，發現問題在預算與授權內回 repairing。實際程式碼走 Git 平台審查，必要交付已確認才進 waiting_deployment |
| waiting_deployment | 核對所有必要元件、環境及版本。不得以推送成功、MR 或 CI 成功代替部署。取得可信部署證據後進 verifying |
| verifying | 由 Whippet 重測，核對版本、覆蓋與最新結果。產品失敗回 analyzing，環境失敗或證據不足阻塞。完整通過才進 waiting_acceptance |
| waiting_acceptance | 顯示驗收卡，仍有問題回 analyzing，保留舊證據。來源確認結案後進 completed |
| completed | 停止派工。合法重開建立新輪，保留前輪紀錄。純巡檢單僅依既有專用政策結案，不套用至客戶單 |

## 異常、介入與恢復

| control | 處理規則 |
| --- | --- |
| paused | 保存檢查點並擋下新動作。交回時重新讀取來源、政策及授權 |
| blocked | 提供可處理的原因、待辦人及恢復條件。補正後重新檢查，不直接執行舊方案 |
| manual_takeover | 立即使舊租約失效、取消任務、保留既有 MR。變更負責人不會解除接手 |
| cancelled | 不接受後續自動寫入。重開或再次委派須有新一輪的明確依據 |
| reconciling | 釐清外部動作及程序回收狀態。保留接手或關閉等停止意圖，核對成功也不能自行解除 |
| active | 按目前有效的階段執行，所有寫入仍須檢查來源與操作權限 |

**範例**　工程師核准 V2 後，報案人補充「只在上傳附件時失敗」。來源修訂更新，V2 不再可寫。先查是否已推送，再以最新證據重建方案。晚到的 V2 成功結果僅留存，不觸發留言、合併或結案。
