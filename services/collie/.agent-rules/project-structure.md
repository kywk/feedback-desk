# 專案結構

[主規範](../AGENTS.md)

根目錄 PRODUCT.md 定義範圍、SPEC.md 定義行為、DESIGN.md 定義互動、GLOSSARY.md 定義詞彙。contracts/ 管理 API、事件和角色輸出，其他文件以連結引用。

```text
./
├── .agent-rules/
│   ├── project-structure.md  # 文件分工與目錄位置
│   ├── tech-stack.md  # 服務、資料庫、工具與部署版本
│   ├── tracking.md  # 主責、相依、基準版本與紀錄
│   └── verification.md  # 驗收條件、測試證據與限制
├── docs/
│   ├── adr/  # 架構決策
│   ├── architecture/  # 服務與資料架構
│   ├── deployment/  # 部署拓撲
│   ├── guides/  # 開工與操作指南
│   ├── migration/  # 切換與回復
│   ├── requirements/  # 需求與決策
│   ├── research/  # 整合現況與待驗假設
│   ├── testing/  # 驗收矩陣
│   ├── tracking/  # 專案追蹤主目錄（日誌、交接）
│   │   ├── devlog/  # 開發與驗證紀錄
│   │   ├── handoff/  # 目前狀態與接續事項
│   │   └── tasks/  # 分波派工卡
│   ├── ux/  # 操作原型
│   └── workflows/  # 處理流程
└── AGENTS.md  # 主規範與細則索引
```

上圖列出規範與文件目錄。實作目錄依各波任務新增，首版入口及後續異動須同步至 README.md。
