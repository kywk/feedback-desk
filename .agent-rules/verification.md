# 單卡與整合驗證

[主規範](../AGENTS.md) · [T1～T7 手冊](../docs/guides/clean-baseline.md) · [清冊](../docs/research/clean-baseline.md) · [現行介面](../docs/architecture/current-interfaces.md)

單卡只驗受影響路徑。文件卡檢查本機連結、程式註冊、指令語法與差異。介面變更依主規範做雙瀏覽器檢查。只使用新建隔離目錄、專屬卷與合成資料，不讀取真實工單、憑證或重用既有環境。

## 重跑殘留檢查

在根目錄先記下版本。以下字串是稽核條件，命中時查實際註冊、呼叫端、預設值與輸出。

```sh
git rev-parse HEAD
git ls-files 'migrations/*.sql' 'services/collie/db/migrations/*.sql'
git grep -nEi 'legacy|deprecated|feedback-desk|client-account|--image|adjustment|調整重點|待處理|待審核|pm_poll|automation_|/api/automation|opencode|UPGRADE_DB|skip-migrations|scripts/agents|Laravel'
git grep -nEi '^(CREATE|ALTER|DROP|GRANT|REVOKE|INSERT|UPDATE)' -- migrations services/collie/db
git diff --check
```

逐項分類為現用功能、拒絕測試、歷史證據或需修正的殘留。專案部署目錄、站台設定、手動巡檢與 MCP 仍在使用。每庫只應列出一份初始 SQL。另查未追蹤的建置產物，單靠文字搜尋無法判定通過。

## 整合版驗收

獨立 QA 在乾淨工作樹執行以下指令，並依當批案例核對打包內容、容器入口、工具與路由。G4 需覆蓋 T1～T7，包含空庫安裝、同版重啟、拒絕異常與資料保留。

```sh
npm ci --prefer-offline --no-audit --no-fund
npm run typecheck
npm test
node dist/cli.js --help
npm pack --dry-run
(cd services/collie && go test ./... && node contracts/verify.cjs)
```

需要實際解包時用 [README](../README.md) 的獨立安裝步驟，對照套件內的 dist、唯一初始檔與說明。Collie 資料庫與佇列另依[服務指南](../services/collie/README.md)驗證。涉及 Whippet 時依其儲存庫規範做跨系統驗收。分列契約、模擬、本機整合、受控實機及未驗項目，附環境、SHA、命令、失敗與複驗結果。缺外部條件時記錄恢復條件，跳過不得列為通過。
