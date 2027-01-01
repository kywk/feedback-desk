# Airedale 交付路線圖

## Duke｜桌面整合

[契約 2.0.0](../../contracts/unified/README.md) 已定義 A1～A5，已實作登入前能力查詢。真人授權、責任與決策、討論與事件、成果審閱及受控執行依序待接。實作狀態以[操作清單](../../contracts/unified/duke.tsv)與[交接](handoff/current.md)為準。

## W 系列｜跨工作區工作台

[Issue #1](https://github.com/kywk/airedale/issues/1) · [工作分解](tasks/workspace-hub.md) · [驗收矩陣](acceptance-w.md) · [交接](handoff/current.md)

W0 規格完成。W1 單區雙檢視已整合，WA01、WA02 通過獨立 QA。[W1 獨立 QA](devlog/w1.md)

W2 本人責任的契約、後端與前端已整合至 `feature/workspace-hub`。WA03、WA04 通過獨立 QA，完成卡退件於 `d1bd5f396914a08354aff83581a087ace2bc3b02` 通過複驗。[W2 獨立 QA](devlog/w2.md)

W3 跨區總覽在 `8a6b2d57e355f11c55a4aeaed25230b8690cc990` 通過 WA05、WA06，QA 證據已納入 W4 整合基準。[W3 獨立 QA](devlog/w3.md)

W4 節點健康在 `80d70dc0c832ab0ca6a6050ce48f29548b1a1969` 通過 WA07、WA08，證據已納入 W5 整合基準。正式代理健康觀測待實站證據。[W4 獨立 QA](devlog/w4.md)

W5 工作區角色與對帳通過 WA09、WA10。實庫證據來自 `3ef0805b980150b1621a9907beb6ebe20fa60807`。WA10 的 Web 阻擋區提示在 `09581917c25ebdd32ed1ab47f3040e61248ab9c3` 通過複驗。證據已納入 W6 整合基準。[W5 獨立 QA](devlog/w5.md)

W6 組織矩陣、群組與停用已整合。WA11、WA12 已完成本機及模擬驗收。整合基準 `f9fc666a218edc4380e1ea5a01830d0a1708e7e0`，窄版英文頂欄修正版 `6020712` 通過雙引擎針對性複驗。[Web 與整合驗證](devlog/w6-qa.md) · [實庫與安裝驗證](devlog/w6-db.md)

## AI SDLC

[分工與驗收](tasks/ai-sdlc.md) · [目前交接](handoff/current.md) · [流程圖](../workflows/ai-sdlc.md)

S1～S9 已實作，[分波紀錄](devlog/ai-sdlc.md)列出本機結果與放行缺口。S1～S2 交付隔離契約與完整人工看板，S3～S4 交付流程編輯與人工決策，S5～S7 交付受控派工、停損與跨工作階段記憶，S8～S9 串接工程交付、營運與放行。每波通過獨立驗收後才進下一波。現行 U 系列候選的驗證結果不移作 S 系列證據。

## V1.0 交付路線圖

[目前交接](handoff/current.md) · [決策](../requirements/unified-airedale.md) · [分工卡](tasks/U.md) · [驗收與放行](acceptance-u.md)

| 波次 | 主題 | 前置 | 完成時能驗證 | 案例 |
| --- | --- | --- | --- | --- |
| [U0](tasks/U.md#u0-規格凍結) | 規格凍結 | Q1～Q35 | Q1～Q35、流程、任務、驗收、交接可互相追溯 | 文件驗證 |
| [U1](tasks/U.md#u1-契約與基礎) | 契約與基礎 | U0-QA | 新環境可驗證身分、隔離租戶，十畫面原型可操作 | E01 E06 E12 |
| [U2](tasks/U.md#u2-單一入口) | 單一入口 | U1-QA | 同一身分可切換報案與處理，權限決定可見範圍 | E01 E05 |
| [U3](tasks/U.md#u3-唯一內建來源) | 唯一內建來源 | U2-QA | 不設定 AI 仍可報案、處理、追蹤及驗收 | E01 E04 E11 |
| [U4](tasks/U.md#u4-AI 初判) | AI 初判 | U3-QA | 第一個可操作的 AI 報案閉環，含最低限度人工控制 | E01 E02 E03 E05 E06 E11 E12 |
| [U5](tasks/U.md#u5-人工決策) | 人工決策 | U4-QA | 可跨工單審查、接手與交回 | E05 E06 E08 E12 |
| [U6](tasks/U.md#u6-工程交付) | 工程交付 | U5-QA | 隔離修復到 MR、部署後驗證及人工驗收可追溯 | E07 E08 E12 |
| [U7](tasks/U.md#u7-多來源與知識) | 多來源與知識 | U6-QA | 外部單往返、共用修復及授權檢索 | E04 E09 E10 E12 |
| [U8](tasks/U.md#u8-營運管理) | 營運管理 | U7-QA | 可追溯各項指標、用量、權限與異常 | E03 E05 E09 E11 |
| [U9](tasks/U.md#u9-候選與復原) | 候選與復原 | U8-QA | 同一 SHA 的單一離線包、驗收證據及簽核決議 | E01～E12 |

依賴以卡號為準。U1-01 完成後可平行進行資料、原型與建置。U4 以前不開放正式自動派工。U4 完成可供隔離試用，U9 完整簽核前不宣告正式發行。

## 交付格式

現行工作依[派工與交接](../../.agent-rules/tracking.md)記錄。R 系列任務卡引用的[舊交付格式](../history/pre-u0/roadmap.md#交付格式)僅供查考。

## R0～R13 歷史索引

以下只保留原波次與驗收對照。舊交付條件由 [ADR 0023](../adr/0023-unified-release.md) 取代。

| 批次 | 交付 | 前置 | 驗收 |
| --- | --- | --- | --- |
| [R0](tasks/R0.md) | 規格、架構與契約 | Q1～Q73 已定案 | V01、V02 |
| [R1](tasks/R1.md) | Monorepo 工具鏈 | R0 | V03、V04 |
| [R2](tasks/R2.md) | 三庫、身分與工作區 | R1 | V05、V06 |
| [R3](tasks/R3.md) | Airedale 重寫 | R2 | V07、V08 |
| [R4](tasks/R4.md) | Collie 接單核心與工作台 | R2 | V09、V10 |
| [R5](tasks/R5.md) | Jira、GitLab 與 Receiver | R4 | V11、V12 |
| [R6](tasks/R6.md) | 三種 AI 接入 | R2 | V13、V14 |
| [R7](tasks/R7.md) | PM、RD 工作流程 | R4、R6 | V15、V16 |
| [R8](tasks/R8.md) | Runner、Git 與 Reviewer | R7 | V17、V18 |
| [R9](tasks/R9.md) | Whippet、QA、共用案例與驗收 | R3、R5、R8 | V19、V20 |
| [R10](tasks/R10.md) | 維運與部署 | R9 | V21、V22 |
| [R11](tasks/R11.md) | 全系統驗收與 RC | R10 | V23、V24 |
| [R12](tasks/R12.md) | Collie 現代工作區、看板與安全工具鏈升級 | R11 | V25～V28 |
| [R13](tasks/R13.md) | AI 來源已分五波整合，實站待驗 | R12 | [AI01～AI12](acceptance-r13.md)、V13、V14 |

舊版派工與契約交接見[封存路線圖](../history/pre-u0/roadmap.md)。
