# Domain Documentation

Airedale 與 Collie 採 single-context，共用工單領域詞彙。根目錄維護共用決策，服務層保留 Collie 專屬決策。

## 開工前閱讀

1. 從根目錄 [GLOSSARY.md](../../GLOSSARY.md) 進入[完整領域詞彙表](../../services/collie/GLOSSARY.md)。
2. 閱讀 [docs/adr/](../adr/) 與工作相關的決策。
3. 涉及 Collie 時，另查 [services/collie/docs/adr/](../../services/collie/docs/adr/) 適用的服務決策。

## 使用原則

- Issue、Spec、重構提案、測試及設計文件沿用領域詞彙，避開詞彙表明列的混淆用語。
- 遇到未定義的概念，先確認既有詞彙是否足夠。確有缺口時交由 `domain-modeling` 釐清並記錄。缺少的文件按需建立。
- 若提案與 ADR 衝突，明列決策編號、衝突內容及重啟討論的理由。以已確認的取代關係判定適用版本。
- [歷史封存](../history/README.md)僅供追溯。
