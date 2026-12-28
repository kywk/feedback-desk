# 派工與交接

- 依[路線圖](../docs/tracking/roadmap.md)與[派工手冊](../docs/tracking/handoff/dispatch.md)確認依賴、基準 SHA、唯一寫入路徑與驗收編號。共用契約先由一人定稿。
- 平行工作用 `~/workspace/worktrees/airedale/` 下的獨立工作樹，QA 與實作者分離。僅在位於 Herdr 且需要派工時載入 `herdr-workflow`。
- 完成後把基準、變動、命令、實測環境、結果與待驗寫入 `docs/tracking/devlog`，並更新[交接](../docs/tracking/handoff/current.md)。缺外部環境只阻擋該能力放行。
