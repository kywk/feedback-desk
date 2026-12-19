# 單一版本架構與執行流程

[規格](../requirements/clean-baseline.md) · [來源介面](../../../../../services/collie/contracts/ticket-adapter.md) · [跨服務收據](../../../../../services/collie/contracts/service-boundaries.md) · [生命週期](../../services/collie/docs/workflows/lifecycle.md)

## 服務責任與網路方向

以下為 C10 目標。箭頭表示呼叫端，Collie 主動連入 DMZ。C4 前僅來源端人工流程可用，未設定的依賴不產生工作。

```mermaid
flowchart LR
  U["報案人與團隊"] --> A
  subgraph DMZ["DMZ"]
    A["Airedale · Web / CLI / MCP / API"] --> D[("D1 · 工單與留言")]
    A --> F[("來源附件")]
  end
  subgraph LAN["內網"]
    W["工程師工作台"] --> C["Collie · 授權、流程與收據"]
    C --> P[("PostgreSQL · 工作與事件")]
    C --> E[("受限證據儲存")]
    C --> G["Corgi · PM / RD / Reviewer / QA"]
    C --> R["隔離 Runner"]
  end
  C -->|"受限 API 取件與條件寫入"| A
  R --> Git["GitLab · 分支與 MR"]
  C -->|"查證版本與結果"| Git
  C --> H["Whippet · 重測與 Run"]
```

Airedale 掌管原單、可見性和結案。Collie 不直讀 D1，禁止把來源憑證傳給模型。Runner 只取得核准範圍。GitLab 與部署系統各自確認合併和實際上線版本。Whippet 通過後由來源端請客戶確認，Agent 成功不觸發結案。

## 收件、重試與人工接手

```mermaid
sequenceDiagram
  participant A as Airedale
  participant C as Collie
  participant P as PostgreSQL
  participant G as Corgi
  C->>A: 依綁定範圍與游標讀取事件
  C->>P: 同一交易保存事件、工作與游標
  alt 已收事件或識別相同但內容衝突
    C->>P: 相同事件去重，衝突隔離待查
  else 可處理的新版本
    C->>P: 取得租約並保存操作鍵
    C->>G: 以原操作鍵派工
    opt 回應遺失或程序重啟
      C->>G: 依原身分與操作鍵查回任務
    end
    C->>A: 重讀版本、可見性、接手及結案狀態
    alt 已接手、失權、版本改變或結果未核實
      C->>P: 停寫，記錄原因並依狀態重新評估
    else 租約與授權有效
      C->>A: 帶版本條件與操作鍵寫入
      A-->>C: 來源收據或衝突
      C->>P: 保存收據，未知結果先對帳
    end
  end
```

來源應在寫入當下再次檢查條件，避免重讀後到落筆前被接手。租約過期的執行者不得提交結果。外部結果未知且無法查證時暫停並交人，不換鍵重送。停機期間的補件由同版游標續讀，首次綁定依 [B03](../requirements/clean-baseline.md) 另訂起點。

## 各庫獨立啟動

```mermaid
flowchart TD
  S["部署前唯讀檢查指定庫"] --> Q{"資料庫狀態"}
  Q -->|"空庫"| I["D1 套用 0001 或 Flyway 套用 V1"]
  Q -->|"同版候選"| V["檢查歷史、校驗、物件與權限"]
  Q -->|"未知、舊版或半成品"| X["停止部署並保留現場"]
  I -->|"成功"| V
  I -->|"失敗"| X
  V -->|"失敗"| X
  V -->|"通過"| Y["服務就緒"]
  Y --> B{"Collie 來源與授權已就緒？"}
  B -->|"否"| N["維持待命，來源可人工操作"]
  B -->|"是"| T["按游標續讀，先核對未決收據"]
```

兩庫無共同啟動交易。D1 的 CLI 部署、本機啟動及容器入口共用檢查規則。PostgreSQL 先由部署身分執行 Flyway，再由應用身分核對結構。Collie 檢查失敗時不得領件，若 HTTP 已啟動則 readyz 回 503。失敗環境僅輸出去敏診斷，禁止自動 repair、clean 或回退。
