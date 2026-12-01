package main

import (
	"bytes"
	"context"
	"crypto/sha1"
	"encoding/hex"
	"fmt"
	"image"
	"image/color"
	"image/jpeg"
	"image/png"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"time"

	_ "image/gif"

	_ "golang.org/x/image/bmp"
	"golang.org/x/image/draw"
	_ "golang.org/x/image/webp"
	"rsc.io/qr"
)

type thumbEntry struct {
	mod  int64
	data []byte
}

var (
	thumbMu    sync.Mutex
	thumbCache = map[string]thumbEntry{}
	thumbSem   = make(chan struct{}, 2)
)

func handleThumb(w http.ResponseWriter, r *http.Request) {
	p := r.URL.Query().Get("p")
	if !libHas(p) {
		http.NotFound(w, r)
		return
	}
	full := filepath.Join(mediaDir, filepath.FromSlash(p))
	info, err := os.Stat(full)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	mod := info.ModTime().UnixNano()
	thumbMu.Lock()
	e, ok := thumbCache[p]
	thumbMu.Unlock()
	if !ok || e.mod != mod {
		data, err := diskThumb(p, info.Size(), mod, full)
		if err != nil {
			http.Redirect(w, r, "/media/"+p, http.StatusFound)
			return
		}
		e = thumbEntry{mod, data}
		thumbMu.Lock()
		if len(thumbCache) > 800 {
			thumbCache = map[string]thumbEntry{}
		}
		thumbCache[p] = e
		thumbMu.Unlock()
	}
	w.Header().Set("Content-Type", "image/jpeg")
	w.Header().Set("Cache-Control", "max-age=600")
	w.Write(e.data)
}

func makeThumb(full string) ([]byte, error) {
	raw, err := os.ReadFile(full)
	if err != nil {
		return nil, err
	}
	src, format, err := image.Decode(bytes.NewReader(raw))
	if err != nil {
		return nil, err
	}
	o := 1
	if format == "jpeg" {
		o = jpegOrientation(raw)
	}
	b := src.Bounds()
	w := 400
	h := w * b.Dy() / max(1, b.Dx())
	if h > 600 {
		h = 600
		w = h * b.Dx() / max(1, b.Dy())
	}
	dst := image.NewRGBA(image.Rect(0, 0, max(1, w), max(1, h)))
	draw.Draw(dst, dst.Bounds(), image.NewUniform(color.Black), image.Point{}, draw.Src)
	draw.ApproxBiLinear.Scale(dst, dst.Bounds(), src, b, draw.Over, nil)
	out := orient(dst, o)
	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, out, &jpeg.Options{Quality: 78}); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

func handleQRPNG(w http.ResponseWriter, r *http.Request) {
	if !isLocal(r) && !authorized(r) {
		http.Error(w, "no", 401)
		return
	}
	link := remoteLink()
	list := currentAddrs()
	if i, err := strconv.Atoi(r.URL.Query().Get("i")); err == nil && i >= 0 && i < len(list) {
		link = linkFor(list[i])
	}
	code, err := qr.Encode(link, qr.M)
	if err != nil {
		http.Error(w, err.Error(), 500)
		return
	}
	code.Scale = 12
	w.Header().Set("Content-Type", "image/png")
	w.Header().Set("Cache-Control", "no-cache")
	img, err := png.Decode(bytes.NewReader(code.PNG()))
	if err != nil {
		w.Write(code.PNG())
		return
	}
	png.Encode(w, img)
}

func printQR(text string) {
	code, err := qr.Encode(text, qr.L)
	if err != nil {
		return
	}
	n := code.Size
	black := func(x, y int) bool {
		if x < 0 || y < 0 || x >= n || y >= n {
			return false
		}
		return code.Black(x, y)
	}
	var sb strings.Builder
	for y := -2; y < n+2; y += 2 {
		sb.WriteString("    ")
		for x := -2; x < n+2; x++ {
			top, bot := black(x, y), black(x, y+1)
			switch {
			case !top && !bot:
				sb.WriteRune('█')
			case top && bot:
				sb.WriteRune(' ')
			case top:
				sb.WriteRune('▄')
			default:
				sb.WriteRune('▀')
			}
		}
		sb.WriteString("\n")
	}
	fmt.Print(sb.String())
}

func openShowWindow() {
	url := fmt.Sprintf("http://localhost:%d/show", port)
	profile := filepath.Join(baseDir, ".show-browser")
	sx, sy := settings.ShowWindowX, settings.ShowWindowY
	if sx == 0 && sy == 0 {
		if x, y, ok := secondScreen(); ok {
			sx, sy = x, y
			fmt.Println("  Found a second screen. The show screen opens there.")
		}
	}
	chromeArgs := func() []string {
		args := []string{
			"--user-data-dir=" + profile,
			"--no-first-run",
			"--no-default-browser-check",
			"--autoplay-policy=no-user-gesture-required",
			"--disable-features=Translate,msEdgeTranslate",
			"--disable-session-crashed-bubble",
			"--hide-crash-restore-bubble",
			fmt.Sprintf("--window-position=%d,%d", sx, sy),
			"--kiosk",
		}
		return args
	}

	var candidates []string
	if settings.Browser != "" {
		candidates = append(candidates, settings.Browser)
	}
	if runtime.GOOS == "windows" {
		for _, env := range []string{"ProgramFiles(x86)", "ProgramFiles", "LocalAppData"} {
			base := os.Getenv(env)
			if base == "" {
				continue
			}
			candidates = append(candidates,
				filepath.Join(base, "Microsoft", "Edge", "Application", "msedge.exe"),
				filepath.Join(base, "Google", "Chrome", "Application", "chrome.exe"))
		}
	} else {
		for _, n := range []string{"chromium", "chromium-browser", "google-chrome", "google-chrome-stable", "microsoft-edge", "brave-browser"} {
			if p := findTool(n); p != "" {
				candidates = append(candidates, p)
			}
		}
	}
	for _, c := range candidates {
		if _, err := os.Stat(c); err != nil {
			continue
		}
		low := strings.ToLower(filepath.Base(c))
		if strings.Contains(low, "firefox") {
			if startFirefox(c, url) == nil {
				return
			}
			continue
		}
		args := chromeArgs()
		if strings.Contains(low, "msedge") {
			args = append(args, "--edge-kiosk-type=fullscreen")
		}
		args = append(args, url)
		if cmd := exec.Command(c, args...); cmd.Start() == nil {
			go cmd.Wait()
			fmt.Println("  Opened the show screen in", filepath.Base(c), "(press Alt+F4 on the laptop to close it)")
			return
		}
	}
	if ff := findTool("firefox"); ff != "" {
		if startFirefox(ff, url) == nil {
			return
		}
	}
	var cmd *exec.Cmd
	switch runtime.GOOS {
	case "windows":
		cmd = exec.Command("rundll32", "url.dll,FileProtocolHandler", url)
	case "darwin":
		cmd = exec.Command("open", url)
	default:
		cmd = exec.Command("xdg-open", url)
	}
	if cmd.Start() != nil {
		fmt.Println("  Open this on the laptop for the show screen:", url)
	} else {
		fmt.Println("  Opened the show screen in your browser. Press F11 for fullscreen and click once to allow sound.")
	}
}

func startFirefox(bin, url string) error {
	profile := filepath.Join(baseDir, ".show-firefox")
	os.MkdirAll(profile, 0o755)
	prefs := `user_pref("media.autoplay.default", 0);
user_pref("media.autoplay.blocking_policy", 0);
user_pref("browser.shell.checkDefaultBrowser", false);
user_pref("browser.aboutwelcome.enabled", false);
user_pref("datareporting.policy.dataSubmissionPolicyBypassNotification", true);
user_pref("browser.sessionstore.resume_from_crash", false);
user_pref("toolkit.telemetry.reportingpolicy.firstRun", false);
user_pref("trailhead.firstrun.didSeeAboutWelcome", true);
`
	os.WriteFile(filepath.Join(profile, "user.js"), []byte(prefs), 0o644)
	err := exec.Command(bin, "--profile", profile, "--no-remote", "--kiosk", url).Start()
	if err == nil {
		fmt.Println("  Opened the show screen in Firefox (press Alt+F4 on the laptop to close it)")
	}
	return err
}

func jpegOrientation(b []byte) int {
	if len(b) < 4 || b[0] != 0xFF || b[1] != 0xD8 {
		return 1
	}
	i := 2
	for i+4 <= len(b) {
		if b[i] != 0xFF {
			return 1
		}
		marker := b[i+1]
		size := int(b[i+2])<<8 | int(b[i+3])
		if marker == 0xDA || size < 2 || i+2+size > len(b) {
			return 1
		}
		seg := b[i+4 : i+2+size]
		if marker == 0xE1 && len(seg) > 14 && string(seg[:6]) == "Exif\x00\x00" {
			t := seg[6:]
			var u16 func([]byte) int
			var u32 func([]byte) int
			switch string(t[:2]) {
			case "II":
				u16 = func(x []byte) int { return int(x[0]) | int(x[1])<<8 }
				u32 = func(x []byte) int { return int(x[0]) | int(x[1])<<8 | int(x[2])<<16 | int(x[3])<<24 }
			case "MM":
				u16 = func(x []byte) int { return int(x[1]) | int(x[0])<<8 }
				u32 = func(x []byte) int { return int(x[3]) | int(x[2])<<8 | int(x[1])<<16 | int(x[0])<<24 }
			default:
				return 1
			}
			off := u32(t[4:8])
			if off+2 > len(t) {
				return 1
			}
			n := u16(t[off : off+2])
			for k := 0; k < n; k++ {
				e := off + 2 + k*12
				if e+12 > len(t) {
					return 1
				}
				if u16(t[e:e+2]) == 0x0112 {
					if v := u16(t[e+8 : e+10]); v >= 1 && v <= 8 {
						return v
					}
					return 1
				}
			}
			return 1
		}
		i += 2 + size
	}
	return 1
}

func orient(src image.Image, o int) image.Image {
	if o <= 1 || o > 8 {
		return src
	}
	b := src.Bounds()
	w, h := b.Dx(), b.Dy()
	swap := o >= 5
	dw, dh := w, h
	if swap {
		dw, dh = h, w
	}
	dst := image.NewRGBA(image.Rect(0, 0, dw, dh))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			var dx, dy int
			switch o {
			case 2:
				dx, dy = w-1-x, y
			case 3:
				dx, dy = w-1-x, h-1-y
			case 4:
				dx, dy = x, h-1-y
			case 5:
				dx, dy = y, x
			case 6:
				dx, dy = h-1-y, x
			case 7:
				dx, dy = h-1-y, w-1-x
			case 8:
				dx, dy = y, w-1-x
			}
			dst.Set(dx, dy, src.At(b.Min.X+x, b.Min.Y+y))
		}
	}
	return dst
}

func diskThumb(p string, size, mod int64, full string) ([]byte, error) {
	sum := sha1.Sum([]byte(fmt.Sprintf("%s|%d|%d", p, size, mod)))
	dir := filepath.Join(baseDir, ".cache", "thumbs")
	file := filepath.Join(dir, hex.EncodeToString(sum[:])+".jpg")
	if b, err := os.ReadFile(file); err == nil && len(b) > 0 {
		return b, nil
	}
	thumbSem <- struct{}{}
	data, err := makeThumb(full)
	<-thumbSem
	if err != nil {
		return nil, err
	}
	if os.MkdirAll(dir, 0o755) == nil {
		os.WriteFile(file, data, 0o644)
	}
	return data, nil
}

const screensScript = `Add-Type -AssemblyName System.Windows.Forms
[System.Windows.Forms.Screen]::AllScreens | ForEach-Object { "{0} {1} {2}" -f [int]$_.Primary, $_.Bounds.X, $_.Bounds.Y }`

func secondScreen() (int, int, bool) {
	if runtime.GOOS != "windows" {
		return 0, 0, false
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, "powershell", "-NoProfile", "-Command", screensScript)
	hideWindow(cmd)
	out, err := cmd.Output()
	if err != nil {
		return 0, 0, false
	}
	for _, line := range strings.Split(string(out), "\n") {
		var primary, x, y int
		if n, _ := fmt.Sscanf(strings.TrimSpace(line), "%d %d %d", &primary, &x, &y); n == 3 && primary == 0 {
			return x + 80, y + 80, true
		}
	}
	return 0, 0, false
}
