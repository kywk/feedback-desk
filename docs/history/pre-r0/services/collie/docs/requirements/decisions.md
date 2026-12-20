# 六輪決策索引

各列是已確認的範圍。詳細條件以連結文件為準。C 編號表示首要交付或驗證階段，後續版本見[產品範圍](../../PRODUCT.md)。

| 決策 | 結論 | 實作入口 |
| --- | --- | --- |
| Q1 | 獨立部署與儲存 | [C1](../architecture/overview.md) |
| Q2 | 原單與結案歸來源，流程與收據歸 Collie | [C2](../architecture/data.md) |
| Q3 | 專案上限與逐單授權 | [C5](../../SPEC.md) |
| Q4 | 依政策標示 AI 並直接溝通 | [C4](../../SPEC.md) |
| Q5 | 跨來源獨立工作台 | [C5](../../DESIGN.md) |
| Q6 | PM、RD、QA 經 Corgi 派工，另見 Q20 | [C3](../../../../../../../services/collie/contracts/corgi-integration.md) |
| Q7 | 快速、填寫協助與對話報案 | [C4](../../DESIGN.md) |
| Q8 | 選用去敏的 Feedback SDK | [V1.3](../../DESIGN.md) |
| Q9 | 預設兩輪、每輪三題 | [C4](../../SPEC.md) |
| Q10 | 分眾顯示進度，留言分離 | [C4](../../DESIGN.md) |
| Q11 | 負責人、處理模式、授權分離 | [C5](../workflows/lifecycle.md) |
| Q12 | 私人 AI 協作與回覆草稿 | [C5](../../DESIGN.md) |
| Q13 | 驗證後驗收，失敗沿原單追蹤 | [C8](../workflows/lifecycle.md) |
| Q14 | R0～R4 風險分級 | [C5](../../SPEC.md) |
| Q15 | 五項自評搭配證據完整度 | C3（Git `918c8c4cdfe4c492fcf3a305f498612f5f5a28b7:services/collie/contracts/agent-results/agent-result.schema.json`） |
| Q16 | 隔離的 Coding Agent | [C6](../architecture/overview.md) |
| Q17 | 跨庫任務及獨立交付 | [C7](../architecture/data.md) |
| Q18 | 預設三次、30 分鐘 | [C6](../../SPEC.md) |
| Q19 | 方案核准與程式碼審查分離 | [C5、C7](../../../../../../../services/collie/docs/adr/0003-repair-approval-and-code-review.md) |
| Q20 | 獨立 Reviewer Agent | [C7](../../SPEC.md) |
| Q21 | 四種範本，預設協作 | [C5](../../SPEC.md) |
| Q22 | 共用 Adapter 與分階段接入 | [C2](../../../../../../../services/collie/contracts/ticket-adapter.md) |
| Q23 | 外部來源預設標記觸發 | [C2](ticket-integrations.md) |
| Q24 | 來源識別與必要快照 | [C2](../architecture/data.md) |
| Q25 | 限定對外里程碑與回覆 | [C4、C11](ticket-integrations.md) |
| Q26 | 可設定狀態對應，預設唯讀 | [C11](ticket-integrations.md) |
| Q27 | 指令與欄位優先，原生面板後續擴充 | [C11](ticket-integrations.md) |
| Q28 | 身分對應與角色權限 | [C1、C5](ticket-integrations.md) |
| Q29 | Webhook、輪詢及定期核對 | [C2](../../../../../../../services/collie/contracts/ticket-adapter.md) |
| Q30 | Case 共用修復、各單驗收 | [C2 資料模型、V1.2 互動](ticket-integrations.md) |
| Q31 | 子專案能單獨建置 | [C1](../architecture/overview.md) |
| Q32 | Go、PostgreSQL、Flyway、Vue 3 | [C1、C5](../architecture/overview.md) |
| Q33 | 模組化單體，API 與 Worker 可分開 | [C1](../deployment/topology.md) |
| Q34 | 唯一 AI 入口為 Corgi HTTP API | [C3](../../../../../../../services/collie/contracts/corgi-integration.md) |
| Q35 | 業務專案隔離 Corgi Project | [C3](../architecture/overview.md) |
| Q36 | 角色輸出版本化 | C3（Git `918c8c4cdfe4c492fcf3a305f498612f5f5a28b7:services/collie/contracts/agent-results/agent-result.schema.json`） |
| Q37 | 證據參照、本機與 S3 相容儲存 | [C3、C6](../architecture/overview.md) |
| Q38 | 隔離 Runner 與受控工具 | [C6](../deployment/topology.md) |
| Q39 | 可恢復狀態機 | [C2](../workflows/lifecycle.md) |
| Q40 | 組織隔離、預設單一企業 | [C1](../architecture/data.md) |
| Q41 | 內網工作台與 DMZ 摘要 | [C4、C5](../../DESIGN.md) |
| Q42 | Border Collie，簡稱 Collie | [C0](../../PRODUCT.md) |
| Q43 | 先放 services/collie，穩定後拆出 | [C1、C10](../../PRODUCT.md) |
| Q44 | 開發期直接移除舊執行鏈，只允許 Collie 經 Corgi 派工 | [ADR 0007](../../../../../../../services/collie/docs/adr/0007-clean-baseline.md) |
| Q45 | 各庫只留單一初始版本，不匯入舊工作，維持同版恢復 | [C9](../deployment/clean-install.md) |
| Q46 | 完整重構報案體驗及團隊操作 | [C4、C5、C8](../../DESIGN.md) |
| Q47 | V1 完整閉環，V1.1 實接 Jira | [版本計畫](../../PRODUCT.md) |
| Q48 | 產品、契約、UX、派工文件獨立維護 | [C0](../../../../../../../services/collie/README.md) |
| Q49 | C0～C11 契約優先，多角色分波驗收 | [分波計畫](../tracking/waves.md) |
| Q50 | E01～E20 與真實環境驗收 | [C10、C11](../testing/acceptance.md) |
