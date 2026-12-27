# Airedale

Airedale 將內建報案、外部工單、AI 初判與人工審查整合在同一工作區。報案人可隨時追蹤進度、補件或要求真人協助，工程師可追溯每次授權與驗證。

**V1.0 目前在 U0 規格階段。** 已確認整併方向，程式仍為整併前基準，尚未正式發行。從[開工交接](docs/tracking/handoff/current.md)取得下一卡。

[產品故事](docs/requirements/product.md) · [重建規格](SPECS.md) · [介面](DESIGN.md) · [架構圖](docs/architecture/unified.md) · [文件索引](docs/README.md) · [開發規則](AGENTS.md)

## 快速開始

依開發規則在 ~/workspace/ 內的隔離副本使用 Node 26.15.x、pnpm 12.30.1、Go 1.27.5 與 Make。先核對範圍與版號，再檢查文件及現有契約。

```sh
unset GOROOT
make bootstrap
python3 -B scripts/verify-r0.py
python3 -B scripts/verify-u0.py
node contracts/verify.cjs
```

現有程式建置與舊版回歸見[封存操作說明](docs/history/pre-u0/README.md)。新版安裝包於 U9 驗收。舊站不升級、不重置。

## 專案來源與授權

Airedale 獨立維護。採用 [Feedback Desk](https://github.com/aixwangtw/feedback-desk) 的修正前，逐項確認對現行介面與初始 SQL 的影響。

[MIT](LICENSE) © 2026 Alex Wang
