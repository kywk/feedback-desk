# 系統邊界與資料流

> R 系列回歸參考。整併版先讀[U 系列基準](unified.md)，雙站、服務命名、獨立交付與預設觸發方式以新決策為準。

[產品規格](../requirements/product.md) · [目錄](monorepo.md) · [ER 圖](domain-model.md) · [資料字典](database.md) · [部署與復原](storage-operations.md)

## 服務與信任邊界

箭頭表示呼叫方向。來源可直送或經 DMZ 中繼。獨立部署 Collie 時，直接報案由內建來源持有原單。

```mermaid
flowchart TB
    J["Jira / GitLab Issues"]
    subgraph DMZ["可獨立部署的 DMZ 元件"]
        U["報案網站 / CLI / MCP"] --> A["Airedale API"]
        A --> AD[("Airedale DB")]
        A --> S["附件桶"]
        R["Receiver"] --> RD[("Receiver DB")]
    end
    J -->|外部 Webhook| R
    subgraph LAN["內網"]
        UI["工作台 / Collie CLI / 通用報案"] --> C["Collie API"]
        C --> DB[("Collie DB")]
        SC["Scheduler"] --> DB
        W["Worker"] --> DB
        W --> O["受限證據與產物桶"]
        W --> L["代管 Runtime"]
        W --> X["隔離 Runner"]
        B["外部 MCP / Bridge"] --> C
    end
    J -->|允許直送時| C
    W -->|主動取件及確認| R
    W -->|查證及回寫| A
    W -->|查證及回寫| J
    L --> G["LLM Gateway"]
    W --> EXT["核准的外部 A2A"]
    W --> CG["Rudy → Corgi A2A"]
    X --> Git["Git 平台"]
    W --> Q["Whippet"]
```

Airedale 可單獨提供人工處理。Collie 無須安裝 Airedale 也可接入 Jira、GitLab 及通用 API。Receiver 只保存驗證後的待取通知。Agent 接入不授予後端資料庫或跨工作區的存取權。

## 收件到回覆

```mermaid
sequenceDiagram
    participant S as 來源
    participant I as 接收端
    participant C as Collie
    participant D as Collie DB
    participant A as AI 來源
    S->>I: 新單或修訂通知
    I->>I: 驗證連線並持久化
    I-->>S: 已收件
    C->>I: 讀取待辦或內部接收紀錄
    C->>S: 查最新修訂與可見性
    C->>D: 交易寫入事件、版本與符合規則的工作
    C->>I: 提交後確認，重送沿用事件鍵
    opt AI 已啟用且符合政策
        C->>A: 限定版本與範圍的任務
        A-->>C: 結果與證據
        C->>S: 重驗原單與權限
        alt 仍有效且允許回覆
            C->>D: 寫入操作鍵與待送紀錄
            C->>S: 發送核准內容
            S-->>C: 操作收據
            C->>D: 保存收據並推進進度
        else 已關閉、接手或過期
            C->>D: 封鎖舊寫入並留存查核紀錄
        end
    end
```

內建來源直接在 Collie 交易內完成收件。只收通知而無法查驗最新版本或可見性時，列為待對帳，不能依未驗證的本文派修。回應遺失按原操作查回，無法確認時保留待處理原因與負責人。

## 誰決定下一步

| 決策 | 唯一負責者 | 失敗處置 |
| --- | --- | --- |
| 原文可見性與正式結案 | 來源工單系統 | 停止外送及過期工作 |
| 分析觸發、授權與有效版本 | Collie | 顯示等待原因，保留人工處理 |
| 建議、證據與變更內容 | 獲派角色 | 輸出不完整先補證，不能提升授權 |
| 合併與部署 | Git 平台及部署負責人 | 保留 MR 和目標版本，待外部確認 |
| 驗證與最終驗收 | Whippet 或受權工程師、報案人 | 比較前次成果後沿原單再分析 |
