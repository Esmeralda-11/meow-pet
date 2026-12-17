[中文](./README.md) | English

# MeowPet

Keep a quiet cat—or a whole crew of cats together—in the corner of your screen while you work. Hang out with **Dahei**, the built-in companion cat, or turn photos of your own cat into a desktop pet that walks, hops, naps, and follows your cursor.

No drawing skills, manual background removal, Python, or Node.js required—download, unzip, and double-click on macOS or Windows.

## What You Can Do

- **Solo quiet company, or multi-cat co-screen play**: Renders smoothly at 60 fps by default, with a one-click 24 fps power-saver mode for laptops on battery. When your cats rest or nap, rendering pauses at 0 Hz so idle CPU usage stays near zero. Bring multiple cats onto the same desktop or across monitors at once, and turn on **Perch on Windows** so they can settle onto the top edge of your browser or document window.
- **Easy interactions that stay out of your way**: Brush your cursor over a cat's head for floating hearts, pick it up by the scruff to carry it across monitors, and turn on optional reminders for hydration (60 / 90 min) or bedtime (10 PM–Midnight). If a cat sits over a button you need to click, press `⌥⇧W` (macOS) or `Alt+Shift+W` (Windows) to toggle click-through lock.
- **Turn your own cat into a desktop pet**: Open the built-in browser **Cat Workshop** (closing the tab frees its memory immediately) and pick your pace:
  - **30-Second Single-Image Mode**: Paste one full-body picture and your cat is live on your desktop—breathing gently, draggable across screens, manually placeable on window tops, and pettable with floating hearts (no awkward sliding walk).
  - **16-Pose Studio (expandable up to 40 frames)**: Start with 3 core batches—4 quiet companion poses, 4 reaction poses, and one 16:9 8-frame butterfly-chase run (16 frames total)—for smooth walking and everyday reactions. Add up to 5 optional packs whenever you like: 4-frame yarn play, 4-way cursor gaze, +4 diagonal frames for 8-way gaze, an 8-frame dedicated left walk for asymmetric coats, and a 4-stage jump arc.
- **Free AI image relay with automatic cleanup**: Drop in `1–4` photos of your own cat tagged by angle (Front / Close-up / Right / Left; the dedicated left-walk batch automatically builds a mirrored desaturated silhouette guide). Mix **8 built-in art styles** (Soft Cartoon, Pastel Storybook, Cozy Felt, Retro Pixel, Realistic Sketch, Anime, Crayon, Ink Wash), custom style prompts, or reuse the look of a cat you already made—independently paired with **3 head-to-body proportions** (Chibi, Playful, Natural). Download the reference sheet, copy the prompt into Gemini, ChatGPT, Doubao, or Jimeng, and paste the result back. MeowPet automatically removes solid backgrounds, slices the grid, and normalizes body sizes across every pose.
- **Upload only what you want—never invisible**: Unfilled poses simply do not trigger—no stiff sliding if you skip walking, no swatting at empty air if you skip yarn, no random head snaps without gaze frames. A single walking direction mirrors automatically to both directions. Core interactions like dragging, petting, and landing always work, and every single cell supports replace/paste, horizontal flip, click-to-erase background cleanup (with 20-step undo), individual redraw, or clear—plus automatic gait anomaly hints.
- **Quiet built-in update checker**: Silently checks GitHub Releases in the background (first check 5 seconds after launch, 24-hour cooldown; disable via `MEOW_DISABLE_UPDATE_CHECK=1`). When a newer release is available, a restrained notice appears in the tray menu and Workshop Settings with a one-click browser link to download the latest archive—overwrite the app manually without losing any cats or settings.

## Download & Run

Grab the latest archive from the [**Releases**](https://github.com/Esmeralda-11/meow-pet/releases) page:

- **macOS (Universal: Apple Silicon & Intel)**: Download `MeowPet-macOS-universal.zip`, unzip it, move `MeowPet.app` into **Applications**, and open it. If macOS warns about an unidentified developer on first launch, Control-click the app and choose **Open**, or allow it in **System Settings → Privacy & Security**.
- **Windows 10 / 11 (64-bit)**: Download `MeowPet-Windows-x64.zip`, unzip it, move the `MeowPet` folder to a permanent location (such as `D:\MeowPet`, avoiding the temporary `Downloads` folder), and double-click `MeowPet.exe` inside it (look for the cat icon in the bottom-right system tray). If SmartScreen prompts on first run, click **More info → Run anyway**.

Once running, right-click the cat or click **Open Cat Workshop…** in the menu bar / tray menu (or open `http://127.0.0.1:17920/workshop`) to switch or co-stage multiple cats, create your own, or adjust size, temperament, and reminders.

## About Dahei

The first cat waiting on your desk when you launch MeowPet is **Dahei**, preloaded with a full 40-frame animation set (8-frame walk cycle, 4-frame yarn play, 8-way cursor gaze, and a 4-stage jump).

Dahei was a stray cat I used to feed—we met in July 2021, and he passed away on February 4, 2026. Making him the default companion here is my small way of giving him a cyber afterlife: as long as someone still remembers him, he isn't truly gone.

Once you add your own cats, you can rename, edit, or remove Dahei anytime (the app always keeps at least one cat in your library, and you can restore Dahei with one click from his card menu or the top bar).

## Privacy & Local Storage

- Your custom cats and settings live strictly on your computer (`~/.meow-pet/` on macOS, `%USERPROFILE%\.meow-pet\` on Windows, customizable via `MEOW_PET_HOME`). Nothing is uploaded to external servers.
- This repository contains only the built-in memorial cat Dahei (`assets/templates/dahei/`), so updating the app never overwrites your own cats.

## Optional: AI Assistant Integration (8 Clients Supported, Collapsed by Default)

If you use **Antigravity, Claude Code, Cursor, OpenCode, Codex, Qoder, WorkBuddy, or Doubao**, your primary desktop cat can quietly mirror your assistant's working state (thinking, running tools, awaiting confirmation, finishing a task)—popping an amber or terracotta attention card for confirmations or risky commands that clicks straight back to your IDE or terminal window (and auto-collapses when click-through lock is active). You can also orchestrate multi-cat co-screen lineups or turn cat photos into pets right from chat. Casual users never have to touch this—all options stay tucked inside **Settings → AI Assistant Integration**.

1. Open **Settings → AI Assistant Integration** (`设置 → AI 助手联动`) in Cat Workshop and click **一键接入** (Connect) next to your client (backs up existing configs automatically, detects Magpie-managed configs safely, and disconnects cleanly anytime; Doubao and generic agents provide a zero-placeholder AI self-setup relay prompt, plus a **发一条测试强提醒** button to preview attention cards live).
2. Confirm that **AI 伴读提醒** (AI Companion Alerts) stays checked in the same panel (enabled by default; optionally toggle speech bubbles `头顶气泡文字` or always-on idle status tags `待命时也常驻状态标签`).

<details>
<summary>Manual Setup for All 8 Clients, Multi-Cat MCP Tools & Building from Source (Developers)</summary>

### 8 Supported AI Clients Overview

The standalone `MeowPet` binary includes a built-in stdio MCP server (`mcp`) and fast lifecycle hook (`hook <EventName> --source <client-id>`) with zero Node.js or external script dependencies. Replace the executable path in examples below with your local binary (`/Applications/MeowPet.app/Contents/MacOS/MeowPet` on macOS, or a full path such as `D:\Apps\MeowPet\MeowPet.exe` on Windows):

| Client | Source ID | Config Path (relative to home directory) | Integration Mechanism | Adapter Docs |
| :--- | :--- | :--- | :--- | :--- |
| **Antigravity** | `antigravity` | `.gemini/config/plugins/meow-pet/` | Unified `plugin.json` + MCP + `hooks.json` (with 3-layer tool matchers) | [`adapters/antigravity/`](./adapters/antigravity/) |
| **Claude Code** | `claude-code` | `.claude/settings.json` | 6-event 3-layer `hooks` (`Event -> matcher -> hooks`), plus optional MCP | [`adapters/claude-code/`](./adapters/claude-code/) |
| **Cursor** | `cursor` | `.cursor/mcp.json` + `.cursor/hooks.json` | Standard `mcpServers.meowpet` + `version: 1` 6-event flat hooks | [`adapters/cursor/`](./adapters/cursor/) |
| **OpenCode** | `opencode` | `.config/opencode/opencode.json` + `AGENTS.md` | JSONC top-level `"mcp"` local command array + `AGENTS.md` companion block | [`adapters/opencode/`](./adapters/opencode/) |
| **Codex** | `codex` | `.codex/config.toml` + `.codex/AGENTS.md` | TOML `[mcp_servers.meowpet]` block + `AGENTS.md` 4-node companion block | [`adapters/codex/`](./adapters/codex/) |
| **Qoder** | `qoder` | `.qoder/mcp.json` | Standard JSON `mcpServers.meowpet` | [`adapters/qoder/`](./adapters/qoder/) |
| **WorkBuddy** | `workbuddy` | `.workbuddy/mcp.json` | Standard JSON `mcpServers.meowpet` | [`adapters/workbuddy/`](./adapters/workbuddy/) |
| **Doubao** | `doubao` | One-click zero-placeholder relay prompt in Workshop | Desktop/Office via MCP or `POST http://127.0.0.1:17920/api/event`; Web via image paste | [`adapters/doubao/`](./adapters/doubao/) |

### Key Client Configuration Examples

1. **Claude Code (`~/.claude/settings.json` 3-Layer Hooks)**
   Covers 6 lifecycle events (`SessionStart`, `PreToolUse`, `PostToolUse`, `PermissionRequest`, `Notification`, `Stop`) using the 3-layer `Event -> matcher -> hooks` structure (full 6-event file in `adapters/claude-code/settings-hooks.json`):
   ```json
   {
     "hooks": {
       "PreToolUse": [
         {
           "matcher": ".*",
           "hooks": [
             {
               "type": "command",
               "timeout": 5,
               "command": "\"/Applications/MeowPet.app/Contents/MacOS/MeowPet\" hook PreToolUse --source claude-code"
             }
           ]
         }
       ],
       "PermissionRequest": [
         {
           "matcher": ".*",
           "hooks": [
             {
               "type": "command",
               "timeout": 5,
               "command": "\"/Applications/MeowPet.app/Contents/MacOS/MeowPet\" hook PermissionRequest --source claude-code"
             }
           ]
         }
       ],
       "Stop": [
         {
           "matcher": ".*",
           "hooks": [
             {
               "type": "command",
               "timeout": 5,
               "command": "\"/Applications/MeowPet.app/Contents/MacOS/MeowPet\" hook Stop --source claude-code"
             }
           ]
         }
       ]
     }
   }
   ```
   To control multi-cat staging or import cat sheets directly in Claude Code chat, also register MCP via `claude mcp add meowpet -s user -e MEOW_PET_CLIENT=claude-code -e MEOW_PET_PORT=17920 -- "/Applications/MeowPet.app/Contents/MacOS/MeowPet" mcp`.

2. **Cursor (`~/.cursor/mcp.json` + `~/.cursor/hooks.json`)**
   - MCP server in `~/.cursor/mcp.json` (Qoder `~/.qoder/mcp.json` and WorkBuddy `~/.workbuddy/mcp.json` share the same JSON schema with their respective `MEOW_PET_CLIENT` value):
     ```json
     {
       "mcpServers": {
         "meowpet": {
           "command": "/Applications/MeowPet.app/Contents/MacOS/MeowPet",
           "args": ["mcp"],
           "env": {
             "MEOW_PET_CLIENT": "cursor",
             "MEOW_PET_PORT": "17920"
           }
         }
       }
     }
     ```
   - Single-file flat hooks in `~/.cursor/hooks.json` covering `preToolUse`, `postToolUse`, `postToolUseFailure`, `beforeShellExecution`, `afterShellExecution`, and `stop` (full snippet in `adapters/cursor/hooks.json`):
     ```json
     {
       "version": 1,
       "hooks": {
         "preToolUse": [
           { "command": "\"/Applications/MeowPet.app/Contents/MacOS/MeowPet\" hook preToolUse --source cursor" }
         ],
         "beforeShellExecution": [
           { "command": "\"/Applications/MeowPet.app/Contents/MacOS/MeowPet\" hook beforeShellExecution --source cursor" }
         ],
         "stop": [
           { "command": "\"/Applications/MeowPet.app/Contents/MacOS/MeowPet\" hook stop --source cursor" }
         ]
       }
     }
     ```

3. **OpenCode (`~/.config/opencode/opencode.json` JSONC `mcp` + `AGENTS.md`)**
   OpenCode uses a top-level `"mcp"` key (JSONC comments supported) with `"type": "local"`, a `"command"` array, and `"environment"`, paired with a 4-node companion rule anchor block in `~/.config/opencode/AGENTS.md`:
   ```jsonc
   {
     // ~/.config/opencode/opencode.json
     "mcp": {
       "meowpet": {
         "type": "local",
         "command": ["/Applications/MeowPet.app/Contents/MacOS/MeowPet", "mcp"],
         "enabled": true,
         "environment": {
           "MEOW_PET_CLIENT": "opencode",
           "MEOW_PET_PORT": "17920"
         }
       }
     }
   }
   ```
   Append the companion protocol block to `~/.config/opencode/AGENTS.md` (Codex uses the same anchor block in `~/.codex/AGENTS.md` alongside `[mcp_servers.meowpet]` in `~/.codex/config.toml`; see `adapters/opencode/AGENTS.md`):
   ```markdown
   <!-- >>> meowpet-companion >>> -->
   ## MeowPet 桌面伴读协议
   MeowPet 桌面伴读联动规则（来源 opencode）：仅在 4 个关键节点调用 meow_pet_notify（或 POST http://127.0.0.1:17920/api/event）：1) 开始推理传 status="THINKING"；2) 关键工具或命令阶段切换传 status="WORKING"；3) 等待用户确认或高危命令传 status="ATTENTION" 与 alertLevel="amber"|"terracotta"；4) 任务收尾传 status="DONE"。
   <!-- <<< meowpet-companion <<< -->
   ```

4. **Multi-Cat Co-Screen Orchestration (`meow_pet_switch_cat`)**
   Call `meow_pet_switch_cat` with `name` (or `packId` + `variantId`) and `mode`:
   - `mode: "primary"` (default): brings the target cat onto the desktop as the primary companion cat (receiving AI status bubbles) while keeping other active cats on screen;
   - `mode: "add"`: adds a secondary companion cat onto the desktop alongside the current primary cat;
   - `mode: "replace"`: clears other active cats so only the target cat remains on screen as primary;
   - `mode: "remove"`: sends a specific cat off-screen (at least 1 cat always remains on desk). Full tool specs live in `adapters/SHARED-SKILL.md`.

### Architecture & Building from Source

MeowPet is built with a single Go core and thin native transparent windows (macOS Cocoa + Windows Win32), distributed as a standalone binary with zero runtime dependencies. Newly saved custom packs use the compact `sparse-v3` sprite atlas (packing only uploaded frames with precomputed foot anchors, 100% backward-compatible with legacy `codex-v2-8x11` packs), and settings use `settingsVersion: 4` with `activeCats` as the single source of truth. Bundled Chinese package guides are rendered from a single versioned template (`scripts/README-CN.txt.tmpl`).

- **Build Prerequisites**: Go `1.23+`, Node.js `22+` (plus Xcode Command Line Tools on macOS, or PowerShell 5.1 / 7+ on Windows).
- **Package macOS Universal Archive (`arm64` + `x86_64`)**:
  ```bash
  bash scripts/package-macos.sh
  ```
  Outputs `dist/macos/MeowPet-macOS-universal.zip`.
- **Package Windows 64-bit Portable Archive (with Tight-Cropped Multi-Size Icons & Per-Monitor DPI v2 Manifest)**:
  ```powershell
  pwsh -NoProfile -ExecutionPolicy Bypass -File scripts/package-windows.ps1
  ```
  `scripts/package-windows.ps1` automatically runs `scripts/prepare-desktop-embed.mjs` to generate the tight-cropped Windows icon source (`desktop/winres/app-icon-src.png`) and `desktop/winres/winres.json` (declaring `dpi-awareness: "per monitor v2"`), generates `256/64/48/32/16` multi-resolution PNG icons, invokes `go-winres` (auto-installing `github.com/tc-hib/go-winres@v0.3.3` if missing) to embed the `.syso` PE manifest and icon group into `MeowPet.exe`, stages the folder via `scripts/stage-windows-package.mjs`, and verifies `dist/windows/MeowPet-Windows-x64.zip`.
  > Before running a manual `go build` inside `desktop/` on a fresh clone, first run `node scripts/prepare-desktop-embed.mjs` from the repository root to populate embedded workshop and template assets; on Windows, run `scripts/package-windows.ps1` once beforehand if you also want multi-size icons and `.syso` Per-Monitor DPI v2 manifest resources generated.

</details>

## Credits & Inspiration

MeowPet's desktop companion interactions and optional AI assistant integration were inspired by the open-source projects [`hwt675217/hachimi-pet`](https://github.com/hwt675217/hachimi-pet) and [`Pal-AI-Lab/Coopanion`](https://github.com/Pal-AI-Lab/Coopanion). Thanks to their authors and community contributors.

MeowPet is an independent implementation released under the MIT License.
