[中文](./README.md) | English

# MeowPet

Keep a quiet cat in the corner of your screen while you work. Hang out with **Dahei**, the built-in companion cat, or turn photos of your own cat into a desktop pet that walks, hops, naps, and follows your cursor.

No drawing skills, manual background removal, Python, or Node.js required—download, unzip, and double-click on macOS or Windows.

## What You Can Do

- **Quiet desktop company, or perched on your active window**: Renders smoothly at 60 fps by default, with a one-click 24 fps power-saver mode for laptops on battery. When your cat rests or naps, rendering pauses at 0 Hz so idle CPU usage stays near zero. Turn on **Perch on Windows** and it can settle onto the top edge of your browser or document window.
- **Easy interactions that stay out of your way**: Brush your cursor over its head for floating hearts, pick it up by the scruff to carry it across monitors, and turn on optional reminders for hydration (60 / 90 min) or bedtime (10 PM–Midnight). If your cat ever sits over a button you need to click, press `⌥⇧W` (macOS) or `Alt+Shift+W` (Windows) to toggle click-through lock.
- **Turn your own cat into a desktop pet**: Open the built-in browser **Cat Workshop** (closing the tab frees its memory immediately) and pick your pace:
  - **30-Second Single-Image Mode**: Paste one full-body picture and your cat is live on your desktop—breathing gently, draggable across screens, manually placeable on window tops, and pettable with floating hearts (no awkward sliding walk).
  - **16-Pose Studio (expandable up to 40 frames)**: Start with 3 core batches—4 quiet companion poses, 4 reaction poses, and one 16:9 8-frame butterfly-chase run (16 frames total)—for smooth walking and everyday reactions. Add up to 5 optional packs whenever you like: 4-frame yarn play, 4-way cursor gaze, +4 diagonal frames for 8-way gaze, an 8-frame dedicated left walk for asymmetric coats, and a 4-stage jump arc.
- **Free AI image relay with automatic cleanup**: Mix **8 built-in art styles** (Soft Cartoon, Pastel Storybook, Cozy Felt, Retro Pixel, Realistic Sketch, Anime, Crayon, Ink Wash), custom style prompts, or reuse the look of a cat you already made—independently paired with **3 head-to-body proportions** (Chibi, Playful, Natural). Download the reference sheet, copy the prompt into Gemini, ChatGPT, Doubao, or Jimeng, and paste the result back. MeowPet automatically removes solid backgrounds, slices the grid, and normalizes body sizes across every pose.
- **Upload only what you want—never invisible**: Unfilled poses simply do not trigger—no stiff sliding if you skip walking, no swatting at empty air if you skip yarn, no random head snaps without gaze frames. A single walking direction mirrors automatically to both directions. Core interactions like dragging, petting, and landing always work, and any single frame can be redrawn or cleared anytime.

## Download & Run

Grab the latest archive from the **Releases** page:

- **macOS (Universal: Apple Silicon & Intel)**: Download `MeowPet-macOS-universal.zip`, unzip it, move `MeowPet.app` into **Applications**, and open it. If macOS warns about an unidentified developer on first launch, Control-click the app and choose **Open**, or allow it in **System Settings → Privacy & Security**.
- **Windows 10 / 11 (64-bit)**: Download `MeowPet-Windows-x64.zip`, unzip it, and double-click `MeowPet.exe` (look for the cat icon in the bottom-right system tray). If SmartScreen prompts on first run, click **More info → Run anyway**.

Once running, right-click the cat or click **Open Cat Workshop…** in the menu bar / tray menu (or open `http://127.0.0.1:17920/workshop`) to switch cats, create your own, or adjust size, temperament, and reminders.

## About Dahei

The first cat waiting on your desk when you launch MeowPet is **Dahei**, preloaded with a full 40-frame animation set (8-frame walk cycle, 4-frame yarn play, 8-way cursor gaze, and a 4-stage jump).

Dahei was a stray cat I used to feed—we met in July 2021, and he passed away on February 4, 2026. Making him the default companion here is my small way of giving him a cyber afterlife: as long as someone still remembers him, he isn't truly gone.

Once you add your own cats, you can rename, edit, or remove Dahei anytime (the app always keeps at least one cat in your library, and you can restore Dahei with one click from his card menu or the top bar).

## Privacy & Local Storage

- Your custom cats and settings live strictly on your computer (`~/.meow-pet/packs/` on macOS, `%USERPROFILE%\.meow-pet\packs\` on Windows, customizable via `MEOW_PET_HOME`). Nothing is uploaded to external servers.
- This repository contains only the built-in memorial cat Dahei (`assets/templates/dahei/`), so updating the app never overwrites your own cats.

## Optional: AI Assistant Integration (Collapsed by Default)

If you use **Antigravity, Codex, Qoder, WorkBuddy, or Doubao**, your cat can quietly mirror your assistant's working state (thinking, reading, finishing a task). Casual users never have to touch this—all options stay tucked inside **Settings → AI Assistant Integration**.

1. Open **Settings → AI Assistant Integration** in Cat Workshop and click **Connect** next to your client (backs up existing configs automatically and can be disconnected anytime; Doubao provides a one-click guide).
2. Turn on **Enable Companion Sync** in the same panel and pick whether you want bubbles or compact status tags.

<details>
<summary>Architecture, Manual Setup & Building from Source (Developers)</summary>

### Manual AI Client Setup

The standalone `MeowPet` binary includes a built-in stdio MCP server (`mcp`) and lifecycle hook (`hook`) with no extra scripts or Node.js runtime needed. Point your client to the local executable (`/Applications/MeowPet.app/Contents/MacOS/MeowPet` on macOS, or the full path to `MeowPet.exe` on Windows):

- **MCP Server**: Command `MeowPet`, argument `mcp`
- **Lifecycle Hook**: Command `MeowPet`, arguments `hook <EventName> --source <client-id>` (enable **Enable Companion Sync** in Workshop Settings after manual setup)

See `adapters/` for client-specific instructions.

### Architecture & Building from Source

MeowPet is built with a single Go core and thin native transparent windows (macOS Cocoa + Windows Win32), distributed as a standalone binary with zero runtime dependencies.

- **Package macOS Universal Archive (`arm64` + `x86_64`)**:
  ```bash
  bash scripts/package-macos.sh
  ```
  Outputs `dist/macos/MeowPet-macOS-universal.zip`.
- **Compile & Stage Windows 64-bit Portable Package**:
  ```bash
  node scripts/prepare-desktop-embed.mjs && cd desktop && CGO_ENABLED=0 GOOS=windows GOARCH=amd64 go build -trimpath -ldflags="-H=windowsgui -s -w" -o ../dist/windows/MeowPet.exe . && cd .. && node scripts/stage-windows-package.mjs
  ```
  Outputs to `dist/windows-pkg/MeowPet/`.

</details>

## Credits & Inspiration

MeowPet's desktop companion interactions and optional AI assistant integration were inspired by the open-source projects [`hwt675217/hachimi-pet`](https://github.com/hwt675217/hachimi-pet) and [`Pal-AI-Lab/Coopanion`](https://github.com/Pal-AI-Lab/Coopanion). Thanks to their authors and community contributors.

MeowPet is an independent implementation released under the MIT License.
