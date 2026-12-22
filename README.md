<img src="assets/logo-256.png" width="72" alt="ClearTestFlow logo">

# ClearTestFlow

本機視覺化測試工具：把 API 呼叫、瀏覽器操作、SQL 查詢接成一張流程圖，執行時即時看到每一步的結果。
A local, visual test tool: chain API calls, browser steps and SQL checks into a flow and watch each step run live.

不綁任何特定系統，任何網頁 / API / 資料庫都能測。
Not tied to any product: use it for any web app, API or database.

**使用說明 / User guide:** [繁體中文](docs/user-guide.zh-TW.md) · [English](docs/user-guide.en.md)

## 啟動 / Start

雙擊 `ClearTestFlow.exe`。需要 Windows 10/11(WebView2 執行環境，Windows 11 內建)。第一次跑瀏覽器步驟會自動下載 Chromium(約 150 MB)。
Double-click `ClearTestFlow.exe`. Needs Windows 10/11 with the WebView2 runtime (built into Windows 11). The first browser step downloads Chromium (about 150 MB).

第一次啟動會建立範例環境「Demo Shop (local)」和兩個範例流程，對內建的小商店 http://127.0.0.1:8850/demo 執行，帳號 `demo`、密碼存在環境的 secret `password`。
The first start seeds a "Demo Shop (local)" environment and two sample flows that run against the built-in shop at http://127.0.0.1:8850/demo (user `demo`, password stored as the environment secret `password`).

### 從原始碼建置 / Build from source

需要 Go 1.26+ 和 Node.js。/ Needs Go 1.26+ and Node.js.

```powershell
.\build.bat
```

前端開發 / Frontend dev: `go build -tags dev -o cleartestflow-dev.exe .` → `.\cleartestflow-dev.exe -serve 8859`,再 `cd web; npm run dev`(vite proxy 指到 8859)。dev 版才有 `-serve`,正式版沒有 HTTP 介面。
Frontend dev: build with `-tags dev`, run `cleartestflow-dev.exe -serve 8859`, then `cd web; npm run dev` (proxy to 8859). Only dev builds have `-serve`; the release exe opens no HTTP port for its UI.

## 步驟類型 / Step types

| 類型 Type | 用途 Use |
|---|---|
| HTTP | 呼叫 API，檢查 status / body / header,取值存成變數 · Call an API, check status/body/headers, save values |
| 瀏覽器 Browser | Playwright 開頁、點擊、輸入、檢查畫面，每步截圖+錄影 · Open, click, fill, assert; screenshots and video |
| SQL | SQL Server / PostgreSQL / SQLite 查詢或修改，可設 rollback · Query or change data, optional rollback |
| 工具 Utility | 等待、設定變數、比對、寫紀錄 · Wait, set variable, assert, log |

變數寫法 / Variables: `{{name}}`, `{{env.baseUrl}}`, `{{secret.password}}`, `{{$uuid}}`, `{{$now(yyyy-MM-dd)}}`, `{{$randomInt(1,9)}}`.

## 建立流程的方式 / Ways to build a flow

- 從左側面板拖步驟到畫布 · Drag steps from the palette
- API 庫：匯入 HAR 或「擷取 API」錄下瀏覽器流量 · API library: import a HAR file or capture traffic
- 錄製瀏覽器操作(Playwright codegen)轉成步驟 · Record browser actions into steps
- AI 擬流程：在 設定 填 Anthropic API key,用文字描述要測什麼 · AI drafting: add an Anthropic API key in Settings, then describe the test

## 程式地圖 / Code maps

讓 Claude Code 讀你的專案，把一個功能(或一個 branch 的改動)從畫面、API、程式到資料表畫成地圖，勾選要測的格子就能產生測試流程。
Claude Code reads your project and draws how a feature (or a branch's changes) runs from screen to API, code and tables; tick the nodes to test and ClearTestFlow builds the flow.

## 給 AI 助手用(MCP)/ MCP for coding assistants

執行一次，之後任何專案的 Claude Code 都能用。助理會自己在背景啟動 `ClearTestFlow.exe -mcp`,不用先開視窗；視窗開著的話，助理建的流程和跑的測試會即時出現。
Run once; Claude Code in any project can then use it. The assistant starts `ClearTestFlow.exe -mcp` in the background by itself; if the window is open, the flows it builds and the runs it starts show up live.

```powershell
claude mcp add --scope user cleartestflow -- "C:\ClearTestFlow\ClearTestFlow.exe" -mcp
```

路徑換成你放 ClearTestFlow.exe 的位置;設定 頁會顯示正確的指令。/ Use the path of your ClearTestFlow.exe; Settings shows the exact command.

提供 list/get/save flow、run_flow、get_run、db_schema、save_code_map、code_map_to_flow 等工具。
Tools include list/get/save flow, run_flow, get_run, db_schema, save_code_map and code_map_to_flow.

## 資料 / Data

全部存在 ClearTestFlow.exe 旁邊的 `data/`(JSON 檔),可用 `-data <資料夾>` 或環境變數 `CLEARTESTFLOW_DATA` 改位置；建議不要放在 OneDrive 同步資料夾。密碼類 secret 和 AI 金鑰用 Windows 加密(DPAPI)後才存檔，只有這台電腦的同一個 Windows 使用者讀得到；搬到別台電腦要重新輸入。執行紀錄裡會遮成 `******`。
Everything lives in `data/` next to ClearTestFlow.exe as JSON; change it with `-data <folder>` or `CLEARTESTFLOW_DATA` (keep it out of OneDrive-synced folders). Secrets and the AI key are encrypted with Windows DPAPI before they are saved: only the same Windows user on the same computer can read them, so enter them again after moving to another computer. They are masked in run logs.

視窗和 MCP 是兩個程式，共用同一個資料夾：寫檔有鎖和版本號，同一個流程被兩邊同時改時，後存的會被擋下並提示重新載入。
The window and the MCP server are two processes sharing one folder: writes are locked and versioned, so if both change the same flow, the later save is refused with a hint to reload.

## 安全 / Safety

流程可以執行 SQL、呼叫 API、操作瀏覽器，等於在你的電腦上跑程式。匯入檔案時會先列出每一步的內容，看得懂再匯入；不要拿正式環境來試。
A flow can run SQL, call APIs and drive a browser, so treat one like a program. Importing a file first lists what every step does; import only what you understand, and do not try flows on a production environment.

## 測試 / Tests

```powershell
go test ./...
```

## 授權 / License

[MIT](LICENSE)

- `internal/webview2` 修改自 / is a modified copy of [jchv/go-webview2](https://github.com/jchv/go-webview2) (MIT, 見 / see `internal/webview2/LICENSE`).
- `web/dist` 內含 / bundles React, React Flow (MIT), Lucide (ISC) and the Inter font (SIL OFL 1.1).
- 其他 Go 套件列在 `go.mod`,各自依其授權。/ Other Go modules are listed in `go.mod` under their own licenses.
