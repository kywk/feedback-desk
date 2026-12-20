# 目前交接｜V1.0 重新設計

**[R2](../devlog/R2.md) 完成本機 V05、V06。下一組為 [R3](../tasks/R3.md) T06、[R4](../tasks/R4.md) T09、[R6](../tasks/R6.md) T14。** 依[派工手冊](dispatch.md)及[功能票](tickets.md)取同一個已整合的 feature 完整 SHA，先固定來源、接單及調度契約。檢查現有工作樹與 Herdr 子終端，勿重派。

- main 起點 6bb783b，整合分支 feature/airedale-v1。R2 程式候選 303db5bf209555358fbeb62d6393e4d1bd9fc078。其後補工作區校驗碼、驗收案例及交接。新工作一律以當前整合頭為準。
- [本機三庫](../../../deploy/r2/README.md)只支援空庫初始化及同版復工。Collie 憑證處理程序有獨立角色，早期 R2 測試庫不可沿用。保留隔離卷、私有復工狀態及故障證據。Docker 動態埠可能於重啟後改變，先重新查詢連線資訊。
- Collie 管理 API 與網站登入已接通。OIDC、唯讀來源及外部秘密管理使用合成服務或版本檔，未取得實機證據。原單、接單、工作台、AI 與兩套 CLI 的完整業務功能仍待後續各波。現行 Worker、D1、R2 資料與憑證均保留。
- GitHub 目的地為公開的 kywk/feedback-desk。26 張功能票草案須依 to-tickets 確認後才可發布，不能直接套用 T 編號當作遠端 Issue ID。先查重及核對使用者最新指示。
- 從[文件入口](../../README.md)讀取產品規格、[契約](../../../contracts/README.md)和[驗收矩陣](../acceptance-matrix.md)。開工先核對[R0 核查紀錄](../devlog/R0.md)與 Git 工作區，未驗情境不得沿用舊版通過證據。
- 舊 C3-05 不阻擋 R1，未完成的 Corgi 授權、回收、取消及復原轉入 V14。未核准實機環境不發送任務。舊交接、測試與計畫見[歷史封存](../../history/README.md)。
