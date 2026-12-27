# 目前交接

截至 2026-12-27，R12 與 R13 五波已完成本機整合。**V13、V14、V23、V24 與 V1.0 發行簽核仍暫緩。** [RC 決議](../../../docs/tracking/handoff/../release/RC.md)與[逐環境矩陣](../../../docs/tracking/handoff/../release/RC-matrix.md)記錄先前候選版。

## 待驗工作

- 依 [AI01～AI12](../../../docs/tracking/handoff/../acceptance-r13.md) 缺口補受控站台與同版復原演練。Gateway 與工單生命週期分開驗過，尚不能證明同單全鏈路、真實 Git 交付或常駐 Worker 重啟。
- Corgi SIT 由使用者安排。按 [SIT 手冊](../../../docs/tracking/handoff/../../deployment/rudy-sit.md)核對版本、在途任務與模型別名。更換 Gateway 資料庫前先[排空、對帳及重綁](../../../docs/tracking/handoff/../../integrations/corgi.md)。未取得環境、帳號、資料、費用及停止條件授權前不得送件。
- [R12 工作台](../../../docs/tracking/handoff/../devlog/R12.md)的 403、412 使用合成回應。實站對帳須有授權且可對帳的外部原單。

## 版本與證據

- [工作台與查詢回歸](../../../docs/tracking/handoff/../devlog/ui-performance.md)涵蓋兩站合成畫面、隔離 PostgreSQL 與局部效能，未變更發行候選。

- `22cb395` 移除舊派工與紀錄格式。Corgi 僅走 [Rudy](../../../docs/tracking/handoff/../devlog/rudy.md)，外部 A2A 與代管模型沿用原入口。先前 `b6a56aa` 的隔離 Gateway 合成驗收及 `bb64b7c` 的獨立驗收不涵蓋這次移除。
- [PostgreSQL 回歸](../../../docs/tracking/handoff/../devlog/collie-pg.md)涵蓋代管派工、備援、租戶隔離與審查歷史。`0f51ad8` 已通過獨立驗收，後續另補工具及儲存庫授權回歸。
- [R13 本機候選](../../../docs/tracking/handoff/../devlog/R13.md)為 Airedale `a612d659`、Corgi `87243496`，離線包在 `~/workspace/tests/airedale/r13/pm/release/`，未部署或推送。後續跨庫複驗與 Rudy 變更未納入該包。

[任務與相依](../../../docs/tracking/handoff/../roadmap.md) · [PM 接手](../../../docs/tracking/handoff/next-pm.md) · [驗收標準](../../../docs/tracking/handoff/../../requirements/acceptance.md)
