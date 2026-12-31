# AI SDLC 流程與競態

[系統架構與交易](../architecture/ai-sdlc.md) · [需求](../requirements/ai-sdlc.md) · [驗收案例 D01～D13](../tracking/tasks/ai-sdlc.md)

## 一張開發單的路徑

以下用 D04、D11 的情境示範。方框各自對應單一責任列表，菱形由程式處理，不占看板欄位。發布時另驗所有 AI 列都有人工替代與例外出口。圖中只展開 DBA 求助。

```mermaid
flowchart TD
  Input([內建或外部來源]) --> Interview[AI 訪談與需求摘要]
  Interview --> Confirm[人工確認需求]
  Confirm --> Plan[AI 架構與拆單提案]
  Plan --> Review[人工確認架構與範圍]
  Review --> Fork{建立同輪工作項目}
  Fork --> FE[AI 前端]
  Fork --> DB[AI 資料庫]
  Fork --> Dep{後端等待資料庫成果}
  DB -->|已驗證| Dep
  DB -->|求助且已回收| Help[人工釐清]
  Help -->|重評後新造訪| DB
  Dep --> BE[AI 後端]
  FE --> Join{本輪必要成果齊備}
  BE --> Join
  DB --> Join
  Join --> Test[AI 整合測試與收證]
  Test --> Merge[人工審查與合併]
  Merge --> SIT[AI 核對各庫 SIT 證據]
  SIT --> UAT[人工核准 UAT]
  UAT --> Check{UAT 驗證通過}
  Check --> Release[人工正式交付]
  Release --> Accept[人工驗收]
  Accept -->|通過| Close([由來源結案])
  Accept -->|退回| Rework[人工確認修正範圍]
  Rework -->|新輪次只重建受影響項目| Fork
```

前端依核准契約開工，後端卡先顯示等待相依。DBA 求助時前端可繼續。若釐清改動共用契約，依成果引用重新計算失效範圍。全部完成模式逐一核對必要成員，任一完成模式以第一次符合條件者鎖定匯合。兩者都須按群組與輪次去重。剩餘工作依策略停止或獨立完成，不得再推進同一匯合。缺證時保留等待原因，退修達限轉人工。

純人工路徑可縮為受理、人工處理、人工驗收、來源結案。關閉 AI 時，在途執行先封鎖、停止及對帳，再走已發布的人工替代。必要成果、獨立審查與來源驗收不變。

## 正式派工的關鍵路徑

```mermaid
sequenceDiagram
  participant C as 候選目錄
  participant W as Airedale Worker
  participant D as 主庫
  participant A as 受信執行端
  C->>A: 背景探索或訂閱狀態
  A-->>C: 能力、綁定版本及有效期
  W->>C: 依工作區與綁定讀取候選
  opt 必要資訊過期
    C->>A: 合併同鍵刷新並限制等待時間
    A-->>C: 指定候選狀態
  end
  C-->>W: 有效候選或不可用原因
  W->>D: 重驗授權、輸入、技能、預算及競爭認領
  alt 取得唯一執行權
    D-->>W: 同交易建立嘗試、容量預留、稽核與待送事件
    W->>A: 送前重驗後以同一嘗試識別請求受理
    alt 收到受理收據
      A-->>W: 外部工作識別與受理版本
      W->>D: 核對並記錄執行中
    else 結果不明
      W->>D: 保留預留並封鎖重派
      W->>A: 查回原請求與副作用
    end
  else 未取得執行權
    D-->>W: 已被領取、排隊或交人工處理
  end
```

每次派工透過有效的外部狀態和受理確認可用性。目錄不能保證受理。Push 與 Pull 共用認領交易，Pull 以受信領件端的確認完成握手。網路等待不持有資料庫鎖。若送前撤權且能證明未送出，取消預留並留痕。可能已送出即按結果不明處理。無查詢能力的端點轉人工查核。D07 分別量測快取命中、冷啟、單端故障與突發認領。

## 心跳、求助與停損

```mermaid
stateDiagram-v2
  [*] --> Running: 已受理
  Running --> Running: 有效心跳只續租
  Running --> Warning: 無進展 10 分鐘
  Warning --> Running: 收到新進展且仍有效
  Running --> Probe: 連失 3 次心跳
  Warning --> Probe: 連失 3 次心跳
  Probe --> Running: 查明執行中且仍有效並有進展
  Probe --> Warning: 租約有效但已達警告
  Probe --> Verify: 查明完成
  Running --> Verify: 回報完成
  Warning --> Verify: 回報完成
  Running --> Fence: 求助或達停損條件
  Warning --> Fence: 求助或達停損條件
  Probe --> Fence: 不明或逾期
  Verify --> Advanced: 版本與成果通過且已回收
  Verify --> Fence: 驗證失敗或停止狀態不明
  Fence --> Pending: 保留交接並請求停止
  Pending --> Pending: 缺停止證據只准查核
  Pending --> Route: 已核銷副作用並釋放容量
  Route --> Human: 依例外路徑轉人工
  Route --> Queue: 符合有限重試或退修條件
  Human --> Queue: 明確交回或解答後重新驗權
  Human --> [*]: 終止或人工完成
  Queue --> [*]: 另建新嘗試
  Advanced --> [*]
```

開發預設每 30 秒心跳。查證時若租約仍有效且未達警告，可回原監測狀態。所有狀態以伺服器持久期限為準，查證、重啟與重複事件不延長期限。無進展 20 分鐘、單次 60 分鐘、同錯 3 次或耗盡預算即停損轉人工。暫時錯誤最多自動重試 2 次。過期租約的完成證據只供對帳，不能提交成果。停止中卡片留在原列顯示原因，決策中心只提供查核。人工等待另計，永不自動通過。整套監控不呼叫模型。

## 交接與失效

```mermaid
flowchart LR
  Rules[五層規範與庫內指引] --> Check{授權與版本檢查}
  Skill[節點技能] --> Check
  Input[需求與前階段成果] --> Check
  Memory[已核准記憶] --> Check
  Check -->|衝突或必要內容放不下| Human[人工裁決]
  Check -->|通過| Manifest[本次輸入清單與預算]
  Manifest --> Run[執行紀錄]
  Run --> Output[成果版本與引用]
  Run --> Handoff[結構化交接]
  Handoff -->|新工作階段重新檢查| Check
  Output --> Proposal[記憶提案]
  Proposal -->|人工核准| Memory
```

交接保留目標、已做與未做、最後可信檢查點、檔案與提交、證據、阻礙及下一步。重啟先查外部收據，再依仍可讀的引用重建。撤權時依來源反查成果、交接、記憶與票決，先阻擋讀寫、外送及派工，再更新投影。歷史版本保留稽核識別，不經授權不回傳內容。
