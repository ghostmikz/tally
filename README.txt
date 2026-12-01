TALLY
=====

Control the party screen and speakers from your phone.

START
1. Put your files in the "media" folder next to the app:
     media/music    songs (mp3, m4a, wav, flac, ogg)
                    make a folder per playlist: media/music/Dinner,
                    media/music/Dancing ... each folder is a playlist
     media/videos   videos (mp4 is safest, webm also works)
     media/images   pictures (jpg, png, webp, gif)
     media/slides   PowerPoint files (.pptx), or folders of slide images
     media/sounds   short sound effects (applause, drum roll...)
   Subfolders are fine.
2. Connect the laptop and your phone to the same Wi-Fi (a phone hotspot works).
3. Double-click tally.exe (Linux: ./tally).
   - Windows may say "Windows protected your PC": click More info, then Run anyway.
   - If Windows asks about the firewall: click Allow.
4. The show screen opens full-screen. Scan the QR code with your phone.
   The 4-digit code is in the black window (and in settings.json).
5. Keep the black window open during the party. Closing it stops everything.

POWERPOINT
- Drop the .pptx in media/slides. The app turns it into slides by itself
  using PowerPoint (needs PowerPoint installed). It takes a few seconds per file.
- If you edit the .pptx later, press "Rescan media" on the phone.
- Animations, transitions and videos inside slides do not carry over.
  Put those videos in media/videos and play them from the Media tab.
- No PowerPoint? In PowerPoint/Google Slides export the slides as PNG images
  and put them in a folder inside media/slides (one folder = one slideshow).

SECOND MONITOR / PROJECTOR
- Easiest: press Win+P and pick "Second screen only" or "Duplicate".
- To keep the laptop screen free ("Extend"), set show_window_x in
  settings.json to the laptop screen width (for example 1920), then restart.
  Or on Windows, open the show screen, press Win+Shift+Right Arrow.

LAPTOP KEYS (if your phone dies, click the show screen first)
  Right / Left arrows   next / previous slide
  B                     blackout
  M / N                 music play-pause / next song
  Space                 video play-pause
  C                     clear the screen
  W                     QR welcome screen
  F                     fullscreen on/off
  Alt+F4                close the show screen

TIPS
- Test everything once with the real speaker and monitor before the party.
- Plug the laptop in. Turn off sleep in Windows power settings.
- Set your phone's screen timeout longer, or the remote will lock.
- If there is no sound on the show screen, click it once on the laptop.

settings.json
  port              network port (default 8080)
  remote_code       code the phone needs
  open_show_window  open the show screen on start (true/false)
  show_window_x/y   where the show window opens (for a second monitor)
  browser           full path to a browser if Edge/Chrome is not found
