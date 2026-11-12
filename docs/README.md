# RallyPilot FMS documentation / 文件

RallyPilot FMS is a field management system for FRC off-season events: one executable, a browser UI, and a main SQLite database plus a separate telemetry database per event.

RallyPilot FMS 是給 FRC 季外賽使用的場地管理系統：一個執行檔、瀏覽器操作介面，每場活動有一個主要 SQLite 資料庫和一個獨立的遙測資料庫。

| 中文（繁體） | English |
|---|---|
| [1. 安裝與啟動](zh-TW/01-install.md) | [1. Install and start](en/01-install.md) |
| [2. 活動準備](zh-TW/02-event-setup.md) | [2. Event setup](en/02-event-setup.md) |
| [3. 場地網路與設備](zh-TW/03-field-network.md) | [3. Field network and devices](en/03-field-network.md) |
| [4. 比賽流程](zh-TW/04-running-matches.md) | [4. Running matches](en/04-running-matches.md) |
| [5. 場邊平板](zh-TW/05-tablets.md) | [5. Field tablets](en/05-tablets.md) |
| [6. 聯盟選擇、聯盟賽與頒獎](zh-TW/06-playoffs-awards.md) | [6. Alliance selection, playoffs and awards](en/06-playoffs-awards.md) |
| [7. 顯示器](zh-TW/07-displays.md) | [7. Displays](en/07-displays.md) |
| [8. 上傳與報表](zh-TW/08-publishing-reports.md) | [8. Publishing and reports](en/08-publishing-reports.md) |
| [9. 故障與復原](zh-TW/09-recovery.md) | [9. Faults and recovery](en/09-recovery.md) |
| [10. 開發](zh-TW/10-development.md) | [10. Development](en/10-development.md) |

The operator UI is in Traditional Chinese; audience screens and printed reports are in English. The English pages quote the Chinese labels so you can find each control on screen.

操作介面是繁體中文，觀眾畫面和列印報表是英文。

Protocol references for device builders are in [`api/`](../api): the field stream WebSocket, the station node protocol and the PLC Modbus map.
