# U9 整合來源與依賴

受測 Git 提交 `9dc2c1c825cc3099cf855f2941d511c9134c3367`。本表依 Git 物件計算，供核對原始碼與建置輸入。離線包和簽核狀態另見[候選紀錄](U-candidate.md)。

## Linux arm64 建置輸入

Node 26.15.1、pnpm 12.30.1、Go 1.27.5。前 12 筆為工作區依賴，另列版面、契約及兩庫的遷移檔與驗庫清單。

| 路徑 | SHA-256 |
| --- | --- |
| `go.work` | `1830b5337def5e5a0617b7c421e494e2fa590174279d028368d16004d1af540e` |
| `go.work.sum` | `4e920abd5097716136bbd780cb0b9f2e6f49adef29114e595041e7e1eb1be0d5` |
| `pnpm-lock.yaml` | `e2928d2d0ea56ef59726d0c2e894e0c292653423bec7c510867b458bd43be5c0` |
| `runtimes/agent-bridge/go.mod` | `062e63e82cd6000c28f1434c03cbc71c032386f2ae327a85312bba5eba28a373` |
| `runtimes/agent-runtime/go.mod` | `daf850c8a52d2e69797759006a794d4ecfb282fe7cce2bb6656460c44d489de5` |
| `runtimes/repair-runner/go.mod` | `ce7fbe6650c22c3a6c520e85ec74f56434ff7580943f597b1d764da74137af7d` |
| `services/airedale/go.mod` | `f3b05060a228837c59aa073b9a82451d8257fce04e7da8d3bd7c31ce4a4da7e9` |
| `services/airedale/go.sum` | `7f96a11caff3ae0158b5130d07360cf62ade5c003f33f051cc0bb03fd81c6613` |
| `services/dbcheck/go.mod` | `7328e62d5c8bda8ff1a2c5c89ea7978894f2a3eac67dde0ac61a6fb0e96e563c` |
| `services/dbcheck/go.sum` | `19fc2eb39fa684ae26b1fb7650feb16ed8e93b51faadc5e7da4a38177fc08ede` |
| `services/webhook-receiver/go.mod` | `e36fe27bd9a01474e5bc4e0c054cbd38222b6eaa0c378bc2a190e07339e48ec9` |
| `services/webhook-receiver/go.sum` | `d16b3d31b9d453a85f4cd496b764478f338fd07587433a21a17d6f8f3633c4fb` |
| `deploy/v1/layout.json` | `38e75d25caa7315fbaddbff1d56bf0bf1026f530e260706cdd6e2c04c6adde86` |
| `contracts/unified/openapi.yaml` | `bb0d658cd76f454a98e961a8d8c55faff7e4b2961847a273f5d24caa58a73a75` |
| `services/airedale/db/migrations/V1__init.sql` | `1a98ebc9812877fd459358693cd4d6108f54814ad3c8dedca42abc9c50de7216` |
| `services/airedale/db/manifest.json` | `99c00aa56e770ade3d2a10b58bcc3e4bedf9aa762aa43227794d50aa6bda817b` |
| `services/webhook-receiver/db/migrations/V1__init.sql` | `bd97d4e2689139d717e7b64e028fd6a4f79cba85cab11dafed695bcafd6cd980` |
| `services/webhook-receiver/db/manifest.json` | `ab9a10f6ada1f69a712d9e3ca7025340514b682c4a123065e513eb65c559a695` |

## 鎖定映像

七項用途共用六個 ID。此表列預期值，實際可用性見候選紀錄。

| 用途 | 參照 | 映像 ID |
| --- | --- | --- |
| postgres | `postgres:16.11-alpine` | `sha256:4327b9fd295502f326f44153a1045a7170ddbfffed1c3829798328556cfd09e2` |
| flyway | `flyway/flyway:13.13.0` | `sha256:53b3979ee3928ffab3019aadac89704dc939d54489e02dc3a600d86a4afb110c` |
| s3 | `quay.io/minio/minio:RELEASE.2024-08-29T01-40-52Z` | `sha256:0bd79595dbcf155782860716abf4cf79d5ee32a9508b60fa1a88793bbe55b245` |
| go-service | `nginx:stable-alpine` | `sha256:83cc137be6094da4a311e2882a048eb15d463ff06250f4c05dd611d27468bdce` |
| proxy | `nginx:stable-alpine` | `sha256:83cc137be6094da4a311e2882a048eb15d463ff06250f4c05dd611d27468bdce` |
| prometheus | `prom/prometheus:v3.5.0` | `sha256:63805ebb8d2b3920190daf1cb14a60871b16fd38bed42b857a3182bc621f4996` |
| runner-sandbox | `golang:1.27.5-bookworm` | `sha256:d1bc0f00c05a24cd683dedbfc646002be4721ad993f09ea3f3188e55c2bfe319` |

## 資料庫

| 庫 | Flyway V1 CRC32 | 目錄指紋 |
| --- | --- | --- |
| airedale | 676285324 | `9d1135f44cab0baa188f2c90973f57e9ab191f5979f005a48b3a20572fa0098a` |
| receiver | -196038191 | `7443c21d576a1f5f4d0468dbc71aae8d1315cffdcecb98971569021463966cd8` |

## 本機交叉編譯結果

下列 SHA-256 來自同版 `--cross-compile`，只涵蓋七項 Linux arm64 命令。完整包尚缺前端、CLI 與映像核驗。

| 命令 | SHA-256 |
| --- | --- |
| agent-bridge | `55b9b4917170dd6f4f0bfa4fbbf4e0d5aa1a89d73387924751e798da4d1abe75` |
| airedale-admin | `71840af06fc5bb8c592506a9f599edcd0dea3611d442dff8e36579a74fe5eb66` |
| airedale-api | `db3526a6c5b63c781fef32c99b31b070410812390b555cda88fc6b4ff0f69153` |
| airedale-worker | `86f9c6180db8176ed05213504428ead6695c6ef4c181189cf23cd5b61fdeffd5` |
| dbcheck | `51580380bd74c1c730fa51a2fb75fc2235d5999ee286062bcf345dc738ca0d06` |
| receiver | `7ccbd31af95b47118c702392af6df579ac9def8a0df1199c57f591e47e62ddd4` |
| repair-runner | `dadd03b5926fc47356bb6d87c2acfeb2428a5dfc91f10cf2169c3c6f7410527f` |
