# 1. 安裝與啟動

RallyPilot FMS 是一個執行檔。它同時提供網頁介面、Driver Station 服務和資料庫，不需要另外安裝資料庫或網頁伺服器。

## Windows 執行包

發布檔 `rallypilot-fms-windows-<版本>.zip` 解壓後有：

| 項目 | 用途 |
|---|---|
| `rallypilot.exe` | FMS 本體 |
| `static\` | 音效、隊伍圖片、贊助商圖片，依活動自備 |
| `使用說明.txt` | 這份文件的精簡版 |
| `data\` | 第一次啟動時建立，存放這場活動的所有資料 |

把整個資料夾放在固定位置，例如 `C:\RallyPilot\`。整個資料夾就是一場活動；要換到備用電腦，先關閉 FMS，再複製整個資料夾。

### 場地網卡

接場地網路的網卡設成固定 IP `10.0.100.5`，子網路遮罩 `255.255.255.0`，預設閘道留空。也可以用系統管理員身分在 PowerShell 執行（把「乙太網路」換成網卡名稱，名稱用 `Get-NetAdapter` 查）：

```powershell
New-NetIPAddress -InterfaceAlias "乙太網路" -IPAddress 10.0.100.5 -PrefixLength 24
```

主機沒有 `10.0.100.5` 時 FMS 仍可使用：Driver Station 服務改為在所有網卡上監聽，比賽控制和場地監控會顯示黃色警告。網卡設好後警告會在幾秒內消失，不必重新啟動。

### 啟動

1. 雙擊 `rallypilot.exe`。黑色視窗要保持開啟，關掉它就會停止 FMS。
2. Windows 顯示「Windows 已保護您的電腦」時，按「其他資訊」→「仍要執行」。
3. 防火牆詢問時，「私人網路」和「公用網路」都要勾選。場地網路常被當成公用網路，只勾私人網路會讓平板和顯示器連不進來。
4. 在**這台電腦**的瀏覽器開啟 <http://localhost:8080>，設定管理員 `admin` 的密碼。這一步只能在 FMS 主機本機完成，其他裝置看不到設定頁。
5. 其他裝置開啟 `http://10.0.100.5:8080`。

如果防火牆詢問時按了取消，可以補上規則：

```powershell
netsh advfirewall firewall add rule name="RallyPilot FMS" dir=in action=allow program="C:\RallyPilot\rallypilot.exe" enable=yes
```

### 活動前

- 接上電源。FMS 執行時電腦不會進入睡眠（螢幕仍可以關）。
- 暫停 Windows Update，避免活動中自動重新開機。
- 關閉其他會占用網路或 CPU 的程式。

## Linux

發布檔另外有 Linux amd64 與 arm64 執行檔。`deploy/rallypilot.service` 是 systemd 範例，資料放在 `/var/lib/rallypilot`。`deploy/compose.yaml` 是 Docker Compose 範例，必須使用 `network_mode: host`，因為 Driver Station 需要直接使用主機的場地網路；Windows 上的 Docker Desktop 做不到，Windows 請直接用 `.exe`。

## 啟動參數

需要改設定時，在 Windows 建立捷徑並在「目標」後面加參數，「開始位置」設為 FMS 資料夾。

| 參數 | 預設 | 說明 |
|---|---|---|
| `-addr` | `:8080` | 網頁監聽位址，例如 `-addr :80` |
| `-data` | `data` | 資料夾位置，一個資料夾就是一場活動 |
| `-static` | `static` | 音效與圖片資料夾，只讀 |
| `-ds-bind` | `10.0.100.5` | Driver Station 使用的場地位址；空字串代表所有網卡 |
| `-ds-no-station-check` | 關 | 不檢查 DS 位址是否在該隊的網段，簡易測試網路用 |
| `-tba-url` | TBA 官方 | The Blue Alliance 位址，測試時可指向 `tools/tba-sim` |
| `-secure-cookies` | 關 | 放在 HTTPS 反向代理後面時開啟 |
| `-reset-admin` | | 給 `admin` 一組新的隨機密碼，印出後結束 |
| `-version` | | 顯示版本後結束 |

## 資料夾內容

| 路徑 | 內容 |
|---|---|
| `rallypilot.db` | 活動資料庫：活動、隊伍、賽程、成績、帳號、設定。備份只複製這個檔案 |
| `telemetry.db` | 比賽記錄：每隊每場的連線、電壓、往返時間 |
| `backups\` | 每場成績提交後自動備份一份 |
| `backups\upgrades\` | 資料庫升級前的備份 |
| `backups\before-changes\` | 從備份還原或清除資料之前的備份 |
| `logs\rallypilot.log` | 紀錄檔，每個最多 10 MB，另保留 5 份舊檔 |

資料庫執行時使用預寫式記錄（WAL），所以 FMS 執行中只複製 `rallypilot.db` 一個檔案是不完整的。要拿備份，請從 `backups\` 取，或在 設定 › 活動 › 資料庫 下載，或先關閉 FMS 再複製整個資料夾。

## 升級

1. 關閉 FMS。
2. 用新的 `rallypilot.exe` 取代舊的，`data\` 不要動。
3. 啟動。資料庫需要升級時會先備份到 `data\backups\upgrades\`。

退回舊版：關閉 FMS，放回舊的執行檔，把升級前的備份複製成 `data\rallypilot.db`，並刪除 `rallypilot.db-wal` 和 `rallypilot.db-shm`。

## 忘記管理員密碼

關閉 FMS，在 FMS 資料夾開終端機執行：

```powershell
.\rallypilot.exe -reset-admin
```

新密碼只會顯示一次，登入後請立刻修改。
