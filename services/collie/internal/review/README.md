# T21 獨立審查

依 [R8 1.0.0](../../../../contracts/agents/R8.md)。可信 worker 領 review 租約，在交易外取得最新 Evidence 及封存差異、報告原始位元組。每庫建立 Reviewer，於同一 RLS 交易呼叫 Verify。內部重新執行 T20 CheckReview，核對整組人工核准、來源、工作區、基底及租約。權限變更也必須有人工核准。

- R6 派送前限制唯讀輸入。requirement_ref 使用 ticket version ID，diff_refs 與 verification_refs 各帶該次 T20 封存物件 ID，不附其他證據、工具、指令或知識庫。僅採納 R6 Apply 已驗證並記錄的最終收據。
- Authorize 必須在交易內依即時政策查驗審查權限、外送範圍與工作階段隔離，解析跨來源的實際作者和審查者身分、必要檢查清單。不可從模型回覆推定。無法確認即回錯。R1 僅於未派審且政策明許時呼叫 Skip，SkipReason 用去敏政策依據。
- Verify 成功只代表該庫審查通過。R6 無發現嚴重度，任何發現均阻擋。ErrManual 表示已寫入原判定及轉人工事件，呼叫端應一併保存交接並停止交付。其他錯誤回滾並依 T20 Stop 處理。跨庫須全組放行，仍須遵守 Git 平台規範。
- 在 services/collie 執行 `unset GOROOT; go test ./internal/review`。單元測試使用合成收據與交易替身。派送、授權轉接、物件讀取、跨庫排程及 Git 由呼叫端整合。
