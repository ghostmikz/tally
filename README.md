# Tally

Run a party's screen and speakers from your phone. One laptop drives the monitor and the
speaker; you walk around with your phone and switch slides, videos, pictures, music,
messages and a New Year countdown.

- One `tally.exe` (or `tally` on Linux). Nothing to install on the laptop.
- Phone, tablet and desktop remote in the browser, with a live preview of the screen.
- PowerPoint files turn into slides by themselves on Windows (needs PowerPoint).
- Playlists are folders in `media/music`.
- Works offline. Fonts are bundled.

How to use it: see [README.txt](README.txt), which also ships inside the zip.

## Build

Needs Go 1.22+.

```
./build.sh
```

This writes `dist/Tally-windows.zip` and `dist/Tally-linux.zip`.

Fonts: Unbounded and Onest, both under the SIL Open Font License.
