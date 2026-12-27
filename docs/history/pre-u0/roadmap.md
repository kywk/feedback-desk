# V1.0 交付路線圖

[產品範圍](../../../docs/tracking/../requirements/product.md) · [Q1～Q73](../../../docs/tracking/../requirements/workspace-refactor.md) · [ADR 0019](../../../docs/tracking/../adr/0019-release-boundaries.md) · [驗收矩陣](../../../docs/tracking/acceptance-matrix.md) · [目前交接](../../../docs/tracking/handoff/current.md)

最新進度見 [R13 工程紀錄](../../../docs/tracking/devlog/R13.md) 與[交接](../../../docs/tracking/handoff/current.md)。R2～R11 已整合至 `main`，R12 完成本機整合。T26 的完整同版驗收及實站證據仍待補齊，詳見 [RC 決議](../../../docs/tracking/release/RC.md)。Airedale 與 Collie 共用儲存庫，各自建置與部署。依 Q65，V1.0 包含 Q1～Q63 的功能，Q64～Q73 規範交付與驗收。

| 批次 | 交付 | 前置 | 驗收 |
| --- | --- | --- | --- |
| [R0](../../../docs/tracking/tasks/R0.md) | 規格、架構與契約 | Q1～Q73 已定案 | V01、V02 |
| [R1](../../../docs/tracking/tasks/R1.md) | Monorepo 工具鏈 | R0 | V03、V04 |
| [R2](../../../docs/tracking/tasks/R2.md) | 三庫、身分與工作區 | R1 | V05、V06 |
| [R3](../../../docs/tracking/tasks/R3.md) | Airedale 重寫 | R2 | V07、V08 |
| [R4](../../../docs/tracking/tasks/R4.md) | Collie 接單核心與工作台 | R2 | V09、V10 |
| [R5](../../../docs/tracking/tasks/R5.md) | Jira、GitLab 與 Receiver | R4 | V11、V12 |
| [R6](../../../docs/tracking/tasks/R6.md) | 三種 AI 接入 | R2 | V13、V14 |
| [R7](../../../docs/tracking/tasks/R7.md) | PM、RD 工作流程 | R4、R6 | V15、V16 |
| [R8](../../../docs/tracking/tasks/R8.md) | Runner、Git 與 Reviewer | R7 | V17、V18 |
| [R9](../../../docs/tracking/tasks/R9.md) | Whippet、QA、共用案例與驗收 | R3、R5、R8 | V19、V20 |
| [R10](../../../docs/tracking/tasks/R10.md) | 維運與部署 | R9 | V21、V22 |
| [R11](../../../docs/tracking/tasks/R11.md) | 全系統驗收與 RC | R10 | V23、V24 |
| [R12](../../../docs/tracking/tasks/R12.md) | Collie 現代工作區、看板與安全工具鏈升級 | R11 | V25～V28 |
| [R13](../../../docs/tracking/tasks/R13.md) | AI 來源已分五波整合，實站待驗 | R12 | [AI01～AI12](../../../docs/tracking/acceptance-r13.md)、V13、V14 |

## 放行與平行派工

```mermaid
flowchart TD
    R0["R0 規格與契約"] --> R1["R1 工具鏈"] --> R2["R2 三庫、身分與工作區"]
    R2 --> R3["R3 Airedale"]
    R2 --> R4["R4 Collie"]
    R2 --> R6["R6 AI 接入"]
    R4 --> R5["R5 Jira、GitLab 與中繼"]
    R4 --> R7["R7 分析與決策"]
    R6 --> R7
    R7 --> R8["R8 修復與審查"]
    R8 --> R9["R9 部署後驗證與驗收"]
    R3 --> R9
    R5 --> R9
    R9 --> R10["R10 維運與復原"] --> R11["R11 獨立驗收"] --> R12["R12 現代工作區與安全升級"] --> R13["R13 AI 服務整合"]
```

### 跨批契約交接

每批開始前由該批 PM 擔任唯一契約整合人，先依[管理及產品操作表](../../../docs/tracking/../../contracts/README.md)補齊該批 OpenAPI 欄位、正反例及錯誤，再交 R1 用戶端負責人重新產生套件並固定版本。共用契約變更依序合入，禁止平行覆寫。R3 與 R4 可先用同一組來源樣本各自驗證，兩邊可用時再測真實串接。R6 的外部 Agent 測試可先使用合成工作，正式報案觸發由 R7 接通。

- R2 完成後 R3、R4、R6 平行。R5 接 R4，R7 取 R4 與 R6 的共用調度能力，接續 R8。R9 收斂 R3、R5、R8，之後依序進入 R10、R11。
- Q70 將 C3-05 剩餘實機驗證移至 R6 的 V14。缺 Corgi 環境只阻擋該整合簽核。其他模組可採已驗來源與契約替身繼續。未驗項目一路列入 R11，完整 V1.0 不得提前簽核。
- PM 先記錄整合分支與完整 SHA，鎖定契約、測試案例及寫入清單。每張子卡指定一位具名負責人，使用 `~/workspace/worktrees/airedale/` 下不同工作樹。只有相依已齊且路徑不重疊的子卡可並行。
- 共享契約、用戶端、各庫 V1、鎖檔與根建置設定各由原責任人單獨更新。需跨範圍時先由 PM 切出具名相依卡並固定版本。功能開發者同步維護範圍內測試與說明。後批接手同一路徑前須先交接。
- 開發者自測後由 PM 組裝候選版本。獨立 QA 在乾淨工作樹複驗，保留失敗案例，通過後由 PM 整合並更新交接。只在明確授權的隔離環境執行外部動作。

## 交付格式

依[驗收標準](../../../docs/tracking/../requirements/acceptance.md)回報子卡、寫入人、基準與受測完整 SHA、契約版本、實際檔案、環境、命令、預期與觀察、證據位置、未驗風險及解除條件。QA 按驗收編號分列契約、模擬、本機整合、受控實機，記錄失敗與複驗版本。PM 維護 `docs/tracking/devlog/R批次號.md` 及交接。敏感輸入只留去敏摘要與識別碼。
