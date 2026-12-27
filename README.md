# Airedale

Airedale 將內建報案、外部工單、AI 初判與人工審查整合在同一工作區。報案人可隨時追蹤進度、補件或要求真人協助，工程師可追溯每次授權與驗證。

**V1.0 進入 [U9 候選與復原](docs/tracking/tasks/U.md#u9-候選與復原)。** U8 本機 QA 已完成，單站候選與實站驗收仍待驗，尚未正式發行。進度與缺口見[目前交接](docs/tracking/handoff/current.md)。

[產品故事](docs/requirements/product.md) · [重建規格](SPECS.md) · [介面](DESIGN.md) · [架構圖](docs/architecture/unified.md) · [文件索引](docs/README.md) · [開發規則](AGENTS.md)

## 快速開始

在 `~/workspace/` 下的隔離工作樹根目錄操作。使用 Node 26.15.x、pnpm 12.30.1、Go 1.27.5、Make 與 Python 3.11.4 以上版本。先將快取和暫存指向工作區內的任務專用目錄。

```sh
unset GOROOT
make bootstrap
make build
make verify
```

只改單一模組時，依[驗證規則](.agent-rules/verification.md)選擇目標。API 與用戶端以[整併契約](contracts/unified/README.md)為準。

## 單站離線包

`make build` 建置開發產物。要組裝 Linux arm64 離線包，先依[建置手冊](scripts/release/BUILD.md)備妥離線依賴與七項預載映像，再於乾淨的整合提交執行以下命令。

```sh
unset GOROOT
sha=$(git rev-parse HEAD)
scripts/release/build.sh "$sha"
```

輸出至 `dist/v1/{sha}/linux-arm64/`。直連與選配 DMZ Receiver 共用同一包。依[候選凍結與重驗](deploy/release/README.md)核對摘要，再依[單站啟停](docs/architecture/unified.md#單站啟停)演練空庫新裝與同版復工。舊站不升級、不重置。

## 專案來源與授權

Airedale 獨立維護。採用 [Feedback Desk](https://github.com/aixwangtw/feedback-desk) 的修正前，逐項確認對現行介面與初始 SQL 的影響。

[MIT](LICENSE) © 2026 Alex Wang
