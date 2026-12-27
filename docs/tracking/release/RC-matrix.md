# R11 T26 RC4 · 去敏逐環境驗收矩陣

> 本頁保留舊雙站歷史。單站整合請查 [U9 候選](U-candidate.md)及[驗收對照](U-matrix.md)。

受測候選 `7655c1cc386743587ada2c8439af23f7ab659ceb` · RC ID `sha256:354254cdb12116cd9241b6dfbe66f3370592febf63a77ece84b3fe91b0120069` · manifest SHA-256 `d4bd9f4202feae1ca0b73bc0208c6262e2346a88a961b3464a5f503891c4eef4`。

本輪實收並核對 16 份同 SHA 報告（含 V12 及 V22 來源補驗）。全部 121 環境 PASS 67、FAIL 4、SKIP 0、BLOCKED 50。授權環境各自保留。
同 SHA 原始碼、同 manifest 發行、本機實庫與合成替身按實際入口認列。兩站 Web 六格均為實際瀏覽器及合成 API，全部 Web 產物摘要與 RC 相同。
所有 authorized 環境均缺本輪授權，表中逐列記必要站台及證據。實際外部在途副作用另屬授權實站／V23。V22 本機驗收涵蓋受控備份、復原及合成未結收據。

| 驗收 | 環境 | 狀態 | 實測版本及類型 | 去敏觀察、未驗原因與責任 | 報告識別 |
| --- | --- | --- | --- | --- | --- |
| V01 | contract | PASS | 同 SHA 契約、同 manifest 核對 | 73 決策、47 stories、12 批、45 任務、24 案例、924 路徑、13 Mermaid。 | r11-rc4-root |
| V02 | contract | PASS | 同 SHA 契約、同 manifest 核對 | 129 operation、1664 本地參照、R8 35 反例、四角色、三庫獨立審閱。 | r11-rc4-root |
| V03 | local | PASS | 同 SHA 原始碼整庫建置／同 manifest 另建相符 | 24 種獨立 targets，32 檔整庫，其他產物摘要不漂移。 | r11-rc4-root |
| V04 | contract | PASS | 同 SHA 契約／生成碼 | 兩份 API createTicket 變更使舊碼過期、重生及再檢通過。 | r11-rc4-root |
| V04 | local | PASS | 同 SHA 工作區建置邊界 | make generate/check-generated/check-boundaries 與 Git diff check 通過，跨私有匯入被拒。 | r11-rc4-root |
| V05 | local | PASS | 同 manifest 真三庫／dbprobe | 三庫新裝同卷 3/3、固定埠 1/1、真 SCRAM 21/21、故障副本 12/12。其他 PG 版本與單獨改 checksum 未驗。 | r11-rc4-core、r11-rc4-v05 |
| V06 | local | PASS | 同 SHA 真 PG＋新 Vault fixture | management 10/10、identity 2/2、vault 2/2。角色、成員、範本、撤權及輪替。 | r11-rc4-core |
| V06 | synthetic | PASS | 同 SHA IdP/連線替身及 Web 單測 | OIDC issuer/subject、PKCE/nonce/audience、一次回呼、同名異人、撤銷與越區拒絕。 | r11-rc4-core |
| V06 | local-chromium-375 | PASS | 同 RC Web、實際瀏覽器＋合成 API | Session／合成OIDC、撤權清畫面與角色隔離。 | r11-rc4-web |
| V06 | local-chromium-768 | PASS | 同 RC Web、實際瀏覽器＋合成 API | Session／合成OIDC、撤權清畫面與角色隔離。 | r11-rc4-web |
| V06 | local-chromium-1280 | PASS | 同 RC Web、實際瀏覽器＋合成 API | Session／合成OIDC、撤權清畫面與角色隔離。 | r11-rc4-web |
| V06 | local-webkit-375 | PASS | 同 RC Web、實際瀏覽器＋合成 API | Session／合成OIDC、撤權清畫面與角色隔離。 | r11-rc4-web |
| V06 | local-webkit-768 | PASS | 同 RC Web、實際瀏覽器＋合成 API | Session／合成OIDC、撤權清畫面與角色隔離。 | r11-rc4-web |
| V06 | local-webkit-1280 | PASS | 同 RC Web、實際瀏覽器＋合成 API | Session／合成OIDC、撤權清畫面與角色隔離。 | r11-rc4-web |
| V06 | authorized-oidc | BLOCKED | 授權不足 | R2/V06：受控 OIDC 供應者、身分及回呼測試。 | 待驗 |
| V06 | authorized-vault | BLOCKED | 授權不足 | R2/V06：受控外部 Vault、輪替及外部秘密版本對帳。 | 待驗 |
| V07 | local | PASS | 同 SHA 真 PG/MinIO。契約/V1 同 RC | API 1881/1881、S3 28/28、TestV07 1/1。人工報案、草稿、撤權、強 ETag、收回附件與驗收。 | r11-rc4-api、r11-rc4-core |
| V07 | local-chromium-375 | PASS | 同 RC Web、實際瀏覽器＋合成 API | 報案、附件與燈箱、草稿/留言隔離、焦點及驗收，正向實檔。 | r11-rc4-web |
| V07 | local-chromium-768 | PASS | 同 RC Web、實際瀏覽器＋合成 API | 報案、附件與燈箱、草稿/留言隔離、焦點及驗收，正向實檔。 | r11-rc4-web |
| V07 | local-chromium-1280 | PASS | 同 RC Web、實際瀏覽器＋合成 API | 報案、附件與燈箱、草稿/留言隔離、焦點及驗收，正向實檔。 | r11-rc4-web |
| V07 | local-webkit-375 | PASS | 同 RC Web、實際瀏覽器＋合成 API | 報案、附件與燈箱、草稿/留言隔離、焦點及驗收，正向實檔。 | r11-rc4-web |
| V07 | local-webkit-768 | PASS | 同 RC Web、實際瀏覽器＋合成 API | 報案、附件與燈箱、草稿/留言隔離、焦點及驗收，正向實檔。 | r11-rc4-web |
| V07 | local-webkit-1280 | PASS | 同 RC Web、實際瀏覽器＋合成 API | 報案、附件與燈箱、草稿/留言隔離、焦點及驗收，正向實檔。 | r11-rc4-web |
| V07 | authorized-s3 | BLOCKED | 授權不足 | R3/V07：受控外部 S3、物件權限及附件／備份證據。 | 待驗 |
| V08 | local | PASS | 同 SHA 真 API/CLI/MCP。CLI bytes 同 RC | 根 e2e-r3、API/CLI/巡檢/MCP 463/463、撤權與退役入口通過。互動 TTY 及 CLI 附件逐項操作未獨立重跑。附件 API 已驗。 | r11-rc4-api、r11-rc4-core、r11-rc4-root |
| V08 | authorized-mcp | BLOCKED | 授權不足 | R3/V08：受控實際 MCP 身分、領件／工具及拒權證據。 | 待驗 |
| V09 | local | PASS | 同 manifest 正式 Collie-only＋TLS 替身 | 雙入口無 AI 人工、接手／結案隱藏補件、內建接手仍送 202。正常 POST 1，封鎖四組 0。弱 tag 首筆 503、完整複驗404，原因未定位。 | r11-add-v09 |
| V09 | synthetic | PASS | 同 SHA 真 PG＋來源替身。正式 Worker 同 RC | TestFreshV09 1/1、workbench10/10、補件元件2/2。來源重播及四個封鎖 POST=0。 | r11-add-v09、r11-rc4-core |
| V09 | local-chromium-375 | PASS | 同 RC Web、實際瀏覽器＋合成 API | 無AI操作、強ETag與外部接手隱藏補件／內建仍送，舊表單無寫入。 | r11-rc4-web |
| V09 | local-chromium-768 | PASS | 同 RC Web、實際瀏覽器＋合成 API | 無AI操作、強ETag與外部接手隱藏補件／內建仍送，舊表單無寫入。 | r11-rc4-web |
| V09 | local-chromium-1280 | PASS | 同 RC Web、實際瀏覽器＋合成 API | 無AI操作、強ETag與外部接手隱藏補件／內建仍送，舊表單無寫入。 另真服務工作台接手/關單回歸。 | r11-add-v09、r11-rc4-web |
| V09 | local-webkit-375 | PASS | 同 RC Web、實際瀏覽器＋合成 API | 無AI操作、強ETag與外部接手隱藏補件／內建仍送，舊表單無寫入。 | r11-rc4-web |
| V09 | local-webkit-768 | PASS | 同 RC Web、實際瀏覽器＋合成 API | 無AI操作、強ETag與外部接手隱藏補件／內建仍送，舊表單無寫入。 | r11-rc4-web |
| V09 | local-webkit-1280 | PASS | 同 RC Web、實際瀏覽器＋合成 API | 無AI操作、強ETag與外部接手隱藏補件／內建仍送，舊表單無寫入。 | r11-rc4-web |
| V10 | local | PASS | 同 SHA／同 manifest 正式 RC 真實雙 Worker | 10/10。真正截斷 202 後新 PID 原鍵原文原強 ETag 查回唯一收據，未知 503 持續待對帳。3 容器停機、1 卷保留。 | r11-rc4-v10 |
| V10 | synthetic | PASS | 同 SHA 真 PG／來源替身 | TestFreshWorker、TestDelegatedRead、TestCommentPrecondition 3/3。 | r11-rc4-core |
| V11 | synthetic | PASS | 同 SHA 四站合成 TLS 來源及實庫 | 四原生站 Webhook/輪詢/混合、重播去重、偽造拒絕及 ACK。Airedale 綁定實際預選未直接驗。 | r11-rc4-ai、r11-rc4-core |
| V11 | local | PASS | 同 manifest 真 DMZ/native＋來源替身 | DMZ 29/29、native 48/48。兩單重讀及逐筆 ACK 唯一，撤權第三筆 pending 無 ACK。反向連線拒絕。 | r11-rc4-ai、r11-rc4-scope |
| V11 | authorized-jira-cloud | BLOCKED | 授權不足 | R5/V11：Jira Cloud 受控測試站、專案、三模式與原單收據。 | 待驗 |
| V11 | authorized-jira-dc | BLOCKED | 授權不足 | R5/V11：Jira Data Center 受控測試站、專案、三模式與原單收據。 | 待驗 |
| V11 | authorized-gitlab-com | BLOCKED | 授權不足 | R5/V11：GitLab.com 受控測試專案、原單或 MR 及收據。 | 待驗 |
| V11 | authorized-gitlab-self | BLOCKED | 授權不足 | R5/V11：GitLab Self-Managed 受控測試專案、原單或 MR 及收據。 | 待驗 |
| V12 | synthetic | FAIL | 同 manifest 正式 native／管理 API＋TLS、Vue 替身 | 正式 native 86＋32防重、逐欄收據通過。Airedale 明示 automatic API200，新增預選入口缺失，原版FAIL。3c59ef3修正版另列。 | r11-rc4-ai、r11-rc4-v12 |
| V12 | authorized-jira-cloud | BLOCKED | 授權不足 | R5/V12：Jira Cloud 受控測試站、專案、三模式與原單收據。 | 待驗 |
| V12 | authorized-jira-dc | BLOCKED | 授權不足 | R5/V12：Jira Data Center 受控測試站、專案、三模式與原單收據。 | 待驗 |
| V12 | authorized-gitlab-com | BLOCKED | 授權不足 | R5/V12：GitLab.com 受控測試專案、原單或 MR 及收據。 | 待驗 |
| V12 | authorized-gitlab-self | BLOCKED | 授權不足 | R5/V12：GitLab Self-Managed 受控測試專案、原單或 MR 及收據。 | 待驗 |
| V13 | synthetic | PASS | 同 SHA 兩模型協定、MCP/Bridge/Corgi 替身 | 共用四角色、MCP配對/逾期、Bridge續租、預算工具限制、未知拒換來源。 | r11-rc4-ai |
| V13 | local | PASS | 同 SHA PG/direct-V1。同 RC scoped worker | 四角色共用契約、配對／領件／續租/撤權。scoped 實際 Bridge heartbeat 200 且 lastSeenRecorded。 | r11-rc4-ai、r11-rc4-scope |
| V13 | authorized-chat_completions | BLOCKED | 授權不足 | R6/V13：受控真實 Chat Completions 提供者、用量與收據。 | 待驗 |
| V13 | authorized-responses | BLOCKED | 授權不足 | R6/V13：受控真實 Responses 提供者、用量與收據。 | 待驗 |
| V13 | authorized-mcp | BLOCKED | 授權不足 | R6/V13：受控實際 MCP 身分、領件／工具及拒權證據。 | 待驗 |
| V13 | authorized-bridge | BLOCKED | 授權不足 | R6/V13：受控真實 Bridge 執行節點、領件、停止及重啟收據。 | 待驗 |
| V13 | authorized-corgi | BLOCKED | 授權不足 | R6/V13：Corgi A2A 實機、建案／探索／撤權／取消／回收／復原收據（V14 承接 C3-05）。 | 待驗 |
| V14 | synthetic | PASS | 同 SHA 合成 Corgi A2A/journal | Corgi 8 節點。查回、拒重送、越權/假收據、Stop/Release 與晚到拒絕。真節點至 PG 持久復工待實站授權。 | r11-rc4-ai |
| V14 | authorized-corgi | BLOCKED | 授權不足 | R6/V14：Corgi A2A 實機、建案／探索／撤權／取消／回收／復原收據（V14 承接 C3-05）。 | 待驗 |
| V15 | synthetic | PASS | 同 SHA 代管及來源替身／對話 | 兩輪各三題，送達收據去重，人工／接手停止、補件封鎖舊工作。 | r11-rc4-ai |
| V15 | local | PASS | 同 SHA 本機 PG／Flyway API 與 direct-V1 分析 | R7 api2、analysis9、conversation3。人工、補件阻止舊工作。 | r11-rc4-ai |
| V16 | synthetic | PASS | 同 SHA 本機政策／合成輸入 | policy TestV16 27 節點。4/5、7/8、含零、缺證、風險決策及選庫正反例。 | r11-rc4-ai |
| V16 | local | PASS | 同 SHA Flyway 實庫 repository/TestT19、政策 direct-V1 | 雙庫原子核准與否決、202/412、409、撤權403、基底漂移/舊政策412。 | r11-rc4-ai |
| V16 | local-chromium-375 | PASS | 同 RC Web、實際瀏覽器＋合成 API | 五項評分、核准/退回、角色拒權、焦點與Esc。 | r11-rc4-web |
| V16 | local-chromium-768 | PASS | 同 RC Web、實際瀏覽器＋合成 API | 五項評分、核准/退回、角色拒權、焦點與Esc。 | r11-rc4-web |
| V16 | local-chromium-1280 | PASS | 同 RC Web、實際瀏覽器＋合成 API | 五項評分、核准/退回、角色拒權、焦點與Esc。 | r11-rc4-web |
| V16 | local-webkit-375 | PASS | 同 RC Web、實際瀏覽器＋合成 API | 五項評分、核准/退回、角色拒權、焦點與Esc。 | r11-rc4-web |
| V16 | local-webkit-768 | PASS | 同 RC Web、實際瀏覽器＋合成 API | 五項評分、核准/退回、角色拒權、焦點與Esc。 | r11-rc4-web |
| V16 | local-webkit-1280 | PASS | 同 RC Web、實際瀏覽器＋合成 API | 五項評分、核准/退回、角色拒權、焦點與Esc。 | r11-rc4-web |
| V16 | authorized-git | BLOCKED | 授權不足 | R7/V16：受控真實程式庫、授權範圍與 Git 修改／MR 對帳。 | 待驗 |
| V17 | local | FAIL | 同 SHA 真 Runner/PG 租約 | 高負載回收初驗 FAIL。空閒同版 Runner4/4、Adapter5/5、race各4/4、lease2 PASS。原壓力條件待另證，9175849另驗。 | r11-qa-fix |
| V17 | synthetic | PASS | 同 SHA 原實庫 fixture／Runner 合成負例 | fixpg repair 10 pass，期限、14 拒跑、Adapter 合成拒跑等通過。 | r11-qa-fix |
| V18 | synthetic | FAIL | 同 SHA 合成 Git TLS／實庫故障注入 | 合成失聯情境重現同一40P01，獨立 unresolved 後過、review再敗。原版FAIL。 | r11-qa-fix |
| V18 | local | FAIL | 同 SHA 真 PG／本機 Git TLS | 真 PG disconnect 兩次 40P01（原 all seed 與獨立 review）。9175849另版修復。保留本版FAIL。 | r11-qa-fix |
| V18 | authorized-gitlab-com | BLOCKED | 授權不足 | R8/V18：GitLab.com 受控測試專案、原單或 MR 及收據。 | 待驗 |
| V18 | authorized-gitlab-self | BLOCKED | 授權不足 | R8/V18：GitLab Self-Managed 受控測試專案、原單或 MR 及收據。 | 待驗 |
| V19 | synthetic | PASS | 同 SHA 真 PG／合成 Whippet、Bridge、部署證明 | 原 TestV19 6 pass、trace 6 pass、原 QAKey 真管理入口續查。Whippet TLS 26。 | r11-qa-fix |
| V19 | local-manual | PASS | 同 SHA 真本機 management HTTP／collie-attest、合成部署觀測 | 真人工 A/B 各兩庫 deployment proof、獨立 manual proof、邀驗 worker 各 exit0，內建留言各 1。 | r11-qa-fix |
| V19 | authorized-whippet | BLOCKED | 授權不足 | R9/V19：受控 Whippet 已發布測試、實際部署版本、Run 與產物收據。 | 待驗 |
| V19 | authorized-model | BLOCKED | 授權不足 | R9/V19：受控真實模型與資料外送政策授權及驗證收據。 | 待驗 |
| V19 | authorized-airedale | BLOCKED | 授權不足 | R9/V19：受控 Airedale 來源站及跨系統原單、驗收收據。 | 待驗 |
| V19 | authorized-jira-cloud | BLOCKED | 授權不足 | R9/V19：Jira Cloud 受控測試站、專案、三模式與原單收據。 | 待驗 |
| V19 | authorized-jira-dc | BLOCKED | 授權不足 | R9/V19：Jira Data Center 受控測試站、專案、三模式與原單收據。 | 待驗 |
| V19 | authorized-gitlab-com | BLOCKED | 授權不足 | R9/V19：GitLab.com 受控測試專案、原單或 MR 及收據。 | 待驗 |
| V19 | authorized-gitlab-self | BLOCKED | 授權不足 | R9/V19：GitLab Self-Managed 受控測試專案、原單或 MR 及收據。 | 待驗 |
| V19 | local-chromium-375 | PASS | 同 RC Web、實際瀏覽器＋合成 API | 部署/人工驗證/合成Whippet、邀驗閘門、借證及快照拒絕。 | r11-rc4-web |
| V19 | local-chromium-768 | PASS | 同 RC Web、實際瀏覽器＋合成 API | 部署/人工驗證/合成Whippet、邀驗閘門、借證及快照拒絕。 | r11-rc4-web |
| V19 | local-chromium-1280 | PASS | 同 RC Web、實際瀏覽器＋合成 API | 部署/人工驗證/合成Whippet、邀驗閘門、借證及快照拒絕。 | r11-rc4-web |
| V19 | local-webkit-375 | PASS | 同 RC Web、實際瀏覽器＋合成 API | 部署/人工驗證/合成Whippet、邀驗閘門、借證及快照拒絕。 | r11-rc4-web |
| V19 | local-webkit-768 | PASS | 同 RC Web、實際瀏覽器＋合成 API | 部署/人工驗證/合成Whippet、邀驗閘門、借證及快照拒絕。 | r11-rc4-web |
| V19 | local-webkit-1280 | PASS | 同 RC Web、實際瀏覽器＋合成 API | 部署/人工驗證/合成Whippet、邀驗閘門、借證及快照拒絕。 | r11-rc4-web |
| V20 | synthetic | PASS | 同 SHA 合成來源/回收確認及真 PG | TestV20、Composition四路、共用案例 UI通過。unresolved 前置種子40P01，獨立重跑通過，V18保留阻擋。 | r11-qa-fix、r11-rc4-web |
| V20 | local | PASS | 同 SHA 真本機 case-reclaim CLI／實庫，來源與舊回收確認合成 | builtin、external reopen、external unresolved 三路真 case-reclaim CLI exit0。精確 job/event 1、1、0。 | r11-qa-fix |
| V20 | authorized-airedale | BLOCKED | 授權不足 | R9/V20：受控 Airedale 來源站及跨系統原單、驗收收據。 | 待驗 |
| V20 | authorized-jira-cloud | BLOCKED | 授權不足 | R9/V20：Jira Cloud 受控測試站、專案、三模式與原單收據。 | 待驗 |
| V20 | authorized-jira-dc | BLOCKED | 授權不足 | R9/V20：Jira Data Center 受控測試站、專案、三模式與原單收據。 | 待驗 |
| V20 | authorized-gitlab-com | BLOCKED | 授權不足 | R9/V20：GitLab.com 受控測試專案、原單或 MR 及收據。 | 待驗 |
| V20 | authorized-gitlab-self | BLOCKED | 授權不足 | R9/V20：GitLab Self-Managed 受控測試專案、原單或 MR 及收據。 | 待驗 |
| V21 | local-airedale | PASS | 同 SHA／同 manifest 正式 RC 基礎部署 | airedale 35/35。1 新庫，空庫／同卷復工／錯版拒啟。 | r11-rc4-ops |
| V21 | local-collie | PASS | 同 SHA／同 manifest 正式 RC 基礎部署 | collie 35/35。1 新庫，空庫／同卷復工／錯版拒啟。 | r11-rc4-ops |
| V21 | local-dmz | PASS | 同 SHA／同 manifest 正式 RC 基礎部署 | dmz 12/12。2 新庫，空庫／同卷復工／錯版拒啟。 | r11-rc4-ops |
| V21 | local-all | PASS | 同 SHA／同 manifest 正式 RC 基礎部署 | all 15/15。3 新庫，空庫／同卷復工／錯版拒啟。 | r11-rc4-ops |
| V21 | synthetic | PASS | 同 manifest 正式服務＋合成來源/Agent | scoped68、DMZ29、metrics20、native48，共165/165。心跳、Prometheus、來源/ACK及拒權，帳號與DR稽核。OTel deferred及實際任務成本未驗。 | r11-rc4-ai、r11-rc4-dr、r11-rc4-ops、r11-rc4-scope |
| V22 | local | PASS | 同 manifest 真三庫三桶 DR／兩端查回與受控復工 | DR283/283、來源端340/340、三站保存3/3、三桶71/71、物件3/3。輪替/附件、兩端 review、兩組獨立單端 resume、原鍵防重及合成在途拒復工。 | r11-rc4-dr、r11-rc4-ret、r11-rc4-source |
| V22 | synthetic | PASS | 同 SHA／同 manifest 合成秘密、附件、復原負例及瀏覽器 | 復原/維運/配置31/31、TLS附件34/34、隔離DR負例42/42、保存UI六格。本機合成在途真 lease 未ACK，假未派送／終態均拒。 | r11-rc4-dr、r11-rc4-ret、r11-rc4-source、r11-rc4-web |
| V22 | authorized-s3 | BLOCKED | 授權不足 | R10/V22：受控外部 S3、物件權限及附件／備份證據。 | 待驗 |
| V22 | authorized-vault | BLOCKED | 授權不足 | R10/V22：受控外部 Vault、輪替及外部秘密版本對帳。 | 待驗 |
| V23 | local | BLOCKED | 同 SHA／同 manifest，本機分段整合 | 四根命令、獨立人工、來源續查、DMZ/Agent、四部署及兩端 DR 分項通過。R11-QA V01～V22 前置未齊（V12、V17、V18 FAIL及授權阻擋）。缺同案跨來源/三接入的取消、修復、雙庫MR、部署、邀驗送達與再分析連續時間線。 | r11-add-v09、r11-rc4-api、r11-rc4-core、r11-rc4-dr、r11-rc4-root、r11-rc4-scope、r11-rc4-source、r11-rc4-v10 |
| V23 | synthetic | BLOCKED | 同 SHA 實庫/來源與AI替身分段 | R5～R7、V19/20分項及V12逐欄Worker通過。V12預選缺口、V17首敗、V18兩次40P01保留。R11-QA 前置未通過，完整跨來源×三接入與修復/驗收串案尚缺。 | r11-qa-fix、r11-rc4-ai、r11-rc4-v12 |
| V23 | authorized-jira-cloud | BLOCKED | 授權不足 | R11/V23：Jira Cloud 受控測試站、專案、三模式與原單收據。 | 待驗 |
| V23 | authorized-jira-dc | BLOCKED | 授權不足 | R11/V23：Jira Data Center 受控測試站、專案、三模式與原單收據。 | 待驗 |
| V23 | authorized-gitlab-com | BLOCKED | 授權不足 | R11/V23：GitLab.com 受控測試專案、原單或 MR 及收據。 | 待驗 |
| V23 | authorized-gitlab-self | BLOCKED | 授權不足 | R11/V23：GitLab Self-Managed 受控測試專案、原單或 MR 及收據。 | 待驗 |
| V23 | authorized-chat_completions | BLOCKED | 授權不足 | R11/V23：受控真實 Chat Completions 提供者、用量與收據。 | 待驗 |
| V23 | authorized-responses | BLOCKED | 授權不足 | R11/V23：受控真實 Responses 提供者、用量與收據。 | 待驗 |
| V23 | authorized-mcp | BLOCKED | 授權不足 | R11/V23：受控實際 MCP 身分、領件／工具及拒權證據。 | 待驗 |
| V23 | authorized-bridge | BLOCKED | 授權不足 | R11/V23：受控真實 Bridge 執行節點、領件、停止及重啟收據。 | 待驗 |
| V23 | authorized-corgi | BLOCKED | 授權不足 | R11/V23：Corgi A2A 實機、建案／探索／撤權／取消／回收／復原收據（V14 承接 C3-05）。 | 待驗 |
| V23 | authorized-whippet | BLOCKED | 授權不足 | R11/V23：受控 Whippet 已發布測試、實際部署版本、Run 與產物收據。 | 待驗 |
| V23 | authorized-api | BLOCKED | 授權不足 | R11/V23：受控外部 API 呼叫端、授權原單與端到端收據。 | 待驗 |
| V23 | authorized-airedale | BLOCKED | 授權不足 | R11/V23：受控 Airedale 來源站及跨系統原單、驗收收據。 | 待驗 |
| V24 | local | PASS | 同 manifest 正式四 profiles／異地 DR 與來源查回 | 四組空庫、重啟及錯版拒絕97/97、scope165/165、隔離復原283/283、來源端340/340。本機兩端 review 與各獨立單端復工、在途拒絕。 | r11-rc4-dr、r11-rc4-ops、r11-rc4-source |
| V24 | contract | PASS | 同 SHA／同 manifest | 正式發行、RC 凍結／verify 及依賴退役掃描通過。19 產物、66 檔、7 映像、15 Go binary，工具自測與 CLI、手冊回歸通過。 | r11-rc4-freeze |
| V24 | authorized-corgi | BLOCKED | 授權不足 | R11/V24：Corgi A2A 實機、建案／探索／撤權／取消／回收／復原收據（V14 承接 C3-05）。 | 待驗 |

## 跨列前置

- V23 BLOCKED。V01～V22 前置未全通過 V06 BLOCKED、V07 BLOCKED、V08 BLOCKED、V11 BLOCKED、V12 FAIL、V13 BLOCKED、V14 BLOCKED、V16 BLOCKED、V17 FAIL、V18 FAIL、V19 BLOCKED、V20 BLOCKED、V22 BLOCKED。
- V24 BLOCKED。前置未全通過 V06 BLOCKED、V07 BLOCKED、V08 BLOCKED、V11 BLOCKED、V12 FAIL、V13 BLOCKED、V14 BLOCKED、V16 BLOCKED、V17 FAIL、V18 FAIL、V19 BLOCKED、V20 BLOCKED、V22 BLOCKED、V23 BLOCKED。

## 報告摘要識別

| 報告 ID | 範圍 | 實測產品 | manifest 對照 | 原報告 SHA-256 | 核對結果 |
| --- | --- | --- | --- | --- | --- |
| r11-add-v09 | V09.local 修正版 no-AI 雙入口、接手/關單 | 同 SHA | 發行部分同凍結 manifest | `b2ed325bd5f6c1998140ac5538c3e27962321eac30c5541fe8090ae2fc35e9a0` | header 同 SHA／同 manifest。15 證據檔 SHA-256 全相符，最初本索引讀取基準資料夾誤判後依清單位置重驗通過。release images/contracts/file count 相符，停機 0、無錯。僅認列本次修正版，保留同版弱 tag 首回 503 與複驗 404。 |
| r11-qa-fix | V17～V20 原 fixpg、Runner、真 case/QA 續查 | 同 SHA | 同 SHA／未宣稱整包 | `0cef47f88ddc2c6c3e6b39121a705aa0e27b396e55f31b90f5401b6fdae5ba00` | 報告及 6 個選取證據另計摘要。兩次獨立 PG server log 明示 deadlock，未採其他 SHA 結果。同版 Runner/lease 首敗與待空閒重驗分列。 更新報告追加同 SHA 空閒 live/lease，2 入口 exit0、4 Runner Reclaimed=true、Adapter5/5、取消/逾時各4、lease complete/stopped、前後空集。原報告摘要 fa234d56b7888a3ce72d62edd53c1c6ebb212724e03dd437cbece78c9eb90671 保留。 |
| r11-rc4-ai | V11～V16 aipg、來源／AI／政策、DMZ | 同 SHA | 發行部分同凍結 manifest | `5098180b7160c817c11826cb4e59a66e29d1dadf8827ba82410919bb0ad4daf1` | 219 份 committed 輸入 SHA 與本候選一致。42 命令之 84 stdout/stderr 摘要逐一相符。DMZ 66 檔發行 manifest、images、契約版本與本 RC 相符。 |
| r11-rc4-api | V07、V08 本機 API／CLI／MCP | 同 SHA | 同 SHA／未宣稱整包 | `ab37590192e03bc009061d480a05430ec4b62bd54a2d52d6095640ad379da1fd` | 7 份 report／選取證據 SHA-256 與提供清單相符。OpenAPI、V1、DB manifest、layout、CLI 單檔與凍結包相符。API 為獨立同 SHA 主機建置，未執行 Linux RC binary。 |
| r11-rc4-core | V05～V10 corepg 與必要單測 | 同 SHA | 同 SHA／未宣稱整包 | `29a8ce0de45e75277f0fc6778a88d46b4795ae394e7e1f55b4e07a4e54a7cbcc` | 12 份輸入 SHA-256 與本候選 clone 相符。summary、11 組 exits、資源摘要及補驗計數重核，27 core + 47 單測無跳過。選取證據重新計算摘要。 |
| r11-rc4-dr | V22/V24 受控 all 異地隔離復原 | 同 SHA | 發行部分同凍結 manifest | `e2cac80a2169971a01c5800be20a72e7fe10c0aae88a59676b8fdef4ac208b86` | 本版 release-verified 66 檔摘要逐一與凍結包相同。final-integrity 全檔再次相符，241及42摘要零失敗、各階段 exit0。新 replay attempt 建立時間落於本輪，4 run 資源27容器停止、20卷32網路。 |
| r11-rc4-freeze | V24.contract RC 發行與主索引 | 同 SHA | 發行部分同凍結 manifest | `124082ab09d9327d50c5cb2d589917d15ddaf251b5240dd0829dc004db1cc0b3` | 正式 release、rc.mjs freeze/verify、逐檔與工具自測，本輪 66 檔、19 產物 |
| r11-rc4-ops | V21 四組基礎部署與維運 | 同 SHA | 發行部分同凍結 manifest | `167fa3ccd04716c8e9dadbad7687df8da4447a5a1f6a22c5e7426d6f06016f99` | 150 索引檔 SHA-256/bytes 全相符，97 PASS、coverageErrors 空。發行 manifest、image IDs、契約與本 RC 完全一致。 |
| r11-rc4-ret | V22 保存、附件與復原單測 | 同 SHA | 同 SHA／未宣稱整包 | `d55396a332c4842636a12b3a3b63065eab94d1f11ec4b0cc59198ea17a01358f` | 7 份報告及主要證據 SHA-256 相符。記錄同 SHA、逐檔 Git blob、各測例退出碼 0。實庫/本機真 S3 與合成 TLS 分列。 |
| r11-rc4-root | V01～V04、V08、四根命令與同版發行 | 同 SHA | 發行部分同凍結 manifest | `0e2091011bf5ec6618a79c769ad1652707581ec50b9b41ad392c6b090de34ca4` | 55 個提供的證據 SHA-256 全相符。原 6 個已 PASS 單列 accept.inspect 全通過、index RC/plan 相同。獨立 rc.json 位元組與本次主凍結完全相同。 |
| r11-rc4-scope | V21/V23 scoped、DMZ、metrics、正式 native | 同 SHA | 發行部分同凍結 manifest | `b04e818f85d00584d9e30cc1e49029564456f6154739d585058ff46ccb033075` | 52 份證據摘要全相符，case-results 165 checks，4 run 狀態停機、卷13、網路23。同 manifest、66 檔及契約版本確認。 |
| r11-rc4-source | V22.local 來源端 backup review/resume 與在途負例 | 同 SHA | 發行部分同凍結 manifest | `ad3470b4691d4e0be1501c8b2fb741ec7fe9de3c01df01bbbe9cf3457cdd35e7` | qa-summary 同 SHA/manifest、1來源0目的、新合成副作用2/實際外送0。assertions 索引340 筆，發行66摘要與本 RC 相同，選取證據重算摘要。 |
| r11-rc4-v05 | V05.local 三庫新裝／同卷／故障副本 | 同 SHA | 發行部分同凍結 manifest | `aae3db9f1a4e597ecd0ea557c8848aafcf3857df12a9224a52452de5061dfd08` | 原單列 accept.inspect PASS。15 個 report 列出的證據 SHA-256 全相符。同版 manifest，三庫及 12 獨立故障副本、固定埠、資源終檢。 |
| r11-rc4-v10 | V10.local 同版正式雙 Worker 及續查 | 同 SHA | 發行部分同凍結 manifest | `774f64d954dd23c16c594fe0ebe8363e06828a609169ba0c34064be3ae318905` | 由本版 accept.inspect 獨立驗單列 PASS。41 索引檔逐一 SHA-256。release before/after 相同，manifest、契約、映像與 5 受測 binary 摘要同凍結 RC。 |
| r11-rc4-v12 | V12.synthetic 正式 native 逐欄回寫與 Airedale 預選補驗 | 同 SHA | 發行部分同凍結 manifest | `67a5a2bab9cfd256655c8850e10150eb9513a2c7edc0cb5980df61ae0f5795cd` | 同 SHA 及 manifest，報告所列 native write 執行檔摘要與凍結 bin/collie-native 一致。qa-summary 實測86、12 recorded、70 denied、4 reconciling、16+16防重、Airedale預選missing。選取證據重算摘要。 |
| r11-rc4-web | V06/V07/V09/V16/V19 全六格 Web。V20/V22 附加 | 同 SHA | 同 SHA／未宣稱整包 | `04355df41a16f926d17970a2b9e9f4bb7b5f3e086eb0aed6848bab91a9c2e605` | 522 份證據 SHA-256 全部相符。兩站全部 6 個 web 產物逐 bytes 摘要與凍結 RC 相符。正式 UI 有合成 API，沒有實站收據。主機與 Linux 下載證據分列。 |

實站、未驗及 PM 放行決議依本輪驗收契約，替身證據保留其實測分類。

## 本版缺陷與另版補驗

- 7655c1c 的 V12 正式 native 逐欄回寫與32次防重通過，但 Airedale 新增來源缺 automatic 預選入口，原版 V12.synthetic FAIL。
- 7655c1c 的 V18 在 fixpg all 的 unresolved 前置 disconnect 種子及獨立 review 各發生一次 SQLSTATE 40P01。兩次 PG 日誌皆有 ticket/work item 互鎖。獨立 unresolved 後續成功，獨立 review 再次失敗，保留本候選 FAIL。
- 7655c1c 的 V17 真 Runner 初驗 timeout/cancel 回收未確認，進一步 Adapter 與 lease 拒絕。原始故障保留。依 PM 指示，兩版於 Docker 空閒時獨立重驗 Runner4/4、Adapter5/5、停止競態各4/4、lease2 父子 PASS，兩次入口均 exit0，前後 Runner 集合皆空。本版原高負載未明回收 FAIL 保留。
- PM 確認本次 7655c1c RC ID 與 manifest SHA-256 相符。

### 9175849 另版補驗（獨立，不計入本 RC 環境）

| 項目 | 去敏觀察 |
| --- | --- |
| 另版受測 SHA | `9175849b0de468f0f2353faddd03804db8a9b8d9` |
| 另版自建 RC ID | `sha256:3725e6c02ffd4ae6792fc3fbfaa9e82a160c97417e4408c7f637c314755e0015` |
| 另版 manifest SHA-256 | `c67fc101d7066f5ca10ade2f09f6b5d24fb94ceadec6a3270f9f8c3a12dfa724` |
| 發行差異 | 兩份 manifest 66 個檔名全相同，60 檔摘要相同、6 檔 Go binary 摘要異動。獨立重算兩份另版清單一致。 |
| 9175849-fix | 原 fixpg all exit0、12/12 complete/stopped、50 父子通過。獨立 review 通過，workspace lockProbe 可觀測 55P03。Runner TestCreateTimeout 15 子案通過，V19/V20 同版補驗通過。真 Runner4/4、Adapter5/5、停止競態各4/4、lease2 空閒補驗 PASS。高負載實際 create 遺失未刻意重現，15 個確定性回歸已通過。更新報告 SHA-256 `7a0da2ef309ca818dc4e3142b779520d56363d2fc7c7691281598aa9790a4e4e`。初版報告 SHA-256 `ab8c28ae1241df9f0e3256459df3db19e34962546165104cb6342e85b886b88f`。 |
| 9175849-root | 四根命令、退役、獨立 freeze/verify 通過。82 根 SKIP，另有兩次 delivery 前置非零、未進入 T21。20 證據摘要逐一相符。真庫 T21 由 9175849-fix 補驗。報告 SHA-256 `a3fec8af8b76d0cb170e764c7092f391595db7f791a14521778bee0e0d4313d5`。 |
| 9175849-ai | R6 48、R7 40、精準 Flyway PG 鎖序3，合計91 PASS、FAIL/SKIP 0。disconnect 55P03、revoke 保留首庫收據並拒次庫。116 輸入、16 輸出摘要相符，8 容器停止、4 卷保留。報告 SHA-256 `aad611f44e9025dd657e985edf6014a9fef61cc40675bbca57ce66971427847b`。 |

另版尚待 PM 正式凍結及各受影響環境的同版證據。7655c1c 的原 FAIL、首敗與授權不足如主索引。兩版各自保留。

### 3c59ef3 另版來源 Web 補正

PM 回報 SHA `3c59ef3fbc7c25e89c76796430125b00c6881c5e` 只涉及兩個 Web 檔。來源測例3/3、typecheck、合成 renderer 的 automatic 預選及既有 command 回填通過。此為 PM 回報摘要，尚無本版獨立瀏覽器、實際 API 全流程或完整 RC 凍結證據。原 7655c1c V12 FAIL 保留。
