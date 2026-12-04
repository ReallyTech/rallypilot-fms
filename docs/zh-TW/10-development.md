# 10. 開發

## 需求

- Go（版本見 `go.mod`）
- Node.js 24
- 跑 `go test -race` 需要 cgo 編譯器；Windows 上可用 LLVM-MinGW。

## 建置與執行

```bash
npm ci --prefix web
npm run build --prefix web
go run . -addr :8080 -ds-bind 127.0.0.1
```

前端開發用 `npm run dev --prefix web`，它會把 `/api` 轉給 Go 伺服器。前端打包後嵌入執行檔，所以發布時只有一個檔案。

```bash
go test ./...
npm run typecheck --prefix web
```

發布版用 `node tools/build.mjs`，輸出 Windows、Linux amd64 與 arm64 執行檔，以及 Windows 執行包 zip 到 `build/`。

正式發布時推送版本 tag，例如 `v0.1.0`。Release workflow 會先跑 CI 檢查，再建置並把 Windows zip、兩個 Linux 執行檔和 `SHA256SUMS.txt` 附到一個 **草稿** release；在 GitHub 上檢查後再按發布。活動用的音效和圖片不在 git 裡，所以發布的 zip 裡 `static` 是空資料夾。

## 模擬器

沒有硬體也能跑完整場活動。每個模擬器都在 `tools/` 下，用 `go run ./tools/<名稱>` 啟動，`-h` 看參數。

| 工具 | 模擬 |
|---|---|
| `ds-sim` | 多台 Driver Station 與機器人 |
| `ap-sim` | VH-113 基地台 |
| `plc-sim` | Modbus PLC，可下指令按急停、改計數器 |
| `station-sim` | 站位節點與按鈕盒 |
| `scoreboard-sim` | Scoreboard 網站 |
| `tba-sim` | The Blue Alliance，FMS 用 `-tba-url` 指向它 |
| `obs-sim` | OBS Studio 的 WebSocket 伺服器，會印出 FMS 送出的每個請求 |
| `teamsign-sim` | 一台站位看板的 agent；用它的配對碼配對後，可以在提示下按急停或拔掉載板；FMS 設定的音量和比賽音效開關會保留 |
| `nexus-sim` | Nexus for FRC，FMS 用 `-nexus-url` 指向它；用 JSON 檔提供場次、公告和維修區位置，會印出收到的每個 AutoQueue 事件 |
| `fault-proxy` | 在設備連線中間注入延遲、斷線等故障 |

OpenWrt 路由器可以用 QEMU 跑官方 x86-64 映像測試。

## 架構

一個 Go 行程處理一場活動、一個場地。

| 套件 | 職責 |
|---|---|
| `arena` | 比賽狀態機，單一寫入者，迴圈內不做 I/O |
| `flow` | 載入、審核、提交、公布、休息、週期時間，連接 arena 與資料庫 |
| `ds` | Driver Station 協定（新舊兩版） |
| `fieldnet`、`plc`、`stationnode`、`fielddevices` | 基地台、路由器、PLC、站位節點 |
| `scoring`、`season` | 計分與賽季規則包（`frc2026`、`generic`） |
| `results`、`schedule`、`playoff`、`allianceselect` | 成績、賽程、賽圖、聯盟選擇 |
| `presentation`、`displays` | 觀眾畫面狀態與顯示器管理 |
| `publish`、`tbaimport` | Scoreboard 與 TBA |
| `recording`、`obsws` | 自動錄影與 OBS WebSocket 用戶端 |
| `nexus` | Nexus for FRC：AutoQueue、名單與維修區資訊 |
| `teamsign` | 站位看板的配對、管理與急停按鈕 |
| `store` | SQLite、遷移、備份與還原 |
| `telemetry` | 每隊約 500 ms 的連線記錄，存在 `telemetry.db` |
| `api` | HTTP 與 WebSocket |
| `messages` | 依共用對照表 `web/src/messages.json` 產生英文的操作訊息 |

設計原則：

- 比賽中的分數只在記憶體；比賽結束寫成草稿；提交使草稿成為官方成績；公布時勝負、排名、聯盟賽晉級和上傳佇列在同一個交易裡更新。
- 公開資料只讀已公布的成績。
- 每個外部設備都在介面後面，有對應的模擬器。
- 每個賽季是一個 Go 規則包，沒有宣告式引擎或腳本。
- 後端送出的訊息一律是英文。每則操作訊息在 `web/src/messages.json` 有固定代碼和中英文；API 錯誤除了英文的 `detail`，還附上 `code` 和 `params`，後台依代碼顯示中文；沒有代碼的狀態文字則比對英文句型換成中文。Go 測試會檢查程式用到的代碼都在對照表裡，而且中英文的參數一致。

協定文件在 `api/`：顯示器用的場地串流 WebSocket、站位節點協定和 PLC Modbus 點位。

## 貢獻規則

- 只提交原始碼。截圖、報告、資料庫和建置產物不進 git。
- 比賽機制參考 FRC FMS 手冊和 Cheesy Arena 的行為與版面，但不複製 Cheesy Arena 的程式碼。
- 名稱要清楚，看得出用途。
