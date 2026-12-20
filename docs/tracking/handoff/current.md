# 目前交接｜V1.0 重新設計

**[R11](../devlog/R11.md) 完成第四輪隔離驗收及缺陷修正，暫緩 V1.0 簽核。** 保留 feature/airedale-v1。取得受控實站授權後，在預定發行版補齊 V23、V24，再決定是否合回 main。

- main 起點 6bb783b，整合分支 feature/airedale-v1。R2 程式候選 303db5bf209555358fbeb62d6393e4d1bd9fc078。其後補工作區校驗碼、驗收案例及交接。新工作一律以當前整合頭為準。
- [本機三庫](../../../deploy/r2/README.md)只支援空庫初始化及同版復工。Collie 憑證處理程序有獨立角色，早期 R2 測試庫不可沿用。保留隔離卷、私有復工狀態及故障證據。Docker 動態埠可能於重啟後改變，先重新查詢連線資訊。
- R11 最終程式版 3c59ef3fbc7c25e89c76796430125b00c6881c5e。第四輪驗收候選 7655c1cc386743587ada2c8439af23f7ab659ceb，修正後複驗另列。詳見 [RC 決議](../release/RC.md) 及[逐環境矩陣](../release/RC-matrix.md)。
- GitHub 目的地為公開的 kywk/feedback-desk。26 張功能票草案須依 to-tickets 確認後才可發布，不能直接套用 T 編號當作遠端 Issue ID。先查重及核對使用者最新指示。
- 從[文件入口](../../README.md)讀取產品規格、[契約](../../../contracts/README.md)和[驗收矩陣](../acceptance-matrix.md)。開工先核對[R0 核查紀錄](../devlog/R0.md)與 Git 工作區，未驗情境不得沿用舊版通過證據。
- 舊 C3-05 不阻擋 R1，未完成的 Corgi 授權、回收、取消及復原轉入 V14。未核准實機環境不發送任務。舊交接、測試與計畫見[歷史封存](../../history/README.md)。
