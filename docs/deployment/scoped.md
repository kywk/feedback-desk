# V21｜已配置 Collie 的本機隔離驗收

> 已退役，不可照做。本頁的 Collie 程式與指令已移除，原始碼見 Git `17b4926`。

依 [T24 部署契約](../../deploy/v1/README.md)、[Renderer](../../deploy/v1/RENDER.md) 及 [健康診斷](observability.md)，從整合版儲存庫根目錄執行。需要管理端保留連線核准及外部帳號驗證設定的版本。

```sh
unset GOROOT
sha=$(git rev-parse HEAD)
scripts/release/build.sh "$sha"
python3 -I scripts/release/scoped.py "dist/v1/$sha/linux-arm64"
```

發行建置沿用 [離線快取](../../scripts/release/BUILD.md)。若已備妥同版發行包，直接執行最後一行。獨立 `git archive` 原始碼快照可傳入 `--archive-sha <完整 SHA>`，須先核對封存版本與發行清單一致。

## 驗收路徑

每次執行先以 `local.sh new collie` 取得全新 run，再透過 `local.sh up` 啟動（與 `make up-collie` 相同入口）。配置完成後在本次原卷重新驗庫及啟動。

1. 使用受控 bootstrap、管理 API 建立首帳、工作區、來源 developer 與分析服務帳號。Vault 以管理員建立及讀取獨立合成密鑰的版本資訊，確認一般人員拒絕。
2. 經管理 API 建立專屬 GitLab 與 Bridge 連線及工作區授權。使用當次獨立 Ed25519 金鑰簽署合成外部帳號證明。受控預置一份 PM 指引，透過 Agent 管理 API 登記、配對及啟用 observe 政策。內建單手動要求分析，確認佇列待辦。
3. 保留核准的原生來源設定並建立 direct Webhook，worker 與 native 依各自工作身分及設定啟動。合成 GitLab 替身在編排器查完網路獨占後加入本次 internal edge，使用當次 TLS 與合成 token，只接受唯讀 API 呼叫，無主機發布埠。
4. 由 Collie HTTPS gateway 驗錯誤 Webhook 密鑰拒絕、有效通知、原單重讀與重送同一收據。確認工作台只出現一張合成來源工單。
5. 發行包內 `ops/collie-health` 於本次 internal data 網路執行，透過 stdin 傳入管理員 session，確認非管理員拒絕。核對 worker 佇列進度、Agent 配對及任務心跳、來源 probe 與連線健康、收據對應的 trace SHA-256。合成 Agent 僅使用 worker 的回環 Bridge 介面領件並送心跳。

## 證據與停機

結果記錄在 `.feedback-desk/v1/<runId>/evidence/report.json`，含受測完整 SHA、manifest SHA-256、映像、契約版本、預期及觀察值。營運紀錄另見 `evidence/ops.jsonl`，編排失敗見 `evidence/local.jsonl`。憑證只經當次私有設定、受保護 stdin 或容器環境注入。

無論驗收結果，腳本停止本次替身與 Compose 程序，查核原卷與網路識別並保留現場。若停機失敗，報告明列失敗並保留 run ID 供維運核查。請將服務或部署接線故障交責任卡修正，複驗以新 run 執行。

本卡使用合成來源與合成 Agent。實際外部來源及 AI、成果回傳、修復、其他部署組合、錯版拒絕、備援與保存政策均另列待驗。

## 2026-12-20 隔離實測

工作樹基準為 `28a91e400eed4d53726bb5016ad7df5cf7d879cb`。離線建置通過。管理設定整合後以獨立原始碼快照及同版發行包 `92261e10b7d55bca4b5fca9628398e5d1d216a3a` 複驗，manifest SHA-256 為 `d527c81c19abb08e5e7c74fe66d9e70d3c63081a134d391c97cca82dc8d468d0`。

| Run ID | 結果 |
| --- | --- |
| `85a72e001bd81032d2c2d72e` | 合成 Nginx map bucket 不足，修正 smoke 後另建新 run。 |
| `7146b32d30624104d1b2c521` | 68 項檢查中 67 項通過。Vault 授權與拒絕、direct Webhook 驗證及去重、worker 佇列、Agent 配對及領件心跳、來源探測及 trace 比對皆通過。 |

第二輪診斷的佇列 completed、leased 各 1 件，Agent task running 1 件，來源錯誤 0、連線 healthy，trace 摘要相符。Bridge `task_heartbeat` 回 HTTP 200、decision=continue，診斷 `agents.last_seen_at` 仍為 null。心跳時間檢查失敗，已回報 PM 轉服務負責人修正，Agent 在線觀測待修復後以整合版重新驗收。

兩次 run 均確認執行中容器數為 0，各自的 PostgreSQL 與物件卷均保留。去敏證據各在其 run 的 `evidence/report.json`。
