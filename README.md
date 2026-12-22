# MuteArt v3.2

**Dota 2 minimap drawing tool** · Windows 10/11 x64 · Created by [Hikillme](https://github.com/Hikillme)

[Windows download](https://github.com/Hikillme/MuteArt-Dota-2/releases) · [Инструкция на русском](docs/README.ru.md) · [Build from source](#build) · [MIT license](LICENSE)

MuteArt draws short messages on the Dota 2 minimap. Its stroke font supports Cyrillic and Latin letters, digits and punctuation. Preview a message in the app to see how it fits before drawing it in the game.

<p align="center">
  <img src="Preview/Menu.png" width="48%" alt="MuteArt settings with the default Cyrillic text preview">
  <img src="Preview/Text.png" width="48%" alt="Local text preview showing a longer word at a smaller font size">
</p>

## Usage

1. Under **Releases**, download `MuteArt-Dota-2-v3.2-Windows-x64.zip`. Extract the ZIP and run `MuteArt_v3_2.exe`. The v1.1 executable in the repository root is an older build.
2. Click **БАЗА**, type a word and press **Enter**. Click **Проверить** to replay it inside the preview without moving the mouse.
3. In a Dota 2 practice session, point to the top-left corner of the minimap and press **F6**. Then point to the bottom-right corner and press **F7**. Leave the border and buttons outside the selection.
4. Press **Enter**, type a short message and press **Enter** again. Release **Ctrl** and the left mouse button. Keep the mouse still while MuteArt draws. Press **Esc** to stop.

> **Dota 2 chat also receives what you type.** Use the local preview to try a message without sending it to chat.

## Controls

| Key | Action |
| --- | --- |
| **F2** / **F3** | Decrease or increase the requested font size by 2 px (22–64 px) |
| **F4** | Choose the font size automatically |
| **F6** / **F7** | Mark the top-left and bottom-right corners of the minimap |
| **F8** | Reset minimap calibration |
| **Esc** | Cancel text entry, calibration or drawing |
| **Alt+Tab** | Stop drawing and keep unfinished input |
| **F9** | Exit MuteArt |

## How it works

The app tracks keystrokes between two presses of **Enter** while `dota2.exe` is in the foreground. It draws by moving the pointer and simulating **Ctrl** and left mouse button presses. The app does not read the chat history or capture the game screen. Type directly, as pasting with **Ctrl+V** cancels the drawing.

By default, MuteArt estimates the position of a bottom-left minimap from the game window. Recalibrate if you move the map to the right or change the interface scale. Settings are stored in `%LOCALAPPDATA%\DotaMapWriter\config.json`.

<details>
<summary>View the stroke font</summary>

![Cyrillic and Latin glyphs, digits, punctuation and sample words](Preview/Font.png)

</details>

## Build

The current Go module is in [src](src/). Older Go files in the repository root are separate versions. From the repository root, run these commands in PowerShell on Windows x64 with Go 1.20 or newer.

```powershell
cd src
go vet ./...
go test -buildvcs=false -count=1 -v ./...
go build -buildvcs=false -trimpath -ldflags="-H=windowsgui -s -w" -o MuteArt_v3_2.exe .
```

The output is `src/MuteArt_v3_2.exe`. Keep [version_windows_amd64.syso](src/version_windows_amd64.syso) alongside the Go files to embed the version and author from [version.rc](src/version.rc).

The [Windows x64 workflow](.github/workflows/windows.yml) runs manually from **Actions → Windows x64 → Run workflow**. It runs the tests and packages the EXE, Russian user guide and license. These tests simulate input without starting Dota 2.

## Credits

Created by [Hikillme](https://github.com/Hikillme) · [MIT license](LICENSE) · [Заметки к версии 3.2](docs/release-v3.2.md)
