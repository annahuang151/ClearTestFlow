# ClearTestFlow User Guide

[繁體中文](user-guide.zh-TW.md)

ClearTestFlow is a visual test tool that runs on your own computer. You chain steps such as "call an API", "use the browser" and "query the database" into a flow, press Run, and see every step's request, response, rows, screenshots and video.

It works with any website, API or database. It is not tied to any particular product.

## Contents

1. [Install and start](#1-install-and-start)
2. [Dashboard](#2-dashboard)
3. [Flows board](#3-flows-board)
4. [Flow editor](#4-flow-editor)
5. [Set up a step](#5-set-up-a-step)
6. [Run and read the result](#6-run-and-read-the-result)
7. [Run report and run history](#7-run-report-and-run-history)
8. [Record browser steps](#8-record-browser-steps)
9. [API library](#9-api-library)
10. [Environments](#10-environments)
11. [Draft flows with AI](#11-draft-flows-with-ai)
12. [Let Claude Code build and run tests (MCP)](#12-let-claude-code-build-and-run-tests-mcp)
13. [Code maps: see how the program runs, then pick where to test](#13-code-maps-see-how-the-program-runs-then-pick-where-to-test)
14. [Test your own project](#14-test-your-own-project)
15. [Troubleshooting](#15-troubleshooting)

---

## 1. Install and start

Double-click `ClearTestFlow.exe` to open the window. Nothing else (no Python) needs to be installed. It needs Windows 10/11 with the WebView2 runtime (built into Windows 11; on Windows 10, install "Microsoft Edge WebView2 Runtime" from Microsoft if the window does not open).

The first browser step downloads Chromium (about 150 MB); later runs reuse it.

All data is kept in the `data/` folder next to `ClearTestFlow.exe`. Keep it out of OneDrive or other synced folders.

The first start also creates:

| Item | What it is |
|---|---|
| Environment "Demo Shop (local)" | Points at the built-in demo shop at http://127.0.0.1:8850/demo. User `demo`, password stored in the secret `password` |
| Flow "Demo · API order lifecycle" | Signs in by API, creates an order, checks the database, pays, and makes sure it cannot be paid twice |
| Flow "Demo · Create order in the browser" | Signs in through the web page, creates an order with the form, then checks the screen and the database |

Run these two samples first to see how ClearTestFlow works.

## 2. Dashboard

![Dashboard](images/en/01-dashboard.png)

- **Top cards**: number of flows (and how many fail), runs today, pass rate over 7 days, average run time.
- **Recent activity**: the last 20 runs of each flow, one square per run. Green passed, red failed, newest on the right. Click a square to open that run.
- **Next steps**: a getting-started checklist. The demo flows do not count: "Build your first flow" is ticked once you create a flow of your own.
- **AI card**: describe what to test and let AI draft a new flow (see [section 11](#11-draft-flows-with-ai)).

Bottom left switches between English and Chinese and between light and dark. The choice is remembered.

## 3. Flows board

![Flows board](images/en/02-flows.png)

Flows are grouped by their last result: **Draft · never run**, **Failing** and **Passing**.

- Search, filter by result or tag (#api, #ui…), and switch between Board and List at the top right.
- The three buttons on each card: duplicate, export as `.cleartestflow.json`, delete.
- **Import file**: bring in a `.cleartestflow.json` someone exported. It first lists the SQL, API calls and browser actions of every step; nothing is saved until you press Import.
- **Draft with AI**: describe a flow in words and let AI draft it.
- **New flow**: an empty flow with only Start and End.

## 4. Flow editor

Click any flow card to open the editor.

![Flow editor](images/en/03-editor.png)

| Area | What it does |
|---|---|
| Top bar | Flow name, last result, environment, "Show browser", record, export, AI, save, run |
| Left "Steps" | Step types. Drag one onto the canvas, or click it to add it after the selected step |
| Left "From library" | APIs from the API library. Dragging one in gives a ready HTTP step |
| Canvas | Steps run along the links from Start to End. Drag from the dot under a node to another node to link them. Select a node and press Delete to remove it |
| Right panel | Flow settings when nothing is selected; the selected step's settings otherwise |

**Flow settings** (right panel, nothing selected):

| Setting | Meaning |
|---|---|
| Stop at the first failed step | When on, steps after a failure are marked Skipped |
| Database changes | "Commit after each step" or "Roll back at the end". Roll back only suits flows made only of database steps |
| Screenshots | Every browser step / only on failure / never |
| Browser wait timeout | How long a browser step waits for an element |
| Record browser video | Records the whole run when the flow has browser steps |
| Flow variables | Fixed values this flow uses |

Shortcuts: `Ctrl + S` saves, `Ctrl + Enter` runs. "Tidy up" at the top left of the canvas lines the steps up.

## 5. Set up a step

Click a step on the canvas. The right panel shows four tabs: Settings, Checks, Save values, Result.

### Settings

![Step settings](images/en/04-step-config.png)

| Step type | What to fill in |
|---|---|
| HTTP request | Method, URL, query, headers, body (json / form / raw), timeout, retries |
| Browser step | Action (open page, click, fill, select, check, press key, check page, read a value, download, upload…), how to find the element (role, label, text, placeholder, testid, css, xpath), target and value |
| SQL query | Which database connection, and the SQL. Several statements are fine; on SQL Server separate batches with `GO` |
| Wait / Set variables / Compare values / Log message | Milliseconds, variable names and values, values to compare, the message |

- A URL can be relative (for example `/api/orders`). It is added to the environment's `baseUrl`.
- "If this step fails" can stop the run or continue.
- "Run only this step" tests the current step on its own.

### Checks

![Checks](images/en/05-step-checks.png)

Each row is one check: **source**, **path**, **condition**, **expected value**.

| Step | Sources you can check |
|---|---|
| HTTP | Status, body, header, time in ms, cookie, text |
| Browser | Text, visible, input value, count, page URL, page title, attribute |
| SQL | Rows, row count, affected rows |

Conditions: equals, not equals, contains, does not contain, greater than, less than, greater or equal, less or equal, exists, does not exist, is empty, is not empty, regex, in list.

Paths look like `token`, `data.items[0].id` or `length` (array length). For SQL rows, `status` is the first row's status column and `rows[2].status` is the third row's.

An HTTP step with no status check fails automatically on a response of 400 or above.

### Save values

![Save values](images/en/06-step-save-values.png)

Saves part of this step's result as a variable that later steps use as `{{name}}`. For example, save the body's `token` as `token` after signing in, then set the next step's header to `Bearer {{token}}`.

### Variables

Click any entry under "Variables you can use" to copy it.

| Write | Means |
|---|---|
| `{{orderId}}` | A value saved by an earlier step, or a flow variable |
| `{{env.baseUrl}}` | An environment variable |
| `{{secret.password}}` | An environment secret. Shown as `******` in logs and reports |
| `{{$uuid}}`, `{{$timestamp}}`, `{{$now(%Y-%m-%d)}}` | A UUID, a timestamp, today's date |
| `{{$today(1)}}`, `{{$today(-1,%Y/%m/%d)}}` | Tomorrow, yesterday (the second argument is the format) |
| `{{$randomInt(1,100)}}`, `{{$randomString(8)}}`, `{{$randomEmail}}` | A random number, string or email |

## 6. Run and read the result

Choose the environment at the top, then press Run. Turn on "Show browser" to watch the browser steps happen.

![Run result](images/en/07-run-result.png)

- Each node shows its status and time as the run goes.
- In the Run panel at the bottom, **Timeline** shows how long each step took and **Log** lists the run messages.
- Click a node, then its Result tab, to see the checks, saved values, the request sent and the response received. HTTP steps can expand their headers, SQL steps list the rows they returned, and browser steps have a screenshot.
- "Open full report" opens the report page for this run.

### When a step fails

![Failed step](images/en/08-run-failed.png)

A failed step turns red, and its Result tab names the check that failed with the expected and the actual value. In the picture the flow expects the order status to be `SHIPPED`, but it is `NEW`. The steps after it are Skipped because of "Stop at the first failed step".

## 7. Run report and run history

![Run report](images/en/11-run-detail.png)

The report shows the time and the number of passed, failed and skipped steps at the top. The timeline is on the left; click any step to see its details and screenshot on the right. "Open flow" and "Run again" are at the top right.

![Video](images/en/12-run-video.png)

Flows with browser steps also have a video of the whole run.

![Runs](images/en/13-runs.png)

Runs lists every run. Filter by result, search by flow name, or delete runs you no longer need.

## 8. Record browser steps

Instead of setting up browser steps one by one, record them.

![Record browser steps](images/en/10-record-ui.png)

1. Press the camera button in the editor's top bar (or "Record browser steps" at the bottom left).
2. Check the start page and press "Start recording".
3. A browser opens. Use your site as you normally would.
4. Close that browser window when you are done. The steps are added after the last step on the canvas.

Clicks, typing, selections and page checks become browser steps. Lines that cannot be converted are counted in a message.

## 9. API library

The API library collects your system's APIs. Drag one into a flow and its URL, headers and body are already filled in. AI drafting also uses the library.

![API library](images/en/14-library.png)

Two ways to collect APIs:

- **Import HAR**: in the browser's developer tools, open Network, right-click and choose "Save all as HAR". Then press "Import HAR" and pick the file.
- **Capture in browser**: ClearTestFlow opens a browser, you use the site, and every API call is recorded.

![Capture API calls](images/en/16-capture-api.png)

"Only hosts containing" takes a list such as `localhost:5170, api.example.com`, so only your own hosts are kept and third-party calls are left out.

The import tidies things up:

- Id-like parts of a URL become `{id}`, and calls to the same API are merged into one entry.
- Headers the browser adds on its own, such as Cookie, User-Agent and Host, are removed.
- An `Authorization` header becomes `Bearer {{token}}`, so the real token is not stored.

![API details](images/en/15-library-detail.png)

Click a row to change its name, group, headers and body, and to see a sample response.

## 10. Environments

An environment says where a flow runs. The same flow can run against a test server or your own machine just by switching environment.

![Environments](images/en/17-environments.png)

| Section | Meaning |
|---|---|
| Variables | `baseUrl` is the start of relative API URLs. `uiUrl` (optional) is the start of browser page URLs; without it `baseUrl` is used. Use any variable as `{{env.NAME}}` |
| Secrets | Passwords, keys and so on. Use them as `{{secret.NAME}}`. They are encrypted by Windows, stored only on this computer in `data/secrets.json`, and are not shown again once saved |
| Database connections | SQL Server, PostgreSQL or SQLite. SQL Server can sign in with your Windows account or a user and password; save the password as a secret first, then pick it. Press Test to make sure it connects |

## 11. Draft flows with AI

Describe what to test in words, and AI drafts a flow from your environment, API library and database structure.

![AI drafting](images/en/09-ai-panel.png)

1. In Settings, add an Anthropic API key (or set `ANTHROPIC_API_KEY` in your system).
2. Open the AI panel from the dashboard, from "Draft with AI" on the Flows page, or with the AI button in the editor.
3. Choose the environment. Pick "Include database schema" if you want AI to write SQL checks.
4. Describe what to test and press "Draft flow" (or `Ctrl + Enter`).
5. Read the draft and "Notes from AI", which list what it assumed or could not find. In the editor you can choose "Replace canvas" or "Append after last step".
6. Press "Put on canvas" or "Create flow", check the settings, then press Run.

Keep in mind:

- AI only drafts. **It does not run the flow**; you press Run.
- AI cannot see your pages. Button text and field labels in browser steps are guesses and often need fixing on the first run. Record the steps first and ask AI to change them: the result is much more accurate.
- Collect your APIs in the library first so AI knows which APIs exist.
- What is sent to the AI: environment variable values, secret **names** (not their values), request and response samples from the API library, table and column names (no data), and the current flow's steps. If a response sample holds sensitive data, delete or edit it in the library before using AI.

## 12. Let Claude Code build and run tests (MCP)

If you already use Claude Code, it can work with ClearTestFlow directly. No separate API key is needed.

Run this once in a terminal (Settings shows the same command with a copy button):

![MCP command in Settings](images/en/18-settings.png)

```powershell
claude mcp add --scope user cleartestflow -- "C:\ClearTestFlow\ClearTestFlow.exe" -mcp
```

Use the path of your `ClearTestFlow.exe`. From then on, in Claude Code in any project, you can say (the ClearTestFlow window does not need to be open; Claude Code starts ClearTestFlow in the background by itself, and if the window is open, the flows it builds and the runs it starts show up there live):

> Use ClearTestFlow to test this: sign in, create an order, then check in the database that it is NEW. Tell me the result.

Claude Code looks up the environment, API library and database structure as needed, builds the flow, runs it and reports the result. The screenshots and video are in ClearTestFlow under Runs.

Tools it can use:

| Tool | Use |
|---|---|
| `cleartestflow_guide` | Step format reference |
| `list_flows`, `get_flow`, `save_flow` | List, read, create or change flows |
| `list_environments`, `list_api_library`, `db_schema` | Look up environments, the API library and database structure |
| `run_flow`, `get_run` | Run a flow (waits until it finishes) and read a result |
| `code_map_guide`, `save_code_map`, `list_code_maps`, `get_code_map` | Draw and read code maps (section 13) |
| `code_map_to_flow` | Turn selected map nodes into a test flow |

Compared with the AI panel in section 11, Claude Code can also read your project's source code, so it gets button text and field names right more often. It also runs the flow, reads the result, fixes the flow and runs it again by itself.

## 13. Code maps: see how the program runs, then pick where to test

A flow shows what a tester does. A code map shows how the program itself runs: from the screen through the API and the code down to the tables, with every error branch. Once you can see the whole path, pick the part to test; the nodes you tick become a test flow.

There are two kinds of map, on two tabs of the Code maps page:

| Tab | Use it when | What the map shows |
|---|---|---|
| Feature path | You want to understand how one feature works end to end | Every path of the feature you name, from its entry points to the tables, including each error |
| Branch changes | A ticket is done and you need to decide what to test | What the branch changed, plus the entry points and tables that run through those changes |

![Code maps list](images/en/19-maps.png)

### Making a map

ClearTestFlow cannot read your code by itself. Claude Code draws the map by reading your project (register MCP first, see section 12). Open Claude Code in your project and say, depending on the tab:

- Feature path: "Use ClearTestFlow to draw a feature map of 'submit a return request': screen, API, code and tables, every error branch, with test steps for each node."
- Branch changes: "Use ClearTestFlow to draw a changes map of this branch against main: mark what changed, with the entry points that reach it and the tables it touches."

Both sentences are also on the page, ready to copy.

### Reading a map

![Feature path map](images/en/20-map-feature.png)

- Columns run left to right: Screen, API, Code, Database, External, Result. Text on an arrow is the condition for that branch, e.g. `qty < 1`.
- Each node shows its file and line. Nodes marked **Entry** are where a test can start (a page, an API, a job).
- A number on a node is how many test steps it carries. **via upstream** means the node has no test of its own and is covered when you test a step before it (usually code logic).
- Click a node to see what it does, its location (copyable), the setup it needs and its suggested test steps.
- When a map has too many nodes, narrow it with the drop-down at the top-left of the canvas: **Changes + one step around** shows only the area around the changes (the default for branch maps over 16 nodes), and **From: <entry>** shows only the paths reachable from that entry. Next to it you see how many nodes are shown out of the total.

### Location check

AI often gets line numbers a few lines off, so each node also quotes the code on that line. When a map is saved, ClearTestFlow opens the file and looks for that line:

- Found, but at another line → the line number is corrected.
- File not found, quoted line not found, line past the end of the file, or no code quoted → the location on the node is struck through in red, the node says why, and the right panel shows **Location not confirmed for n node(s)**. Ask Claude Code to redraw those nodes.

### Behavior to confirm

If Claude Code thinks some behavior may not be intended (say, "any signed-in user can read other users' orders"), it marks the node purple as **To confirm** and writes the question.

- **Behavior to confirm** on the right lists every question. **Copy as list** gives you a list to paste to whoever owns the spec.
- The tests on these nodes check what the code does now, not what it should do, so they are left out of generated flows by default. Once confirmed, tick **Include n node(s) to confirm** at the bottom right to add them.

### Conditions and test environment

- Some tests only pass with certain data in place (for example "the stock must be set to 1 first"). These nodes are marked **Condition**; click one to read it. When selected, the conditions are listed at the bottom right and written into the generated flow's description.
- **Test environment** on the right: if Claude Code described the environment the tests need (URL, user name and so on), a **Create this environment** button creates it on the Environments page, and flows made from the map use it by default. The AI never fills in passwords; add them on the Environments page afterwards.

### Spec vs code (OpenSpec)

If your project has spec files (for example OpenSpec's `openspec/changes/<name>/specs/**/spec.md`), ask Claude Code to read them while drawing. The right panel then gets a **Spec vs code** section:

- **In the spec, not found in the code**: maybe not built yet, or built somewhere the map does not show.
- **Changed in the code, not in the spec** (branch maps only): out of scope or missing from the spec; worth a regression test. These nodes are marked **Not in spec**.
- Click a requirement to read its scenarios (GIVEN / WHEN / THEN). Node tests use the spec's THEN as the expected result.

![Spec vs code](images/en/23-map-spec.png)

Without spec files the map still works; this section just does not appear.

### Branch changes map

![Branch changes map](images/en/21-map-changes.png)

- Changed nodes have a colored left edge: green added, orange modified, red removed. Unchanged nodes are faded; they are there to show how the path connects.
- Click a changed node to read **what changed**: how the behavior differs now, not the code diff.
- **Changed files** on the right lists every file the branch changed and the nodes it maps to. Files that map to no node (tests, config) are listed too, so nothing is dropped silently.
- The map remembers the commit it was drawn from. If the code gets new commits, a yellow banner appears at the top; ask Claude Code to redraw it.

### Choosing what to test

- Tick the circle at the top-left of a node to select it. Or use **Select from here down** / **Only this one** on the right, or **Select all testable**, **Select changed** and **Changed + everything after** above the canvas.
- The bottom right lists the selected nodes, how many steps they make and which nodes have no direct test.
- **Run setup steps first** puts setup such as signing in at the start, once each.
- If you select a node marked **To confirm**, an **Include n node(s) to confirm** checkbox appears. It is off by default.
- **Create test flow** builds a new flow in the order the program runs and opens it. Run it as in section 6.

![Flow created from a map](images/en/22-map-to-flow.png)

> Claude Code works the map out from the code, so it can miss things like dynamically built SQL or a stored procedure that calls another one. Whatever it was unsure about goes into **Notes** on the right; read them when you review the map.

## 14. Test your own project

Say your site runs at `http://localhost:5173` and its API at `http://localhost:5170`:

1. **Create an environment**: Environments → New environment.
   - Variables: `baseUrl` = `http://localhost:5170`, `uiUrl` = `http://localhost:5173`, `username` = a test user
   - Secret: `password` = the test password
   - Add a database connection if you want to check data, and press Test
   - Press Save
2. **Collect the APIs**: API Library → Capture in browser. URL `http://localhost:5173`, "Only hosts containing" `localhost:5170`. Sign in, use the feature you want to test, press Finish.
3. **Build the flow**, any of these ways:
   - New flow, drag APIs in from "From library", and link token and ids with Save values
   - Record the screen actions with "Record browser steps"
   - Draft it with AI, or ask Claude Code to build it over MCP
4. **Add checks** to each step, and SQL steps to confirm the database where needed.
5. **Run**: choose the new environment and press Run. If something fails, click the red step and read its Result tab.

Environments, secrets and runs are stored in ClearTestFlow's `data/` folder, not in your project.

## 15. Troubleshooting

| Problem | Fix |
|---|---|
| The window does not open, or says WebView2 cannot start | Install Microsoft's "Microsoft Edge WebView2 Runtime", then open ClearTestFlow again |
| The demo shop cannot be reached (another program uses port 8850) | Close that program, or set the environment variable `CLEARTESTFLOW_DEMO_PORT` to another port and change `baseUrl` of the "Demo Shop (local)" environment to match |
| Browser steps say no browser was found | Check the internet connection and run again; ClearTestFlow downloads Chromium again |
| A SQL Server named instance (such as `localhost\SQLEXPRESS`) cannot be reached | Local instances connect through shared memory automatically. For another computer, start the "SQL Server Browser" service there, or write `host,port` in the server box (for example `db01,1433`) |
| A browser step cannot find an element | Turn on "Show browser" to watch the page. Prefer finding elements by label or by role and name over css. You can also raise "Browser wait timeout" in the flow settings |
| Start the demo shop data over | Send a POST to `http://127.0.0.1:8850/demo/api/reset`, or close ClearTestFlow and delete `data/demo.db` |
| Back up or move to another computer | Copy the whole `data/` folder. Secrets can only be read by the same Windows user on the original computer, so enter them again under Environments, and the AI key in Settings |
| Refresh the screenshots in this guide | Close ClearTestFlow, then run `python docs\make_screenshots.py` (needs Go and the Python playwright package). It starts a separate ClearTestFlow on temporary data and does not touch yours |
