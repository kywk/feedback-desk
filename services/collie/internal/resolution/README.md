# R9 管理 API 組裝

管理程序註冊 resolution、case-links、verifications、invitations。工作階段與本單來源由 resolutionapi 查證，交易鎖內再查 Recheck。其他外部單缺少該次操作者的來源觀測，一律隱藏。邀驗要求 comment，先寫 accepted 與 case.invite。管理程序將 Register 回傳的 Lifecycle 注入原單 API。僅經獨立 worker 查證送達後才可驗收。

COLLIE_DEPLOYMENT_SOURCES 為 JSON 物件，鍵為 environments.deployment_source，值為專用唯讀本機目錄的絕對路徑。禁止使用網路掛載、上傳或儲存庫目錄。由可信觀測器原子更新環境 UUID 加 .json 的檔案，格式為 json.Marshal(verificationproof.Release)，觀測限一分鐘內。inspect 透過 verificationproof 建立 24 小時證據，GET 僅重驗。任一庫缺證或漂移即封鎖。

## 本卡採用的證據格式

由可信審核端寫入 evidence，本 API 不提供自行核准入口。ticket_id 為收件單，revision 為該單版本 UUID，expires_at 必須仍有效。pin 是對以下依序排列的 JSON 陣列做 Go json.Marshal，再取 SHA-256 小寫十六進位並加上 sha256: 前綴。u 為 verification.Subject，ds 為依交付順序的 verification.Deployment 陣列，時間為 UTC。驗收條件取 repair_plans.acceptance，支援 JSON 字串陣列或單一文字。

| kind | visibility | source_ref | pin 輸入 |
| --- | --- | --- | --- |
| verification.coverage | internal | 方案 UUID | u，跨單時須核准該單適用整份方案條件 |
| verification.manual | internal | 執行者 UUID | u、ds、執行者 UUID、執行時間、結果、覆蓋陣列 |
| case.invitation | public | evidenceDigest | u、evidenceDigest、核准摘要、實際公開版本、步驟陣列 |

配置 Whippet 時須由組裝者提供 Config 的 Published、ValidateRuns、Whippet、QA 與對帳用 RecoverQA。前兩者限本地查證，須驗授權範圍、測試版本、當前 attempt、產物與 QA 證據。缺設定不降級人工。QA 須遵循 verification.QAKey。

從 services/collie 執行。基準 `2fc5518d2898232bda947be20fbbd6ac7af1d9ed` 的 TestVerificationResume 第 124 行可用第一輪重現。自 `763234a` 起內建單也須有操作者的來源觀測。修正後先驗證直接讀取 ETag 仍遭拒，再透過已登入的管理 API 取得 ETag 並送驗，以原收據續查。Whippet 與 QA 使用替身。

每輪以本機映像 postgres:16.11-alpine、flyway/flyway:13.13.0 建新庫，套用 V1 與 T21 disconnect 合成資料。下列命令將原腳本的退出清理改為停機留卷，輸出容器 ID。第二輪驗雙單與撤權。單驗續查可從迴圈清單移除 TestComposition。

```sh
unset GOROOT R9_PATH
export GOCACHE=$(go env GOCACHE)
for test in TestVerificationResume TestComposition; do
  awk -v test="$test" '
    /^trap / { skip=1; print "trap \"docker stop $cid\" EXIT" }
    skip && /EXIT$/ { skip=0; next }
    !skip { sub(/TestComposition/, test); print }
  ' internal/verification/test-postgres.sh | sh -s composition || exit 1
done
```

另可單獨檢查命令入口。

```sh
unset GOROOT
GOPROXY=off go test -count=1 -run '^TestVerificationResumeCommand$' ./cmd/collie-management
```

## 原單驗收及受控工作程序

與 HTTP 程序分開執行。沿用 DATABASE_URL、DB_MANIFEST 及上述部署觀測設定，指定 COLLIE_ORG_ID、COLLIE_WORKSPACE_ID、COLLIE_WORKER_USER。請勿將工作程序憑證或簽署權授予 HTTP 呼叫者。

- 執行 `collie-management verification-resume <驗證收據 UUID>`，一次只處理一張 accepted 或 reconciling 的 Whippet 驗證收據。服務帳號須有同工作區 developer 權限。命令從原收據還原工程師，重驗來源、工作區、部署與[簽署觀測](../resolutionconfig/README.md)，QA 對帳另需 recover 授權。已領取的測試只查回，已有 QA 意圖只對帳。結果未明時非零退出，後續沿用同一收據，勿重建驗證。零退出僅表示已記錄結果，仍須查驗是否通過。
- 人工執行 `collie-management invitations <operationId>`。排程器可每分鐘執行 `collie-management invitations`，單次最多 32 筆。從同域收據還原工程師，Claim 與 Confirm 各自查證，失敗延後一分鐘。reconciling 僅查回，無法確認時保留現場。非零退出表示至少一筆未完成。
- 核准端另在同單、同版本寫入一筆有效的 internal evidence，kind 為 case.delivery，source_ref 為 json.Marshal(invitation.Approval) 的字串，含完整 Clearance 和 Public。digest 為 pin(組織 UUID 字串, 工作區 UUID 字串, 原工程師 UUID 字串, u)。與 case.invitation 一併查核。缺少、重疊或到期時拒絕。只有可信審核端可建立這些證據，不從操作收據產生。
- 內建單不需外部設定。Airedale 使用 [原單委派設定](../ticket/README.md) 與 COLLIE_AIREDALE_LOOKUPS 絕對路徑。受信任的來源查證器按原操作鍵唯讀查完所有頁後，將結果原子寫為該目錄下的 `<operationId>.signed`，每分鐘內更新。內容依 cmd/collie-management 的 lookup 型別，Reference 含原帳號與單號，Operation 為原鍵，ObservedAt 為查證時間，Messages 為全部符合項目。無唯一對應時不得補送。公開 API 不提供完整鍵映射，需來源端查證器。其他受控 worker 可取 Config.Handler，注入依綁定與帳號選用的原生 Jira／GitLab Writer，再呼叫 Dispatch。內附命令未提供 Jira／GitLab 寫入憑證。
- 對已驗明來源、報案人、邀驗與結案或重開權限的事件，執行 `collie-management source-response <檔案>`。檔案內容依 ticket.SourceResponse，Engineer 指原工程師，Reporter 指原站報案人，InvitationID 指送達收據，VersionID 為本地原輸入，Revision 為回應後的原站版本。Outcome 可用 resolved、help、unresolved 或 reopen。來源需 read、comment、sync。重開與 unresolved 必須有新版本。先重讀原站，再鎖定並核對帳號及綁定。由此入口獨占事件，避免一般 intake 先排工作。
- 上述兩種檔案均由獨立查證器簽署。格式為 64 位元組 Ed25519 簽章後接 Go json.Marshal 的原始訊息，簽章覆蓋完整訊息。COLLIE_SOURCE_VERIFY_KEY 是部署端釘選的標準 Base64 公鑰。不得用未驗證的通知製作檔案。
- Config.Analyze 留給有歷史證據及 AI 授權的組裝端，未設定時重開保留 handoff。HTTP 與 worker 共用 ConfigFromEnv，Whippet 設定由另卡注入。

使用上述 composition 命令，各次建立新隔離資源。預設測內建雙庫、實際回環 HTTP、撤權與重開。另設 R9_PATH=revoked 驗庫權限，external 驗合成 Airedale 遺失回執、查回與重開，unresolved 驗回應後產生新輸入。皆無真實外送。

## 回收後續接重開

受控回收端確認舊任務停止後，以 `case.reclaim` 的 NewVersionID 執行一次 `collie-management case-reclaim <新輸入 UUID>`。沿用管理程序驗庫、來源讀取與 resolutionconfig.FromEnv 設定。COLLIE_ORG_ID、COLLIE_WORKSPACE_ID 限定單一工作區，COLLIE_WORKER_USER 須為有效的 developer 服務帳號。命令不接受操作人、來源或分析參數，也不啟動輪詢。

- 依 `reclaim:<新輸入 UUID>` 取未送達事件。事件保留原 Reanalysis、Actor、TicketRow 和 BindingRow。缺少原身分或版本依據時拒絕續接，不以服務帳號代替。
- 核對原操作人、原單、來源、輸入快照的 inputRef、processed 事件與 recorded 收據。外部單另驗 sync，以原帳號在交易外重讀原站，回到交易內鎖定工作區並重驗。外部未解決事件指向舊輸入，外部重開及內建事件指向新輸入。
- 忙碌、失權、版本漂移或原事件不符會失敗，保留待處理事件。確認原因解除後才重試。已送達的鍵拒絕重播。成功時在同一交易用原參數呼叫 Reopen 並標記送達。分析授權由當下的 Analyze 檢查，缺授權則完成回收並保留人工 handoff，不因後續授權變更自動重派。

真 PostgreSQL 回歸沿用 TestComposition 的全新 V1 與 T21 disconnect 合成資料。R9_PATH 分別使用空值、external、unresolved，依序驗內建重開、外部重開、外部未解決。每次獨立建庫，來源與 Analyze 採替身，驗至分析入列或人工交接。
