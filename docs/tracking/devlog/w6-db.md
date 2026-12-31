# W6 獨立實庫整合驗收

2027-01-01（台北）。`w6/db` 從 `e091f0c356422707606afbde85192db2635f4e08` 快轉至受測整合 SHA `f9fc666a218edc4380e1ea5a01830d0a1708e7e0`。完整 API 實庫套件、WA11／WA12 的實庫項目及兩庫生命週期通過。W 系列 R01～R12 依同版的通過案例對照。[W 任務卡](../tasks/workspace-hub.md) · [W 驗收矩陣](../acceptance-w.md) · [W 系列 RBAC](../../architecture/workspace-rbac.md)

## 本機實庫

以 `git archive` 匯出受測版，核對來源、暫存及 Docker 掛載的解析路徑。macOS arm64、Go 1.27.5、OrbStack Docker 29.10.2（Linux arm64）、PostgreSQL 16.16、Flyway 13.15.0。只使用已快取映像與合成資料。已核對 PostgreSQL 容器使用本卡專用 bind mount、`network=none`，無主機發布埠。Go 模組快取從既有離線環境複製至本卡。

```sh
export AIREDALE_QA_RUN_ROOT="$HOME/workspace/tests/airedale/w6-db"
source "$HOME/workspace/tests/airedale/w1-qa/local/env.sh"
make bootstrap OFFLINE=1
cd services/airedale
AIREDALE_TEST_ROOT="$AIREDALE_QA_RUN_ROOT" sh internal/api/test.sh
```

[預設 API 套件](../../../services/airedale/internal/api/test.sh)執行一次，45／45 通過，預設案例無略過。`TestHubScalePostgres` 的 1／10／50 區實測分別為 26／134／614 次查詢、723／5,932／29,129 bytes，p95 為 17.25／20.38／67.79 ms。另在當次主庫以暫存 Go 覆疊執行一次 `TestW6IndependentPostgres`，透過正式 HTTP 處理器核對角色邊界與 WA12 串接。

| 案例 | 實庫觀察 |
| --- | --- |
| WA11 | `TestDirectoryPostgres` 以兩頁兩欄對照直接角色、欄序、空格及游標拒絕。組織管理員的矩陣格唯讀。跨組織名冊拒絕，刪群組前後角色一致。`TestMembershipPostgres` 驗停用原子性、名冊與收藏清理、復權後舊授權未恢復。 |
| WA12 | 總覽有兩區兩卡，換證開乙區卡後，由另一登入會話撤掉乙區成員。原會話讀寫卡均回 404，換回甲區重讀只剩一區一卡。重新加入為檢視者並登入後，卡片可讀，寫入回 403，舊權杖回 401。 |

| W 系列 | 通過案例對照 |
| --- | --- |
| R01 | 獨立探針驗證純平台管理員的矩陣、看板及成員寫入均回 403。 |
| R02 | 獨立探針以甲區報案角色選定組織，組織管理員可讀唯讀矩陣，總覽待辦為零，未加入的乙區換證回 404，看板及區內寫入回 403。未選組織的矩陣請求回 403。 |
| R03 | 獨立探針核對純區管理員可讀寫成員，看板、執行列表及組織矩陣回 403。 |
| R04 | 獨立探針以開發兼審查角色提交本人工作，核准自己提案回 403。`TestBoardVotesPostgres` 另驗獨立審查責任。 |
| R05 | `TestSDLCD01Postgres` 驗來源可見的檢視者只讀，報案者不能讀工程卡。`TestReportPostgres` 驗限單公開投影及非本人原單拒絕。 |
| R06 | WA12 實庫串接驗兩區權限隨會話及直接角色重驗，檢視區無開發寫權。 |
| R07 | `TestHubPostgres`、`TestSDLCD01Postgres`、`TestNodeHealthPostgres` 驗來源或單一庫讀權缺失時，卡片、總覽及看板計數、相關監控佇列不再包含受限資料，詳情及操作回 404。`TestSDLCD02Postgres` 驗相依阻擋。 |
| R08 | `TestMembershipPostgres` 以兩會話互撤，僅一筆成功、一位管理員及一張收據。落敗會話查無成功收據。 |
| R09 | 同案例驗跨區最後管理員阻擋回 409，原權杖、群組及收藏保留。接任後撤員成功，權杖失效，名冊與收藏同步清除。 |
| R10 | 同案例驗同鍵同體重播原收據、同鍵異體 409、新鍵帶舊版本 412。成功稽核及收據只有一筆。 |
| R11 | 同案例驗移除再授與後，舊工作階段及 API 權杖仍拒絕。WA12 獨立探針核對重登入依新角色判定。 |
| R12 | `TestDirectoryPostgres` 驗跨租戶建立及替換名冊回 404，替換失敗時名冊及 ETag 保留，刪群組後各區直接角色一致。 |

## 兩庫生命週期

主庫與 Receiver 各使用一個獨立空 PostgreSQL，沿用角色初始化與版控 V1／manifest。遷移身分只在新裝執行一次 Flyway `migrate`。以下均為本機檢查。

| 階段 | 兩庫實測 |
| --- | --- |
| 空庫新裝 | 確認沒有受管資料表及 Flyway 歷史，空庫驗庫拒絕。安裝 V1 後歷史僅一筆成功，Flyway `validate` 及應用身分 `dbcheck verify` 通過，實際服務 `/readyz` 回 200。 |
| 同版復工 | 保留原 bind mount，重啟 PostgreSQL 與實際服務。重驗 Flyway、manifest 指紋及最小權限通過，V1 歷史及合成資料列相同，`/readyz` 回 200。 |
| 異版停止 | 僅在合成庫執行 `UPDATE flyway_schema_history SET checksum = ~checksum`。Flyway `validate` 與 `dbcheck verify` 各自拒絕，主程式退出且服務未就緒，異版歷史與合成資料列保留至檢查完成。 |

主庫異版探針遇到測試 SQL `=~` 詞法錯誤，修正空白後才成功注入異版。Flyway 與 dbcheck 已拒絕後，系統 Bash 的空陣列展開中斷服務探針，當時尚未呼叫主程式。修正暫存指令後沿用同一合成庫，接續尚未執行的檢查。

## 待驗與清理

- R07 依既有撤權案例及相依案例對照。撤權當下的跨卡相依提示無獨立實庫斷言。瀏覽器行為與 `make build`／`make verify` 由其他驗收卡記錄。
- 實站外部身分撤權、可信觀測寫入、真實代理離線與恢復、來源拒絕與回寫、實機手機及站點備份復原待驗。主庫 V1 已變更，接手異版既有庫時須停止並保留現場。
- 已確認三個專用測試容器移除，清除本卡空庫、掛載、隔離副本、探針、快取及一般日誌。`~/workspace/tests/airedale/w6-db` 已移除。
