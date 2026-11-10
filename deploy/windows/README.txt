RallyPilot FMS 使用說明（Windows 執行包）
==========================================

一、放置
--------
把整個資料夾解壓到固定位置，例如 C:\RallyPilot\。資料夾內容：

  rallypilot.exe   FMS 本體
  static\          音效、隊伍圖片、贊助商圖片（依活動自備）
  data\            第一次啟動時自動建立，存放：
                   rallypilot.db       賽事資料
                   telemetry.db        比賽記錄（連線、電壓等）
                   backups\            每場成績提交後的自動備份
                   backups\upgrades\   升級前的自動備份
                   logs\               紀錄檔

整個資料夾就是一場活動。要搬到備用電腦，先關閉 FMS，再複製整個資料夾。


二、場地網卡
------------
FMS 主機接場地網路的網卡要設成固定 IP：

  IP 位址    10.0.100.5
  子網路遮罩  255.255.255.0
  預設閘道   （留空）

也可以用系統管理員身分開 PowerShell 執行（把「乙太網路」換成場地網卡的名稱，
名稱可用 Get-NetAdapter 查詢）：

  New-NetIPAddress -InterfaceAlias "乙太網路" -IPAddress 10.0.100.5 -PrefixLength 24

這台電腦沒有 10.0.100.5 時，FMS 仍然可以啟動和使用，比賽控制與場地監控頁面會
顯示黃色警告。網卡設定好後，警告會在幾秒內自動消失，不用重新啟動 FMS。


三、啟動
--------
1. 雙擊 rallypilot.exe。會開一個黑色視窗，請保持開啟；關閉這個視窗就會停止 FMS。
2. 第一次執行時，Windows 可能顯示「Windows 已保護您的電腦」：
   按「其他資訊」→「仍要執行」。
3. Windows 防火牆詢問時，「私人網路」和「公用網路」都要勾選，再按「允許存取」。
   場地網路常被 Windows 當成公用網路，只勾私人網路會讓其他裝置連不進來。
4. 第一次啟動要設定管理員密碼：在這台電腦的瀏覽器開啟 http://localhost:8080 。
   這個設定只能在 FMS 主機本機完成。
5. 其他裝置（平板、顯示器）開啟 http://10.0.100.5:8080 。

如果防火牆詢問時按了取消，可用系統管理員身分開 PowerShell 補上規則
（路徑換成實際位置）：

  netsh advfirewall firewall add rule name="RallyPilot FMS" dir=in action=allow program="C:\RallyPilot\rallypilot.exe" enable=yes


四、活動前檢查
--------------
- 接上電源。FMS 執行時電腦不會進入睡眠（螢幕仍可關閉）。
- Windows Update：設定 → Windows Update → 暫停更新，避免活動中自動重新開機。
- 關閉其他會占用網路或 CPU 的程式。


五、升級到新版本
----------------
1. 關閉 FMS 視窗。
2. 用新的 rallypilot.exe 取代舊的。data\ 不要動。
3. 啟動 FMS。資料庫需要升級時，會先自動備份到 data\backups\upgrades\。

要退回舊版：關閉 FMS，放回舊的 rallypilot.exe，把 data\backups\upgrades\ 裡升級前的
備份複製成 data\rallypilot.db，並刪除 data\rallypilot.db-wal 和 data\rallypilot.db-shm。


六、忘記管理員密碼
------------------
關閉 FMS，在資料夾空白處按 Shift + 右鍵 →「在終端機中開啟」，執行：

  .\rallypilot.exe -reset-admin

畫面會顯示新密碼一次，登入後請立刻修改。


七、紀錄檔
----------
data\logs\rallypilot.log。每個檔案最多 10 MB，另外保留 5 份舊檔
（rallypilot.log.1 最新）。回報問題時請一併提供。


八、其他啟動參數
----------------
需要改設定時，對 rallypilot.exe 建立捷徑，在「目標」後面加上參數，並確認
「開始位置」是 FMS 資料夾。常用參數：

  -addr :80               網頁改用 80 埠（網址不用加 :8080）
  -data D:\Event2026      資料存到別的資料夾
  -static D:\EventMedia   音效與圖片改用別的資料夾
  -ds-bind 10.0.100.5     Driver Station 使用的場地位址
  -ds-no-station-check    不檢查 DS 位址是否符合隊號（簡易測試網路用）
  -version                顯示版本
