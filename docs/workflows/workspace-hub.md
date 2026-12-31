# W 系列架構與流程圖

[設計](../architecture/workspace-hub.md) · [角色判定](../architecture/workspace-rbac.md) · [驗收](../tracking/acceptance-w.md)

## 服務與信任邊界

```mermaid
flowchart LR
  Web[Web 外殼與個人工作台] --> API[公開 API 與人員工作階段]
  API --> Org[組織範圍檢查]
  Org --> Hub[本人總覽與收藏]
  Org --> Matrix[組織管理員矩陣及名冊]
  API --> Bound[單一作用中工作區]
  Bound --> Members[工作區管理員成員異動]
  Bound --> Board[流程看板與決策]
  Hub --> Scope[逐區會員及來源與逐庫授權]
  Board --> Scope
  Scope --> Duties[本人責任投影]
  Scope --> Monitor[另驗監控權與節點綁定]
  Matrix --> ACL[(主庫成員及角色)]
  Members --> ACL
  Members --> Audit[(異動收據及稽核)]
  Duties --> Data[(原單及造訪與決策)]
  Monitor --> Runs[(實例和預留與排隊)]
```

矩陣只查名冊。總覽不得以組織管理權查工作資料。所有主庫路徑在同一服務內，依租戶範圍使用列級安全。

## 由總覽進入單卡

```mermaid
sequenceDiagram
  actor U as 工程師
  participant W as Web
  participant A as 公開 API
  participant D as 主庫
  W->>A: 請求選定組織的本人摘要
  loop 每個有效工作區
    A->>D: 重設區域範圍並核對可見性和責任
    D-->>A: 可見列與計數
  end
  A-->>W: 同快照總數及排序後的一頁
  U->>W: 選擇待辦
  W->>W: 確認放棄草稿後清空舊內容並換世代
  opt 跨工作區
    W->>A: 讀工作階段後以強版本切區
    A->>D: 重驗會員並原子換證
    A-->>W: 新憑證
  end
  W->>A: 重驗身分及目標工作區並讀最新詳情
  alt 同世代且仍可處理
    A-->>W: 目前造訪與可用動作
    W-->>U: 顯示詳情
  else 失權或目標已變
    W->>W: 丟棄舊結果並重讀授權入口
  end
```

若連點切區，換證必須依序完成，畫面只顯示最後選擇。換證結果不明且無法恢復合法憑證時重新登入。

## 角色變更與撤權

```mermaid
flowchart TD
  A[選人員與工作區] --> B{有該範圍管理權}
  B -->|否| R[禁止異動]
  B -->|是| C[重讀單筆與強 ETag]
  C --> D[顯示差異及權杖與待辦影響]
  D -->|取消| E[不寫入]
  D -->|確認| F[同交易鎖範圍並重驗主體及目標]
  F --> G{冪等鍵與請求一致}
  G -->|已完成且仍有權| H[回原收據]
  G -->|不同內容| R
  G -->|新操作| I{強版本與管理員下限均通過}
  I -->|否| J[回滾並重讀差異]
  I -->|是| K[替換角色或停用及撤銷舊權杖]
  K --> L[寫稽核及收據並提交]
  L --> M[清舊內容並重驗導覽與待辦]
  L -->|回應遺失| N[鎖住送出並核對收據與現況]
  N -->|已證實| M
  N -->|不明| O[保留待對帳]
```
